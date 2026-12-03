//go:build rumo_demo

package main

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Client administration can operate before collection. The technical reviewer
// sees the client's observations in the same closed cycles as the assessment.
type cycleCapability string

const (
	workRead        cycleCapability = "read"
	preliminaryRead cycleCapability = "preliminary_read"
	workAdmin       cycleCapability = "admin"
	planRead        cycleCapability = "plan_read"
	planAdmin       cycleCapability = "plan_admin"
	journeyRead     cycleCapability = "journey_read"
	journeyWrite    cycleCapability = "journey_write"
)

func (api demoAPI) withWorkingCycle(w http.ResponseWriter, r *http.Request, capability cycleCapability, activity string, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	ac := assessmentAccess{cycle: cycle, org: org, actor: actorID(r)}
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Take the cycle lock before reading grants and assignments. A writer
		// waiting behind a revocation must authorize against the committed state.
		var locked pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM rumo.cycles WHERE organization_id=$1 AND id=$2 AND mode='official' FOR UPDATE`, org, cycle).Scan(&locked); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, accessSQL+`, roles AS (
            SELECT g.role_code FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
            WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL
        ), project AS (
            SELECT p.administer FROM rumo.plan_account_access p WHERE p.cycle_id=$3 AND p.organization_id=$2
                AND p.account_id=$1 AND EXISTS(SELECT FROM roles WHERE role_code='plan_member')
        ) SELECT EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin'),
            EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin') OR EXISTS(SELECT FROM project WHERE administer)
                OR ($4='plan_read' AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode='edit')),
            EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')),
            EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode='edit')
            FROM rumo.cycles
            WHERE id=$3 AND organization_id=$2 AND mode='official'
            AND (EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin') OR
                ($4 IN ('journey_read','plan_read','preliminary_read') AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit'))) OR
                ($4='plan_read' AND EXISTS(SELECT FROM project)) OR ($4='plan_admin' AND EXISTS(SELECT FROM project WHERE administer)) OR
                ($4 IN ('read','journey_read','preliminary_read') AND status='closed' AND EXISTS(SELECT 1 FROM roles WHERE role_code='cycle_reviewer')) OR
                (EXISTS(SELECT 1 FROM roles WHERE role_code='journey_member') AND EXISTS(
                    SELECT FROM rumo.journeys j WHERE j.cycle_id=$3 AND
                    ($4='journey_read' OR ($4='journey_write' AND (j.edit_mode='all' OR
                     (j.edit_mode='assigned' AND EXISTS(SELECT FROM rumo.journey_assignments d WHERE d.cycle_id=j.cycle_id AND d.activity=$5 AND d.account_id=$1))))))))
            `, ac.actor, org, cycle, string(capability), activity).Scan(&ac.client, &ac.planAdmin, &ac.partnerRead, &ac.partnerEdit)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}

func (api demoAPI) preliminary(w http.ResponseWriter, r *http.Request) {
	var records []preliminaryRecord
	err := api.withWorkingCycle(w, r, preliminaryRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		records, err = loadPreliminary(r.Context(), tx, ac.cycle)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, records, nil)
}

func (api demoAPI) addPreliminary(w http.ResponseWriter, r *http.Request) {
	in, ok := readPreliminary(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return savePreliminary(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
