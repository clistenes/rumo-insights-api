package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api accountDesk) cycleHistory(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.clientModule(r, org, "auditoria", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`)
        SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object(
                'action',e.event_type,'at',e.occurred_at,'actor',p.name,'details',CASE WHEN $5 THEN e.details ELSE jsonb_strip_nulls(jsonb_build_object('previousDeadline',e.details->'previousDeadline','deadline',e.details->'deadline',
                'revision',e.details->'revision','from',e.details->'from','to',e.details->'to')) END)
                ORDER BY e.occurred_at,e.id)
            FROM rumo.cycle_events e LEFT JOIN rumo.accounts a ON a.id=e.actor_id
                LEFT JOIN rumo.people p ON p.id=a.person_id
            WHERE e.organization_id=c.organization_id AND e.cycle_id=c.id AND ($5 OR (e.actor_id IS NULL OR a.identity_issuer=$4)
              AND e.event_type IN ('created','configured','cycle.scope_changed','open','test','test-ended','schedule','scheduled-open','cancel-schedule','capacity-declined','sector-invite','rotate-invite','revoke-invites','suspend','resume','extend','close','journey.edition_reviewed','journey.edition_adopted'))),'[]'::jsonb)
        FROM rumo.cycles c WHERE c.id=$3 AND c.organization_id IN (SELECT id FROM allowed) AND ($5 OR c.mode='official' AND `+nativeCycleInIssuer("$4")+`)`,
			actor, org, id, api.issuer, api.demo).Scan(&result)
	})
	writeOne(w, http.StatusOK, result, err)
}
