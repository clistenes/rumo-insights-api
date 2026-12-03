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
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name)
        ORDER BY c.created_at DESC,c.id) FROM rumo.cycles c WHERE c.organization_id=$2 AND c.mode='official'),'[]') WHERE EXISTS(`+clientScope+`)`, actorID(r), org).Scan(&view)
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
	err := api.db.QueryRow(r.Context(), accessSQL+`, menu AS (SELECT code FROM rumo.company_menu($2,`+publishedMenu+`) WHERE available)
        SELECT jsonb_build_object('id',c.id,'name',c.name,'status',CASE WHEN c.status='open' AND c.response_deadline_at<=statement_timestamp() THEN 'expired' ELSE c.status END,
            'journey',CASE WHEN EXISTS(SELECT FROM menu WHERE code='v7journey') THEN
                (SELECT jsonb_build_object('done',j.done,'total',j.total,'next',j.next,
                     'assignedToMe',EXISTS(SELECT FROM rumo.journey_assignments a WHERE a.cycle_id=j.cycle_id AND a.activity=j.next->>'id' AND a.account_id=$1))
                 FROM rumo.journey_summaries j WHERE j.cycle_id=c.id) END,
            'plan',(SELECT `+planSummaryJSON+` FROM rumo.plan_summaries ps WHERE ps.cycle_id=c.id AND EXISTS(SELECT FROM menu WHERE code='plano')),
            'matrixReleased',EXISTS(SELECT FROM rumo.cycle_releases rel WHERE rel.cycle_id=c.id AND rel.kind='risk_matrix' AND rel.revoked_at IS NULL))
        FROM rumo.cycles c WHERE c.organization_id=$2 AND c.id=$3 AND c.mode='official' AND EXISTS(`+clientScope+`)`, actorID(r), org, cycle).Scan(&view)
	writeOne(w, 200, view, err)
}
