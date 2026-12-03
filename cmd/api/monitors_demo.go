//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (api demoAPI) monitors(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`), candidates AS (`+monitorCandidates+`)
        SELECT COALESCE((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.name,c.id) FROM candidates c),'[]'::jsonb)
        WHERE EXISTS(SELECT 1 FROM allowed)`, actorID(r), org).Scan(&result)
	writeOne(w, http.StatusOK, result, err)
}

func (api demoAPI) changeMonitor(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	in, ok := readMonitorChange(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		return saveMonitor(ctx, tx, assessmentAccess{org: org, cycle: id, actor: actorID(r)}, in)
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
