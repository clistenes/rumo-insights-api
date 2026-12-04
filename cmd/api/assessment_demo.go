//go:build rumo_demo

package main

import (
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Permissions are checked on the specific organization even for users who can
// view several portfolios. Read-only RH grants do not confer technical access.
func (api demoAPI) withAssessment(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx, assessmentAccess) error) error {
	return api.assessmentAccessFor(w, r, false, fn)
}

func (api demoAPI) assessmentAccessFor(w http.ResponseWriter, r *http.Request, partners bool, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	ac := assessmentAccess{cycle: id, org: org, actor: actorID(r)}
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, accessSQL+`, roles AS (
            SELECT g.role_code FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
            WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND g.role_code IN ('client_admin','cycle_reviewer')
        ) SELECT EXISTS(SELECT 1 FROM roles WHERE role_code='cycle_reviewer'),
                 EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin'),
                 $4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')),
                 $4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode='edit')
            FROM rumo.cycles WHERE organization_id=$2 AND id=$3 AND mode='official' AND status='closed'
              AND scope_snapshot->>'method'='V8.1.12-demo' AND (EXISTS (SELECT 1 FROM roles) OR ($4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')))) FOR UPDATE`,
			ac.actor, org, id, partners).Scan(&ac.reviewer, &ac.client, &ac.partnerRead, &ac.partnerEdit)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}
