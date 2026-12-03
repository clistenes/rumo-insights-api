//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// An administrative account and a contact have separate lifecycles. Only a
// current monitoring role belonging to the client can receive cycle access.
const monitorCandidates = `
    SELECT DISTINCT a.id,p.name FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id
    WHERE g.organization_id=$2 AND p.organization_id=$2 AND g.role_code='client_monitor'
        AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
        AND a.disabled_at IS NULL AND p.archived_at IS NULL
`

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
	var in struct {
		AccountID pgtype.UUID
		Revoke    bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.AccountID.Valid {
		http.Error(w, "Selecione a conta de acompanhamento.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Share the same lock order as open/close. An unauthorized caller
		// cannot distinguish an existing cycle from a missing one.
		var opened bool
		err := tx.QueryRow(ctx, accessSQL+`, allowed AS (`+clientScope+`)
            SELECT c.opened_at IS NOT NULL FROM rumo.cycles c WHERE c.id=$3 AND c.mode='official'
            AND c.organization_id IN (SELECT id FROM allowed) FOR UPDATE OF c`, actorID(r), org, id).Scan(&opened)
		if err != nil {
			return err
		}
		if !opened {
			return cycleError("Abra a coleta oficial para conceder acesso ao RH.")
		}
		var grant pgtype.UUID
		action := "cycle.monitor.granted"
		if in.Revoke {
			action = "cycle.monitor.revoked"
			err = tx.QueryRow(ctx, `UPDATE rumo.cycle_monitors SET revoked_at=clock_timestamp(),revoked_by=$1
                WHERE organization_id=$2 AND cycle_id=$3 AND account_id=$4 AND revoked_at IS NULL RETURNING id`,
				actorID(r), org, id, in.AccountID).Scan(&grant)
		} else {
			err = tx.QueryRow(ctx, `WITH candidates AS (`+monitorCandidates+`)
                INSERT INTO rumo.cycle_monitors (organization_id,cycle_id,account_id,granted_by)
                SELECT $2,$3,c.id,$1 FROM candidates c WHERE c.id=$4 RETURNING id`,
				actorID(r), org, id, in.AccountID).Scan(&grant)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events
            (organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES ($1,$2,$3,'cycle_monitor',$4,jsonb_build_object('cycle_id',$5::uuid,'account_id',$6::uuid))`,
			org, actorID(r), action, grant, id, in.AccountID)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
