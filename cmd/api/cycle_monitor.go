package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

// An administrative account and a contact have separate lifecycles. Only a
// current monitoring role belonging to the client can receive cycle access.
const monitorCandidates = `
    SELECT DISTINCT a.id,p.name FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations home ON home.id=p.organization_id AND home.archived_at IS NULL
    WHERE g.organization_id=$2 AND g.role_code='client_monitor'
        AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
        AND a.disabled_at IS NULL AND p.archived_at IS NULL
`

type monitorChange struct {
	AccountID pgtype.UUID
	Revoke    bool
}

func readMonitorChange(w http.ResponseWriter, r *http.Request) (monitorChange, bool) {
	var in monitorChange
	if !readLimitedJSON(w, r, &in, 8192) {
		return in, false
	}
	if !in.AccountID.Valid {
		http.Error(w, "Selecione a conta de acompanhamento.", http.StatusBadRequest)
		return in, false
	}
	return in, true
}
func saveMonitor(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in monitorChange) error {
	// Share the same lock order as open/close. An unauthorized caller
	// cannot distinguish an existing cycle from a missing one.
	var opened bool
	err := tx.QueryRow(ctx, accessSQL+`, allowed AS (`+clientScope+`)
            SELECT c.opened_at IS NOT NULL FROM rumo.cycles c WHERE c.id=$3 AND c.mode='official'
            AND c.organization_id IN (SELECT id FROM allowed) FOR UPDATE OF c`, ac.actor, ac.org, ac.cycle).Scan(&opened)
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
			ac.actor, ac.org, ac.cycle, in.AccountID).Scan(&grant)
	} else {
		err = tx.QueryRow(ctx, `WITH candidates AS (`+monitorCandidates+`)
                INSERT INTO rumo.cycle_monitors (organization_id,cycle_id,account_id,granted_by)
                SELECT $2,$3,c.id,$1 FROM candidates c WHERE c.id=$4 RETURNING id`,
			ac.actor, ac.org, ac.cycle, in.AccountID).Scan(&grant)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events
            (organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES ($1,$2,$3,'cycle_monitor',$4,jsonb_build_object('cycle_id',$5::uuid,'account_id',$6::uuid))`,
		ac.org, ac.actor, action, grant, ac.cycle, in.AccountID)
	return err
}
