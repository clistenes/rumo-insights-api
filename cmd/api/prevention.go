package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"slices"
	"strings"
)

//go:embed prevention_v8112.json
var preventionSource []byte

type recommendation struct {
	ID             string `json:"id"`
	Hazard         string `json:"hazard"`
	Title          string `json:"title"`
	Kind           string `json:"kind"`
	Responsible    string `json:"responsible"`
	Implementation string `json:"implementation"`
	Indicator      string `json:"indicator"`
}

var preventionLibrary = func() []recommendation {
	var lib []recommendation
	if err := json.Unmarshal(preventionSource, &lib); err != nil {
		panic(err)
	}
	return lib
}()

type measureDecision struct {
	ID                                             pgtype.UUID
	Preliminary                                    *pgtype.UUID
	Hazards                                        []pgtype.UUID
	Recommendation, Decision, Title, Justification string
	Revision                                       int
}

type preventionView struct {
	Library   []recommendation `json:"library"`
	Measures  json.RawMessage  `json:"measures"`
	Available json.RawMessage  `json:"available"`
}

func loadPrevention(ctx context.Context, tx pgx.Tx, ac assessmentAccess, result *preventionView) error {
	result.Library = preventionLibrary
	return tx.QueryRow(ctx, `WITH measures AS (
            SELECT m.*,c.name AS origin,h.location_activity,
                EXISTS(SELECT FROM rumo.prevention_cycle_measures l WHERE l.organization_id=m.organization_id AND l.measure_id=m.id AND l.cycle_id=$2) AS linked,
                d.decision,d.title,d.revision
            FROM rumo.prevention_measures m JOIN rumo.cycles c ON c.id=m.origin_cycle_id
            LEFT JOIN rumo.preliminary_hazards h ON h.cycle_id=m.origin_cycle_id AND h.id=m.preliminary_id
            JOIN LATERAL(SELECT title,decision,revision FROM rumo.prevention_decisions v WHERE v.organization_id=m.organization_id
                AND v.measure_id=m.id ORDER BY revision DESC LIMIT 1) d ON true WHERE m.organization_id=$1
        ) SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',m.id,'origin',origin,'originCycle',origin_cycle_id,
            'preliminary',preliminary_id,'location',location_activity,'recommendation',recommendation,'libraryVersion',library_version,
            'title',title,'decision',decision,'revision',revision,
            'technicalReview',EXISTS(SELECT FROM rumo.plan_opinions o WHERE o.organization_id=m.organization_id AND o.measure_id=m.id),
            'hazards',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',h.id,'location',h.location_activity,'observation',h.observation,
                'revision',l.decision_revision) ORDER BY l.decision_revision,h.location_activity,h.id)
                FROM rumo.prevention_hazard_links l JOIN rumo.preliminary_hazards h ON (h.cycle_id,h.id)=(l.cycle_id,l.preliminary_id)
                WHERE l.organization_id=m.organization_id AND l.cycle_id=$2 AND l.measure_id=m.id),'[]'),
            'history',(
                SELECT jsonb_agg(jsonb_build_object('decision',d.decision,'title',d.title,'justification',d.justification,'revision',d.revision,
                    'author',p.name,'at',d.recorded_at,'cycle',d.recorded_cycle_id) ORDER BY d.revision DESC)
                FROM rumo.prevention_decisions d JOIN rumo.accounts a ON a.id=d.author_id JOIN rumo.people p ON p.id=a.person_id
                WHERE d.organization_id=$1 AND d.measure_id=m.id
            )) ORDER BY m.created_at,m.id) FROM measures m WHERE linked),'[]'),
            COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'title',title,'origin',origin) ORDER BY title,id)
                FROM measures WHERE NOT linked AND ($3 OR EXISTS(SELECT FROM rumo.prevention_cycle_measures l
                    JOIN rumo.plan_account_access p USING(organization_id,cycle_id) WHERE l.organization_id=$1 AND l.measure_id=measures.id AND p.account_id=$4 AND p.administer)) AND decision IN ('accept','adapt','replace','create','defer')),'[]')`,
		ac.org, ac.cycle, ac.client, ac.actor).Scan(&result.Measures, &result.Available)
}
func linkPrevention(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID) error {
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.prevention_cycle_measures(organization_id,cycle_id,measure_id,linked_by)
        VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, ac.org, ac.cycle, id, ac.actor)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_cycle_executions(organization_id,cycle_id,measure_id,execution_id)
        SELECT organization_id,$2,measure_id,execution_id FROM rumo.current_executions WHERE organization_id=$1 AND measure_id=$3 AND status IN ('planned','underway','suspended')
        ON CONFLICT DO NOTHING`, ac.org, ac.cycle, id)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "prevention.linked", map[string]string{"measure": id.String()})
}

func carryPrevention(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT d.decision FROM rumo.prevention_measures m JOIN LATERAL(
            SELECT decision FROM rumo.prevention_decisions WHERE organization_id=m.organization_id AND measure_id=m.id ORDER BY revision DESC LIMIT 1
        ) d ON true WHERE m.organization_id=$1 AND m.id=$2 AND ($3 OR EXISTS(SELECT FROM rumo.prevention_cycle_measures l
            JOIN rumo.plan_account_access p USING(organization_id,cycle_id) WHERE l.organization_id=$1 AND l.measure_id=m.id AND p.account_id=$4 AND p.administer)) FOR UPDATE OF m`, ac.org, id, ac.client, ac.actor).Scan(&status)
	if err != nil {
		return err
	}
	if status == "decline" {
		return cycleError("Uma medida recusada exige nova decisão antes do vínculo.")
	}
	return linkPrevention(ctx, tx, ac, id)
}
func readMeasureDecision(w http.ResponseWriter, r *http.Request) (measureDecision, *recommendation, bool) {
	var in measureDecision
	if !readLimitedJSON(w, r, &in, 32768) {
		return in, nil, false
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Justification = strings.TrimSpace(in.Justification)
	var rec *recommendation
	if in.Recommendation != "" {
		i := slices.IndexFunc(preventionLibrary, func(r recommendation) bool { return r.ID == in.Recommendation })
		if i < 0 {
			http.Error(w, "Escolha uma recomendação disponível.", 400)
			return in, nil, false
		}
		rec = &preventionLibrary[i]
	}
	if rec != nil && slices.Contains([]string{"accept", "defer", "decline"}, in.Decision) {
		in.Title = rec.Title
	}
	if !in.ID.Valid || in.Revision < 0 || len(in.Hazards) > 100 || (in.Decision == "create") != (rec == nil) ||
		!slices.Contains([]string{"accept", "adapt", "replace", "create", "defer", "decline"}, in.Decision) ||
		!validReviewText(in.Title, 1000) || (in.Justification != "" && !validReviewText(in.Justification, 2000)) ||
		(slices.Contains([]string{"adapt", "replace", "defer", "decline"}, in.Decision) && in.Justification == "") {
		http.Error(w, "Confira a decisão, a medida assumida e a justificativa para a alteração, adiamento ou recusa.", 400)
		return in, nil, false
	}
	return in, rec, true
}
func saveMeasureDecision(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in measureDecision, rec *recommendation) error {
	if err := lockPlanMeasure(ctx, tx, ac, in.ID); err != nil {
		return err
	}
	var guided bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.plan_opinions WHERE organization_id=$1 AND measure_id=$2)`, ac.org, in.ID).Scan(&guided); err != nil {
		return err
	}
	if guided {
		return cycleError("Esta medida exige parecer técnico e aprovação da empresa no ciclo de origem.")
	}
	return recordMeasureDecision(ctx, tx, ac, in, rec)
}

// Only a company decision or the last step of a reviewed proposal can create an assumed measure.
func recordMeasureDecision(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in measureDecision, rec *recommendation) error {
	// Lock the measure as well as this cycle. The same measure may be
	// edited through another linked cycle.
	var storedRec string
	var storedPrelim, origin pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT COALESCE(recommendation->>'id',''),preliminary_id,origin_cycle_id FROM rumo.prevention_measures
            WHERE organization_id=$1 AND id=$2 FOR UPDATE`, ac.org, in.ID).Scan(&storedRec, &storedPrelim, &origin)
	if errors.Is(err, pgx.ErrNoRows) {
		if in.Revision != 0 {
			return pgx.ErrNoRows
		}
		if in.Preliminary == nil && len(in.Hazards) > 0 {
			in.Preliminary = &in.Hazards[0]
		}
		if in.Preliminary != nil {
			var valid bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.preliminary_hazards WHERE cycle_id=$1 AND id=$2)`, ac.cycle, in.Preliminary).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return pgx.ErrNoRows
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_measures(organization_id,id,origin_cycle_id,preliminary_id,recommendation,library_version,created_by)
                VALUES($1,$2,$3,$4,$5,CASE WHEN $5::jsonb IS NOT NULL THEN 'V8.1.12' END,$6)`, ac.org, in.ID, ac.cycle, in.Preliminary, rec, ac.actor)
		if err != nil {
			return err
		}
		if err = linkPrevention(ctx, tx, ac, in.ID); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		var linked bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.prevention_cycle_measures WHERE organization_id=$1 AND measure_id=$2 AND cycle_id=$3)`, ac.org, in.ID, ac.cycle).Scan(&linked)
		if err != nil {
			return err
		}
		if !linked {
			return pgx.ErrNoRows
		}
		if storedRec != in.Recommendation || (in.Preliminary != nil && storedPrelim != *in.Preliminary) {
			return cycleError("A origem da medida e a recomendação original são preservadas.")
		}
	}
	var current int
	var same bool
	err = tx.QueryRow(ctx, `SELECT revision,(decision,title,justification,author_id,recorded_cycle_id)=($3,$4,$5,$6,$7)
            FROM rumo.prevention_decisions WHERE organization_id=$1 AND measure_id=$2 ORDER BY revision DESC LIMIT 1`,
		ac.org, in.ID, in.Decision, in.Title, in.Justification, ac.actor, ac.cycle).Scan(&current, &same)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if current == in.Revision+1 && same {
		var covered bool
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM unnest($4::uuid[]) AS item(id) WHERE NOT EXISTS(
            SELECT FROM rumo.prevention_hazard_links h WHERE h.organization_id=$1 AND h.cycle_id=$2 AND h.measure_id=$3 AND h.preliminary_id=item.id))`,
			ac.org, ac.cycle, in.ID, in.Hazards).Scan(&covered)
		if err != nil || covered {
			return err
		}
	}
	if current != in.Revision {
		return cycleError("Outra decisão foi registrada. Confira a revisão atual.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_decisions(organization_id,measure_id,revision,recorded_cycle_id,decision,title,justification,author_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ac.org, in.ID, current+1, ac.cycle, in.Decision, in.Title, in.Justification, ac.actor)
	if err != nil {
		return err
	}
	if in.Preliminary != nil && !storedPrelim.Valid && !slices.Contains(in.Hazards, *in.Preliminary) {
		in.Hazards = append(in.Hazards, *in.Preliminary)
	}
	if len(in.Hazards) > 0 {
		if err = validatePlanHazards(ctx, tx, ac, in.Hazards); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_hazard_links(organization_id,cycle_id,measure_id,preliminary_id,decision_revision)
            SELECT $1,$2,$3,id,$4 FROM unnest($5::uuid[]) AS h(id) ON CONFLICT DO NOTHING`, ac.org, ac.cycle, in.ID, current+1, in.Hazards)
		if err != nil {
			return err
		}
	}
	return recordAssessmentEvent(ctx, tx, ac, "prevention.decided", map[string]any{"measure": in.ID.String(), "revision": current + 1})
}
