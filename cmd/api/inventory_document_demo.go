//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api demoAPI) inventoryDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID              pgtype.UUID
		PathwayRevision int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Informe o identificador do documento.", 400)
		return
	}
	err := api.withWorkingCycle(w, r, workRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return emitInventory(r.Context(), tx, ac, in.ID, in.PathwayRevision)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
