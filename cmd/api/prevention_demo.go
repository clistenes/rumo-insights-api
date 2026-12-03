//go:build rumo_demo

package main

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api demoAPI) prevention(w http.ResponseWriter, r *http.Request) {
	var result preventionView
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return loadPrevention(r.Context(), tx, ac, &result)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, result, nil)
}

func (api demoAPI) carryMeasure(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return carryPrevention(r.Context(), tx, ac, in.ID)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) decideMeasure(w http.ResponseWriter, r *http.Request) {
	in, rec, ok := readMeasureDecision(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return saveMeasureDecision(ctx, tx, ac, in, rec)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
