//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (api demoAPI) journeyMembers(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var rows json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, candidates AS (`+journeyMemberCandidates+`), allowed AS (`+clientScope+`)
        SELECT COALESCE((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.name,c.id) FROM candidates c),'[]') WHERE EXISTS(SELECT FROM allowed)`,
		actorID(r), org).Scan(&rows)
	writeOne(w, http.StatusOK, rows, err)
}

func (api demoAPI) memberJourneys(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var rows json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object(
        'id',c.id,'name',c.name,'journey',jsonb_build_object('next',s.next,'done',s.done,'total',s.total)) ORDER BY c.created_at DESC,c.id)
        FROM rumo.journeys j JOIN rumo.cycles c ON c.id=j.cycle_id JOIN rumo.journey_summaries s ON s.cycle_id=j.cycle_id
        WHERE j.organization_id=$2),'[]') WHERE EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
        WHERE o.id=$2 AND o.archived_at IS NULL AND g.role_code IN ('journey_member','client_admin'))`, actorID(r), org).Scan(&rows)
	writeOne(w, http.StatusOK, rows, err)
}

// A single revision covers mode and assignments so a stale settings form cannot
// silently restore a revoked assignment. The cycle lock also orders activity saves.
func (api demoAPI) journeyAccess(w http.ResponseWriter, r *http.Request) {
	in, ok := readJourneyAccess(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return saveJourneyAccess(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
