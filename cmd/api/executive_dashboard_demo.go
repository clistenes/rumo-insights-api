//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
)

func (api demoAPI) dashboardCycles(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.db.QueryRow(r.Context(), dashboardListSQL, actorID(r), org).Scan(&view)
	writeOne(w, 200, view, err)
}

func (api demoAPI) executiveDashboard(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.db.QueryRow(r.Context(), dashboardCycleSQL, actorID(r), org, cycle).Scan(&view)
	writeOne(w, 200, view, err)
}
