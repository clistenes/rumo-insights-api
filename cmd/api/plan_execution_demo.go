//go:build rumo_demo

package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api demoAPI) saveExecution(w http.ResponseWriter, r *http.Request) {
	in, ok := readExecution(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, planRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return savePlanExecution(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) executionProof(w http.ResponseWriter, r *http.Request) {
	var m, e pgtype.UUID
	if m.Scan(chi.URLParam(r, "measureID")) != nil || e.Scan(chi.URLParam(r, "executionID")) != nil {
		http.Error(w, "Identificador inválido.", 400)
		return
	}
	var name string
	var data []byte
	err := api.withWorkingCycle(w, r, planRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return loadExecutionProof(r.Context(), tx, ac, m, e, 0, &name, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, data)
}
