//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api demoAPI) coordinate(w http.ResponseWriter, r *http.Request) {
	in, ok := readProgramCoordinator(w, r)
	if !ok {
		return
	}
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return saveProgramCoordinator(r.Context(), tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) generateProgram(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Identificador da geração inválido.", 400)
		return
	}
	ctx := r.Context()
	var doc programSummary
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return storeProgramSummary(ctx, tx, ac, in.ID, &doc)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, doc, nil)
}

func (api demoAPI) programOriginal(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "summaryID")) != nil {
		http.Error(w, "Identificador do resumo inválido.", 400)
		return
	}
	var pdf []byte
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT pdf FROM rumo.program_summaries WHERE cycle_id=$1 AND id=$2`, ac.cycle, id).Scan(&pdf)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="resumo-do-programa.pdf"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(pdf)
}

func (api demoAPI) lastProgram(w http.ResponseWriter, r *http.Request) {
	var doc json.RawMessage
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE((SELECT projection FROM rumo.program_summaries WHERE cycle_id=$1 ORDER BY generated_at DESC,id DESC LIMIT 1),'null'::jsonb)`, ac.cycle).Scan(&doc)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, doc, nil)
}
