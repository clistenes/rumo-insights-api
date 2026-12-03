//go:build rumo_demo

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
	Recommendation, Decision, Title, Justification string
	Revision                                       int
}

func (api demoAPI) prevention(w http.ResponseWriter, r *http.Request) {
	var result struct {
		Library   []recommendation `json:"library"`
		Measures  json.RawMessage  `json:"measures"`
		Available json.RawMessage  `json:"available"`
	}
	result.Library = preventionLibrary
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `WITH measures AS (
            SELECT m.*,c.name AS origin,h.location_activity,
                EXISTS(SELECT FROM rumo.prevention_cycle_measures l WHERE l.organization_id=m.organization_id AND l.measure_id=m.id AND l.cycle_id=$2) AS linked,
                d.decision,d.title,d.revision
            FROM rumo.prevention_measures m JOIN rumo.cycles c ON c.id=m.origin_cycle_id
            LEFT JOIN rumo.preliminary_hazards h ON h.cycle_id=m.origin_cycle_id AND h.id=m.preliminary_id
            JOIN LATERAL(SELECT title,decision,revision FROM rumo.prevention_decisions v WHERE v.organization_id=m.organization_id
                AND v.measure_id=m.id ORDER BY revision DESC LIMIT 1) d ON true WHERE m.organization_id=$1
        ) SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',m.id,'origin',origin,'originCycle',origin_cycle_id,
            'preliminary',preliminary_id,'location',location_activity,'recommendation',recommendation,'libraryVersion',library_version,
            'title',title,'decision',decision,'revision',revision,'history',(
                SELECT jsonb_agg(jsonb_build_object('decision',d.decision,'title',d.title,'justification',d.justification,'revision',d.revision,
                    'author',p.name,'at',d.recorded_at,'cycle',d.recorded_cycle_id) ORDER BY d.revision DESC)
                FROM rumo.prevention_decisions d JOIN rumo.accounts a ON a.id=d.author_id JOIN rumo.people p ON p.id=a.person_id
                WHERE d.organization_id=$1 AND d.measure_id=m.id
            )) ORDER BY m.created_at,m.id) FROM measures m WHERE linked),'[]'),
            COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'title',title,'origin',origin) ORDER BY title,id)
                FROM measures WHERE NOT linked AND ($3 OR EXISTS(SELECT FROM rumo.prevention_cycle_measures l
                    JOIN rumo.plan_account_access p USING(organization_id,cycle_id) WHERE l.organization_id=$1 AND l.measure_id=measures.id AND p.account_id=$4 AND p.administer)) AND decision IN ('accept','adapt','replace','create','defer')),'[]')`,
			ac.org, ac.cycle, ac.client, ac.actor).Scan(&result.Measures, &result.Available)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, result, nil)
}

func linkPrevention(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID) error {
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.prevention_cycle_measures(organization_id,cycle_id,measure_id,linked_by)
        VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, ac.org, ac.cycle, id, ac.actor)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_cycle_executions(organization_id,cycle_id,measure_id,execution_id)
        SELECT organization_id,$2,measure_id,execution_id FROM rumo.current_executions WHERE organization_id=$1 AND measure_id=$3 AND status<>'completed'
        ON CONFLICT DO NOTHING`, ac.org, ac.cycle, id)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "prevention.linked", map[string]string{"measure": id.String()})
}

func (api demoAPI) carryMeasure(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var status string
		err := tx.QueryRow(r.Context(), `SELECT d.decision FROM rumo.prevention_measures m JOIN LATERAL(
            SELECT decision FROM rumo.prevention_decisions WHERE organization_id=m.organization_id AND measure_id=m.id ORDER BY revision DESC LIMIT 1
        ) d ON true WHERE m.organization_id=$1 AND m.id=$2 AND ($3 OR EXISTS(SELECT FROM rumo.prevention_cycle_measures l
            JOIN rumo.plan_account_access p USING(organization_id,cycle_id) WHERE l.organization_id=$1 AND l.measure_id=m.id AND p.account_id=$4 AND p.administer)) FOR UPDATE OF m`, ac.org, in.ID, ac.client, ac.actor).Scan(&status)
		if err != nil {
			return err
		}
		if status == "decline" {
			return cycleError("Uma medida recusada exige nova decisão antes do vínculo.")
		}
		return linkPrevention(r.Context(), tx, ac, in.ID)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) decideMeasure(w http.ResponseWriter, r *http.Request) {
	var in measureDecision
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Justification = strings.TrimSpace(in.Justification)
	var rec *recommendation
	if in.Recommendation != "" {
		i := slices.IndexFunc(preventionLibrary, func(r recommendation) bool { return r.ID == in.Recommendation })
		if i < 0 {
			http.Error(w, "Escolha uma recomendação disponível.", 400)
			return
		}
		rec = &preventionLibrary[i]
	}
	if rec != nil && slices.Contains([]string{"accept", "defer", "decline"}, in.Decision) {
		in.Title = rec.Title
	}
	if !in.ID.Valid || in.Revision < 0 || (in.Decision == "create") != (rec == nil) ||
		!slices.Contains([]string{"accept", "adapt", "replace", "create", "defer", "decline"}, in.Decision) ||
		!validReviewText(in.Title, 1000) || (in.Justification != "" && !validReviewText(in.Justification, 2000)) ||
		(slices.Contains([]string{"adapt", "replace", "defer", "decline"}, in.Decision) && in.Justification == "") {
		http.Error(w, "Confira a decisão, a medida assumida e a justificativa para a alteração, adiamento ou recusa.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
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
			return nil
		}
		if current != in.Revision {
			return cycleError("Outra decisão foi registrada. Confira a revisão atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_decisions(organization_id,measure_id,revision,recorded_cycle_id,decision,title,justification,author_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ac.org, in.ID, current+1, ac.cycle, in.Decision, in.Title, in.Justification, ac.actor)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "prevention.decided", map[string]any{"measure": in.ID.String(), "revision": current + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
