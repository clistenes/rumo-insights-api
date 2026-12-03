package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"slices"
)

const journeyMemberCandidates = `SELECT DISTINCT a.id,p.name FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations o ON o.id=p.organization_id
    WHERE g.organization_id=$2 AND o.archived_at IS NULL AND g.role_code IN ('journey_member','client_admin')
        AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
        AND p.archived_at IS NULL AND a.disabled_at IS NULL`

type journeyAccessChange struct {
	Mode, Activity string
	Revision       int
	Accounts       []pgtype.UUID
}

func readJourneyAccess(w http.ResponseWriter, r *http.Request) (journeyAccessChange, bool) {
	var in journeyAccessChange
	if !readLimitedJSON(w, r, &in, 32768) {
		return in, false
	}
	if !slices.Contains([]string{"admin", "assigned", "all"}, in.Mode) || len(in.Accounts) > 100 || in.Revision < 0 {
		http.Error(w, "Revise o modo de edição e as designações.", 400)
		return in, false
	}
	return in, true
}

func saveJourneyAccess(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in journeyAccessChange) error {
	if err := startJourney(ctx, tx, ac); err != nil {
		return err
	}
	if err := checkJourneyActivity(ctx, tx, ac.cycle, in.Activity); err != nil {
		return err
	}
	var current int
	var previousMode string
	err := tx.QueryRow(ctx, `SELECT access_revision,edit_mode FROM rumo.journeys WHERE cycle_id=$1`, ac.cycle).Scan(&current, &previousMode)
	if err != nil {
		return err
	}
	if current != in.Revision {
		return cycleError("As permissões mudaram. Atualize a Jornada antes de salvar.")
	}
	var before []string
	err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT account_id::text FROM rumo.journey_assignments WHERE cycle_id=$1 AND activity=$2 ORDER BY account_id)`,
		ac.cycle, in.Activity).Scan(&before)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM rumo.journey_assignments WHERE cycle_id=$1 AND activity=$2`, ac.cycle, in.Activity)
	if err != nil {
		return err
	}
	// $1 is the cycle, $2 the client, $3 the activity, $4 the requested accounts.
	tag, err := tx.Exec(ctx, `WITH candidates AS (`+journeyMemberCandidates+`) INSERT INTO rumo.journey_assignments(cycle_id,activity,account_id)
            SELECT $1,$3,id FROM candidates WHERE id=ANY($4::uuid[])`, ac.cycle, ac.org, in.Activity, in.Accounts)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(in.Accounts) {
		return pgx.ErrNoRows
	}
	_, err = tx.Exec(ctx, `UPDATE rumo.journeys SET edit_mode=$2,access_revision=access_revision+1 WHERE cycle_id=$1`, ac.cycle, in.Mode)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "journey.permissions_changed", map[string]any{
		"activity": in.Activity, "previousMode": previousMode, "mode": in.Mode, "previousAccounts": before, "accounts": in.Accounts})
}
