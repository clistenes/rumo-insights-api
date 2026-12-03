//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const journeyMemberCandidates = `SELECT DISTINCT a.id,p.name FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations o ON o.id=p.organization_id
    WHERE o.id=$2 AND g.organization_id=o.id AND o.archived_at IS NULL AND g.role_code IN ('journey_member','client_admin')
        AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
        AND p.archived_at IS NULL AND a.disabled_at IS NULL`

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
	var in struct {
		Mode, Activity string
		Revision       int
		Accounts       []pgtype.UUID
	}
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	if !slices.Contains([]string{"admin", "assigned", "all"}, in.Mode) || len(in.Accounts) > 100 || in.Revision < 0 {
		http.Error(w, "Revise o modo de edição e as designações.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		if err := startJourney(ctx, tx, ac); err != nil {
			return err
		}
		var activityExists bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.journeys j,jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) s,
            jsonb_array_elements(s->'activities') a WHERE j.cycle_id=$1 AND a->>'id'=$2)`, ac.cycle, in.Activity).Scan(&activityExists)
		if err != nil {
			return err
		}
		if !activityExists {
			return pgx.ErrNoRows
		}
		var current int
		var previousMode string
		err = tx.QueryRow(ctx, `SELECT access_revision,edit_mode FROM rumo.journeys WHERE cycle_id=$1`, ac.cycle).Scan(&current, &previousMode)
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
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
