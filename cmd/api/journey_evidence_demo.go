//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api demoAPI) journeyFiles(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return listJourneyFiles(r.Context(), tx, ac, &view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, view, nil)
}

func (api demoAPI) linkJourneyFile(w http.ResponseWriter, r *http.Request) {
	in, ok := readJourneyAttachment(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, journeyWrite, in.Activity, func(tx pgx.Tx, ac assessmentAccess) error {
		return saveJourneyAttachment(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) journeyFile(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "fileID")) != nil {
		http.Error(w, "Identificador de arquivo inválido.", 400)
		return
	}
	var name string
	var data []byte
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return readJourneyFile(r.Context(), tx, ac, id, &name, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, data)
}
