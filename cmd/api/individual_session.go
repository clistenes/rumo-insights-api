package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// New or unrecognized roles require MFA until classified.
const individualRights = ` CROSS JOIN LATERAL (
    SELECT count(*) AS roles,COALESCE(bool_or(g.role_code NOT IN ('journey_member','plan_member','client_monitor') OR (g.role_code='plan_member' AND
            EXISTS(SELECT FROM rumo.plan_members pm WHERE pm.organization_id=g.organization_id AND pm.account_id=a.id AND pm.administer))),false) AS privileged,
        COALESCE(jsonb_agg(jsonb_build_object('organization',o.id,'name',o.name,'role',g.role_code) ORDER BY o.name,o.id,g.role_code),'[]') AS grants
    FROM (SELECT DISTINCT organization_id,role_code FROM rumo.access_grants WHERE account_id=a.id AND revoked_at IS NULL
        AND (expires_at IS NULL OR expires_at>statement_timestamp())) g JOIN rumo.organizations o ON o.id=g.organization_id AND o.archived_at IS NULL
    ) rights `

type individualProfile struct {
	Account pgtype.UUID     `json:"account"`
	Name    string          `json:"name"`
	MFA     bool            `json:"mfa"`
	Grants  json.RawMessage `json:"grants"`
}

func recordLoginEvent(ctx context.Context, tx pgx.Tx, account, home pgtype.UUID, action string) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id)
        VALUES($1,$2,$3,'account',$2)`, home, account, action)
	return err
}

type sessionReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

const identityAccounts = ` rumo.accounts a JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations h ON h.id=p.organization_id ` + individualRights
const activeIdentity = ` WHERE s.token_hash=$1 AND a.id=s.account_id AND a.identity_issuer=$2 AND a.identity_issuer=s.issuer AND a.identity_subject=s.subject
        AND s.expires_at>statement_timestamp() AND s.last_seen>statement_timestamp()-interval '30 minutes'
        AND a.disabled_at IS NULL AND p.archived_at IS NULL AND h.archived_at IS NULL AND rights.roles>0 AND (NOT rights.privileged OR s.mfa)`

func individualSession(ctx context.Context, db sessionReader, handle, issuer string) (individualProfile, error) {
	var p individualProfile
	err := db.QueryRow(ctx, `SELECT a.id,p.name,s.mfa,rights.grants FROM rumo.individual_sessions s CROSS JOIN `+identityAccounts+activeIdentity+` FOR SHARE OF s`, tokenHash(handle), issuer).Scan(&p.Account, &p.Name, &p.MFA, &p.Grants)
	return p, err
}

func (a individualLogin) activity(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(c.Value) {
		authFailure(w)
		return
	}
	tag, err := a.db.Exec(r.Context(), `UPDATE rumo.individual_sessions s SET last_seen=clock_timestamp() FROM `+identityAccounts+activeIdentity, tokenHash(c.Value), a.config.Issuer)
	if err != nil {
		loginUnavailable(w)
		return
	}
	if tag.RowsAffected() == 0 {
		authFailure(w)
		return
	}
	w.WriteHeader(204)
}
func (a individualLogin) session(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		authFailure(w)
		return
	}
	profile, err := individualSession(r.Context(), a.db, cookie.Value, a.config.Issuer)
	if errors.Is(err, pgx.ErrNoRows) {
		authFailure(w)
		return
	}
	if err != nil {
		loginUnavailable(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(profile)
}

func (a individualLogin) logout(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(sessionCookie)
	if err == nil && validLoginToken(c.Value) {
		ctx := r.Context()
		err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			var account, home pgtype.UUID
			err := tx.QueryRow(ctx, `SELECT a.id,p.organization_id FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id
                JOIN rumo.individual_sessions s ON s.account_id=a.id WHERE s.token_hash=$1 AND s.issuer=$2 AND s.expires_at>statement_timestamp()
                AND s.last_seen>statement_timestamp()-interval '30 minutes' FOR UPDATE OF a`, tokenHash(c.Value), a.config.Issuer).Scan(&account, &home)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			event := "identity.logout"
			if r.URL.Path == "/auth/logout-all" {
				_, err = tx.Exec(ctx, `DELETE FROM rumo.individual_sessions WHERE account_id=$1`, account)
				event = "identity.logout_all"
			} else {
				_, err = tx.Exec(ctx, `DELETE FROM rumo.individual_sessions WHERE token_hash=$1`, tokenHash(c.Value))
			}
			if err != nil {
				return err
			}
			return recordLoginEvent(ctx, tx, account, home, event)
		})
		if err != nil {
			loginUnavailable(w)
			return
		}
	}
	loginCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
