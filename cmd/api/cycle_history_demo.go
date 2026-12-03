//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
)

func (api demoAPI) cycleHistory(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`)
        SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object(
                'action',e.event_type,'at',e.occurred_at,'actor',p.name,'details',e.details)
                ORDER BY e.occurred_at,e.id)
            FROM rumo.cycle_events e LEFT JOIN rumo.accounts a ON a.id=e.actor_id
                LEFT JOIN rumo.people p ON p.id=a.person_id
            WHERE e.organization_id=c.organization_id AND e.cycle_id=c.id),'[]'::jsonb)
        FROM rumo.cycles c WHERE c.id=$3 AND c.organization_id IN (SELECT id FROM allowed)`,
		actorID(r), org, id).Scan(&result)
	writeOne(w, http.StatusOK, result, err)
}
