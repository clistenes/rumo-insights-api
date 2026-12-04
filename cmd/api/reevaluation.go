package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (api assessmentHTTP) reevaluation(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.authorize(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT jsonb_build_object('edit',$2::bool AND rumo.contract_access(c.organization_id) IN ('active','warning'),'suggested',((c.closed_at AT TIME ZONE 'America/Fortaleza')::date+interval '2 years')::date,
            'history',COALESCE((SELECT jsonb_agg(jsonb_build_object('due',r.due_date,'revision',r.revision,'at',r.recorded_at,'author',p.name,'reason',r.reason)
            ORDER BY r.revision DESC) FROM rumo.cycle_reevaluations r JOIN rumo.accounts a ON a.id=r.actor_id JOIN rumo.people p ON p.id=a.person_id
            WHERE r.cycle_id=c.id),'[]')) FROM rumo.cycles c WHERE c.id=$1`, ac.cycle, ac.client || ac.reviewer || ac.partnerEdit).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func (api assessmentHTTP) setReevaluation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision    int
		Due, Reason string
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	_, dateErr := time.Parse(time.DateOnly, in.Due)
	if in.Revision < 0 || !validReviewText(in.Reason, 600) || in.Due != "" && dateErr != nil {
		http.Error(w, "Confira a data de reavaliação e a justificativa.", 400)
		return
	}
	ctx := r.Context()
	err := api.authorize(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
		if !(ac.client || ac.reviewer || ac.partnerEdit) {
			return pgx.ErrNoRows
		}
		var rev int
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT max(revision) FROM rumo.cycle_reevaluations WHERE cycle_id=c.id),0),
            COALESCE(NULLIF($2,'')::date >= (c.closed_at AT TIME ZONE 'America/Fortaleza')::date,true) FROM rumo.cycles c WHERE c.id=$1`, ac.cycle, in.Due).Scan(&rev, &allowed)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("O agendamento mudou. Consulte a última revisão.")
		}
		if !allowed {
			return cycleError("A data deve coincidir com o encerramento da coleta ou ser posterior.")
		}
		if rev == 0 && in.Due == "" {
			return cycleError("Informe uma data para o primeiro agendamento.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_reevaluations(cycle_id,organization_id,revision,due_date,reason,actor_id)
            VALUES($1,$2,$3,NULLIF($4,'')::date,$5,$6)`, ac.cycle, ac.org, rev+1, in.Due, in.Reason, ac.actor)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "cycle.reevaluation_scheduled", map[string]any{"revision": rev + 1, "due": in.Due})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api assessmentHTTP) reevaluationRoutes(r chi.Router) {
	r.Get("/organizations/{id}/cycles/{cycleID}/reevaluation", api.reevaluation)
	r.Post("/organizations/{id}/cycles/{cycleID}/reevaluation", api.setReevaluation)
}
