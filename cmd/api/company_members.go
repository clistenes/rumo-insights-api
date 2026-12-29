package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Only the four roles available in company invitations are managed here.
// A complete set of grant IDs detects concurrent edits, including revoke/regrant.
type companyMemberUpdate struct {
	Account pgtype.UUID   `json:"account"`
	Grants  []pgtype.UUID `json:"grants"`
	Roles   []string      `json:"roles"`
	Reason  string        `json:"reason"`
}

func (in *companyMemberUpdate) valid() bool {
	in.Reason = strings.TrimSpace(in.Reason)
	if !in.Account.Valid || len(in.Grants) == 0 || in.Roles == nil || !validReviewText(in.Reason, 1000) {
		return false
	}
	slices.Sort(in.Roles)
	for i, role := range in.Roles {
		if !slices.Contains(inviteRoles, role) || i > 0 && in.Roles[i-1] == role {
			return false
		}
	}
	return true
}

const activeCompanyRoles = `
    FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations h ON h.id=p.organization_id
    WHERE g.organization_id=$2 AND a.identity_issuer=$3 AND g.role_code=ANY($4::text[])
      AND a.disabled_at IS NULL AND p.archived_at IS NULL AND h.archived_at IS NULL
      AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())`

func (api accountDesk) companyMembers(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in companyMemberUpdate
	writing := r.Method == http.MethodPost
	if writing {
		if !readJSON(w, r, &in) {
			return
		}
		if !in.valid() {
			http.Error(w, "Confira a conta, os perfis e a justificativa da alteração.", 400)
			return
		}
	}
	ctx := r.Context()
	var result json.RawMessage
	err := api.clientModule(r, org, "acessos", func(tx pgx.Tx, actor pgtype.UUID) error {
		var allowed bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`)`, actor, org).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		if !writing {
			// For accounts shared with another company use the local invitation contact.
			return tx.QueryRow(ctx, `WITH members AS (
                SELECT a.id,p.name,CASE WHEN p.organization_id=$2 THEN p.email END AS email,
                       array_agg(g.id ORDER BY g.id) AS grants,array_agg(DISTINCT g.role_code ORDER BY g.role_code) AS roles
                 `+activeCompanyRoles+` GROUP BY a.id,p.id)
                SELECT jsonb_build_object('editable',rumo.contract_access($2) IN ('active','warning'),
                 'items',COALESCE(jsonb_agg(jsonb_build_object(
                    'account',m.id,'self',m.id=$1,'name',COALESCE(inv.name,m.name),
                    'email',COALESCE(inv.email,m.email),'roles',m.roles,'grants',m.grants)
                    ORDER BY COALESCE(inv.name,m.name),m.id),'[]'))
                FROM members m LEFT JOIN LATERAL (
                  SELECT p.name,i.email FROM rumo.account_invitations i
                  JOIN rumo.people p ON p.id=i.person_id AND p.organization_id=i.organization_id AND p.archived_at IS NULL
                  WHERE i.organization_id=$2 AND i.issuer=$3 AND i.accepted_by=m.id AND i.state='accepted'
                  ORDER BY i.decided_at DESC,i.id LIMIT 1)inv ON true`, actor, org, api.issuer, inviteRoles).Scan(&result)
		}
		if in.Account == actor {
			return cycleError("Outra pessoa administradora deve alterar os seus perfis.")
		}
		var target pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM rumo.accounts WHERE id=$1 AND identity_issuer=$2 AND disabled_at IS NULL
           AND EXISTS(SELECT FROM rumo.access_grants WHERE account_id=$1 AND organization_id=$3 AND role_code=ANY($4::text[])
           AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>statement_timestamp())) FOR UPDATE`,
			in.Account, api.issuer, org, inviteRoles).Scan(&target); err != nil {
			return err
		}
		var grants []pgtype.UUID
		var previous []string
		if err := tx.QueryRow(ctx, `SELECT array_agg(g.id ORDER BY g.id),array_agg(DISTINCT g.role_code ORDER BY g.role_code)
           `+activeCompanyRoles+` AND a.id=$1 HAVING count(*)>0`, target, org, api.issuer, inviteRoles).Scan(&grants, &previous); err != nil {
			return err
		}
		if !slices.Equal(grants, in.Grants) {
			return cycleError("Os acessos mudaram. Atualize a lista e confira os perfis.")
		}
		if slices.Equal(previous, in.Roles) {
			return nil
		}

		if _, err := tx.Exec(ctx, `UPDATE rumo.access_grants SET revoked_at=clock_timestamp()
          WHERE id=ANY($1::uuid[]) AND NOT (role_code=ANY($2::text[]))`, grants, in.Roles); err != nil {
			return err
		}
		for _, role := range in.Roles {
			if slices.Contains(previous, role) {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO rumo.access_grants(account_id,organization_id,role_code,granted_by,justification)
               VALUES($1,$2,$3,$4,$5)`, target, org, role, actor, in.Reason); err != nil {
				return err
			}
		}
		if slices.Contains(previous, "client_monitor") && !slices.Contains(in.Roles, "client_monitor") {
			if _, err := tx.Exec(ctx, `UPDATE rumo.cycle_monitors SET revoked_at=clock_timestamp(),revoked_by=$3
                WHERE organization_id=$1 AND account_id=$2 AND revoked_at IS NULL`, org, target, actor); err != nil {
				return err
			}
		}
		// Cancel prior invitations for removed roles. A fresh invitation requires a new decision.
		if _, err := tx.Exec(ctx, `UPDATE rumo.account_invitations i SET state='revoked',decided_at=clock_timestamp(),
              mail_state=CASE WHEN i.mail_state='queued' THEN 'cancelled' ELSE i.mail_state END
              WHERE i.organization_id=$1 AND i.issuer=$2 AND i.state='pending' AND i.role_code=ANY($4::text[])
              AND NOT (i.role_code=ANY($5::text[])) AND (EXISTS(
                 SELECT FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE a.id=$3 AND p.id=i.person_id)
                 OR EXISTS(SELECT FROM rumo.account_invitations prior WHERE prior.accepted_by=$3 AND prior.issuer=i.issuer
                    AND prior.organization_id=i.organization_id AND prior.person_id=i.person_id))`,
			org, api.issuer, target, previous, in.Roles); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rumo.individual_sessions WHERE account_id=$1`, target); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
          VALUES($1,$2,'company.roles_changed','account',$3,jsonb_build_object('previous',$4::text[],'current',$5::text[],'reason',$6::text))`,
			org, actor, target, previous, in.Roles, in.Reason)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	if writing {
		w.WriteHeader(204)
		return
	}
	writeOne(w, 200, result, nil)
}
