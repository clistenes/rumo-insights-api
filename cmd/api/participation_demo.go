//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func (api demoAPI) participationDashboard(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	export := strings.HasSuffix(r.URL.Path, "/export")
	var view participationDashboard
	err := pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		return loadParticipation(ctx, tx, assessmentAccess{org: org, cycle: id, actor: actorID(r)}, export, &view)
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	if !export {
		writeOne(w, 200, view, nil)
		return
	}
	if err := writeParticipationCSV(w, view); err != nil {
		apiError(w, err)
	}
}
