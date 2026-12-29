package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api accountDesk) withMonitoring(w http.ResponseWriter, r *http.Request, module string, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	return api.clientModule(r, org, module, func(tx pgx.Tx, actor pgtype.UUID) error {
		ac := assessmentAccess{org: org, actor: actor}
		err := tx.QueryRow(ctx, accessSQL+` SELECT bool_or(role_code='client_admin'),bool_or(role_code='effect_reviewer') FROM grants g
            JOIN rumo.organizations o ON o.id=g.organization_id WHERE g.organization_id=$2 AND o.kind='client' AND o.archived_at IS NULL
            AND role_code IN ('client_admin','effect_reviewer') GROUP BY g.organization_id`, ac.actor, ac.org).Scan(&ac.client, &ac.reviewer)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}

func (api accountDesk) effectiveness(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withMonitoring(w, r, "v7monitor", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `WITH names AS (SELECT a.id,p.name FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id)
        SELECT jsonb_build_object('canPlan',$2::boolean AND rumo.contract_access($1) IN ('active','warning'),'canObserve',rumo.contract_access($1) IN ('active','warning'),'canReview',$3::boolean AND rumo.contract_access($1) IN ('active','warning'),'measures',COALESCE(jsonb_agg(jsonb_build_object(
            'id',m.id,'title',d.title,'decision',d.decision,'cycles',(SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name) ORDER BY l.linked_at,c.id)
            FROM rumo.prevention_cycle_measures l JOIN rumo.cycles c ON c.id=l.cycle_id WHERE l.organization_id=m.organization_id AND l.measure_id=m.id),
            'targets',COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',t.revision,'cycle',t.cycle_id,'indicator',t.indicator,'baseline',t.baseline,
                'target',t.target,'due',t.due,'author',a.name,'at',t.recorded_at) ORDER BY t.revision DESC)
                FROM rumo.measure_targets t JOIN names a ON a.id=t.author_id WHERE t.organization_id=m.organization_id AND t.measure_id=m.id),'[]'),
            'observations',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',o.id,'cycle',o.cycle_id,'targetRevision',o.target_revision,'observed',o.observed,
                'quantitative',o.quantitative,'qualitative',o.qualitative,'participation',o.participation,'evidence',o.evidence_name,'author',a.name,'at',o.recorded_at,
                'reviews',COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',r.revision,'cycle',r.cycle_id,'outcome',r.outcome,'rationale',r.rationale,'author',ra.name,'at',r.recorded_at)
                ORDER BY r.revision DESC) FROM rumo.measure_effect_reviews r JOIN names ra ON ra.id=r.author_id WHERE r.organization_id=o.organization_id
                AND r.measure_id=o.measure_id AND r.observation_id=o.id),'[]')) ORDER BY o.observed DESC,o.recorded_at DESC,o.id)
                FROM rumo.measure_observations o JOIN names a ON a.id=o.author_id WHERE o.organization_id=m.organization_id AND o.measure_id=m.id),'[]'))
            ORDER BY d.title,m.id),'[]')) FROM rumo.prevention_measures m JOIN LATERAL (SELECT title,decision FROM rumo.prevention_decisions
            WHERE organization_id=m.organization_id AND measure_id=m.id ORDER BY revision DESC LIMIT 1) d ON true
            WHERE m.organization_id=$1 AND (d.decision IN ('accept','adapt','replace','create') OR EXISTS(SELECT FROM rumo.measure_targets t
            WHERE t.organization_id=m.organization_id AND t.measure_id=m.id))`, ac.org, ac.client, ac.reviewer).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

type effectivenessInput struct {
	Cycle                                              pgtype.UUID
	Revision                                           int
	Indicator, Baseline, Target, Due                   string
	Observation                                        pgtype.UUID
	TargetRevision                                     int
	Observed, Quantitative, Qualitative, Participation string
	Evidence                                           *privateAttachment
	Outcome, Rationale                                 string
}

func calendarDay(s string) bool { _, err := time.Parse("2006-01-02", s); return err == nil }
func (in effectivenessInput) valid(op string) bool {
	if !in.Cycle.Valid || in.Revision < 0 {
		return false
	}
	switch op {
	case "target":
		return validReviewText(in.Indicator, 1000) && validReviewText(in.Baseline, 2000) && validReviewText(in.Target, 2000) && calendarDay(in.Due)
	case "observe":
		return in.Observation.Valid && in.TargetRevision > 0 && calendarDay(in.Observed) && validReviewText(in.Participation, 4000) &&
			(in.Quantitative != "" || in.Qualitative != "") && (in.Quantitative == "" || validReviewText(in.Quantitative, 4000)) &&
			(in.Qualitative == "" || validReviewText(in.Qualitative, 4000)) && (in.Evidence == nil || in.Evidence.valid())
	case "review":
		return in.Observation.Valid && (in.Outcome == "effective" || in.Outcome == "partial" || in.Outcome == "ineffective" || in.Outcome == "insufficient") && validReviewText(in.Rationale, 4000)
	}
	return false
}

func (api accountDesk) changeEffectiveness(w http.ResponseWriter, r *http.Request) {
	var measure pgtype.UUID
	if measure.Scan(chi.URLParam(r, "measureID")) != nil {
		http.NotFound(w, r)
		return
	}
	op := chi.URLParam(r, "operation")
	var in effectivenessInput
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return
	}
	if !in.valid(op) {
		http.Error(w, "Confira a medida, o ciclo e os campos desta etapa.", 400)
		return
	}
	ctx := r.Context()
	err := api.withMonitoring(w, r, "v7monitor", func(tx pgx.Tx, ac assessmentAccess) error {
		if op == "target" && !ac.client || op == "review" && !ac.reviewer {
			return pgx.ErrNoRows
		}
		var linked pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT m.id FROM rumo.prevention_measures m JOIN rumo.prevention_cycle_measures l ON l.organization_id=m.organization_id AND l.measure_id=m.id
            WHERE m.organization_id=$1 AND m.id=$2 AND l.cycle_id=$3 FOR UPDATE OF m`, ac.org, measure, in.Cycle).Scan(&linked)
		if err != nil {
			return err
		}
		ac.cycle = in.Cycle
		switch op {
		case "target":
			var revision int
			var assumed bool
			err = tx.QueryRow(ctx, `SELECT (SELECT COALESCE(max(revision),0) FROM rumo.measure_targets WHERE organization_id=$1 AND measure_id=$2),
                decision IN ('accept','adapt','replace','create') FROM rumo.prevention_decisions WHERE organization_id=$1 AND measure_id=$2 ORDER BY revision DESC LIMIT 1`, ac.org, measure).Scan(&revision, &assumed)
			if err != nil {
				return err
			}
			if !assumed || revision != in.Revision {
				return cycleError("Confira a decisão e a revisão vigente da meta.")
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.measure_targets(organization_id,measure_id,cycle_id,revision,indicator,baseline,target,due,author_id)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ac.org, measure, in.Cycle, revision+1, in.Indicator, in.Baseline, in.Target, in.Due, ac.actor)
		case "observe":
			var same bool
			var name *string
			var data []byte
			if in.Evidence != nil {
				name = &in.Evidence.Name
				data = in.Evidence.Data
			}
			sum := sha256.Sum256(data)
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.measure_observations WHERE organization_id=$1 AND measure_id=$2 AND id=$3 AND cycle_id=$4 AND target_revision=$5
                AND observed=$6::date AND quantitative=$7 AND qualitative=$8 AND participation=$9 AND author_id=$10 AND evidence_name IS NOT DISTINCT FROM $11::text
                AND (evidence IS NULL OR encode(sha256(evidence),'hex')=$12))`, ac.org, measure, in.Observation, in.Cycle, in.TargetRevision, in.Observed, in.Quantitative, in.Qualitative, in.Participation, ac.actor, name, hex.EncodeToString(sum[:])).Scan(&same)
			if err != nil || same {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO rumo.measure_observations(organization_id,measure_id,cycle_id,id,target_revision,observed,quantitative,qualitative,participation,evidence_name,evidence,author_id)
                SELECT $1,$2,$3,$4,revision,$6,$7,$8,$9,$10,$11,$12 FROM rumo.measure_targets WHERE organization_id=$1 AND measure_id=$2 AND revision=$5`,
				ac.org, measure, in.Cycle, in.Observation, in.TargetRevision, in.Observed, in.Quantitative, in.Qualitative, in.Participation, name, data, ac.actor)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return cycleError("A meta indicada não pertence a esta medida.")
			}
		case "review":
			var revision int
			err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT max(revision) FROM rumo.measure_effect_reviews WHERE organization_id=$1 AND measure_id=$2 AND observation_id=$3),0)
                FROM rumo.measure_observations WHERE organization_id=$1 AND measure_id=$2 AND id=$3`, ac.org, measure, in.Observation).Scan(&revision)
			if err != nil {
				return err
			}
			if revision != in.Revision {
				return cycleError("A conclusão técnica mudou. Confira a revisão.")
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.measure_effect_reviews(organization_id,measure_id,cycle_id,observation_id,revision,outcome,rationale,author_id)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ac.org, measure, in.Cycle, in.Observation, revision+1, in.Outcome, in.Rationale, ac.actor)
		}
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "effectiveness."+op, map[string]any{"measure": measure, "observation": in.Observation, "revision": in.Revision + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) effectivenessFile(w http.ResponseWriter, r *http.Request) {
	var measure, observation pgtype.UUID
	if measure.Scan(chi.URLParam(r, "measureID")) != nil || observation.Scan(chi.URLParam(r, "observationID")) != nil {
		http.NotFound(w, r)
		return
	}
	var name string
	var data []byte
	err := api.withMonitoring(w, r, "v7monitor", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT evidence_name,evidence FROM rumo.measure_observations WHERE organization_id=$1 AND measure_id=$2 AND id=$3 AND evidence IS NOT NULL`,
			ac.org, measure, observation).Scan(&name, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, data)
}

func (api accountDesk) monitoringRoutes(r chi.Router) {
	const reports = "/organizations/{id}/comparisons/{baseline}/{followup}/reports"
	r.Get(reports, api.comparisonReports)
	r.Post(reports, api.comparisonReports)
	r.Get(reports+"/{reportID}/{format}", api.comparisonReports)
	r.Get("/organizations/{id}/comparisons", api.comparisonCycles)
	r.Get("/organizations/{id}/comparisons/{baseline}/{followup}", api.compareCycles)
	r.Post("/organizations/{id}/comparisons/{baseline}/{followup}", api.compareCycles)
	r.Get("/organizations/{id}/monitoring", api.effectiveness)
	r.Post("/organizations/{id}/monitoring/{measureID}/{operation}", api.changeEffectiveness)
	r.Get("/organizations/{id}/monitoring/{measureID}/evidence/{observationID}", api.effectivenessFile)
}
