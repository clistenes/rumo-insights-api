package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var inviteRoles = []string{"client_monitor", "journey_member", "plan_member", "client_admin"}
var errIndividualSession = errors.New("individual session expired")
var errInviteChanged = errors.New("invitation already used or changed")

type accountInviteForm struct {
	ID, MonitorCycle  pgtype.UUID
	Name, Email, Role string
}

func inviteAddress(addr string) bool {
	v, err := mail.ParseAddress(addr)
	return err == nil && v.Address == addr && len(addr) <= 254 && !strings.ContainsAny(addr, "\r\n")
}

func inviteFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errIndividualSession):
		authFailure(w)
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "Convite ou empresa indisponível.", 404)
	case errors.Is(err, errInviteChanged):
		http.Error(w, "O convite mudou ou já existe para este contato e papel.", 409)
	default:
		loginUnavailable(w)
	}
}

func (a individualLogin) invitations(w http.ResponseWriter, r *http.Request) {
	var org, id pgtype.UUID
	if org.Scan(chi.URLParam(r, "id")) != nil {
		http.Error(w, "Empresa inválida.", 400)
		return
	}
	decision := chi.URLParam(r, "invitation")
	if decision != "" && id.Scan(decision) != nil {
		http.Error(w, "Convite inválido.", 400)
		return
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		authFailure(w)
		return
	}
	var form accountInviteForm
	if r.Method == http.MethodPost && decision == "" {
		f := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		f.DisallowUnknownFields()
		if err = f.Decode(&form); err != nil || f.Decode(new(any)) != io.EOF {
			http.Error(w, "Convite inválido.", 400)
			return
		}
		form.Name = strings.TrimSpace(form.Name)
		form.Email = strings.TrimSpace(form.Email)
		if !form.ID.Valid || len([]rune(form.Name)) < 1 || len([]rune(form.Name)) > 150 || !inviteAddress(form.Email) ||
			!slices.Contains(inviteRoles, form.Role) || form.MonitorCycle.Valid && form.Role != "client_monitor" {
			http.Error(w, "Confira nome, e-mail e papel do convite.", 400)
			return
		}
	}
	ctx := r.Context()
	var result json.RawMessage
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		var owner pgtype.UUID
		err = tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id=$2 AND o.id IN (`+clientScope+`)
            AND rumo.contract_access(o.id) IN ('active','warning') FOR UPDATE OF o`, profile.Account, org).Scan(&owner)
		if err != nil {
			return err
		}
		if r.Method == http.MethodGet {
			return tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',i.id,'name',p.name,'email',i.email,'role',i.role_code,
                'monitorCycle',i.monitor_cycle_id,'cycleName',(SELECT c.name FROM rumo.cycles c WHERE c.id=i.monitor_cycle_id AND c.organization_id=i.organization_id),
                'state',CASE WHEN i.state='pending' AND i.expires_at<=statement_timestamp() THEN 'expired' ELSE i.state END,
                'usable',EXISTS(SELECT FROM rumo.usable_account_invitations u WHERE u.id=i.id),'expires',i.expires_at,'delivery',i.mail_state)
                ORDER BY i.created_at DESC,i.id),'[]') FROM rumo.account_invitations i JOIN rumo.people p ON p.id=i.person_id
                WHERE i.organization_id=$1 AND i.issuer=$2`, org, a.config.Issuer).Scan(&result)
		}
		if decision != "" {
			var state string
			err = tx.QueryRow(ctx, `SELECT state FROM rumo.account_invitations WHERE organization_id=$1 AND id=$2 AND issuer=$3 FOR UPDATE`, org, id, a.config.Issuer).Scan(&state)
			if err != nil {
				return err
			}
			if state == "revoked" {
				return nil
			}
			if state != "pending" {
				return errInviteChanged
			}
			_, err = tx.Exec(ctx, `UPDATE rumo.account_invitations SET state='revoked',decided_at=clock_timestamp(),
                mail_state=CASE WHEN mail_state='queued' THEN 'cancelled' ELSE mail_state END WHERE id=$1`, id)
			if err != nil {
				return err
			}
			return recordInviteEvent(ctx, tx, org, profile.Account, id, "identity.invitation_revoked")
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT organization_id=$2 AND author_id=$3 AND lower(email)=lower($4) AND role_code=$5 AND issuer=$6
            AND monitor_cycle_id IS NOT DISTINCT FROM $7
            FROM rumo.account_invitations WHERE id=$1`, form.ID, org, profile.Account, form.Email, form.Role, a.config.Issuer, form.MonitorCycle).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return errInviteChanged
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if form.MonitorCycle.Valid {
			if err = checkMonitorCycle(ctx, tx, org, form.MonitorCycle, a.config.Issuer); err != nil {
				return err
			}
		}
		var person pgtype.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM rumo.people WHERE organization_id=$1 AND lower(btrim(email))=lower($2) AND archived_at IS NULL FOR SHARE`, org, form.Email).Scan(&person)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO rumo.people(organization_id,name,email) VALUES($1,$2,$3) ON CONFLICT DO NOTHING RETURNING id`, org, form.Name, form.Email).Scan(&person)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.account_invitations SET state='expired',decided_at=clock_timestamp(),mail_state=CASE WHEN mail_state='queued' THEN 'cancelled' ELSE mail_state END
            WHERE organization_id=$1 AND person_id=$2 AND role_code=$3 AND state='pending' AND expires_at<=statement_timestamp()`, org, person, form.Role)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.account_invitations(id,organization_id,person_id,email,role_code,issuer,author_id,author_grant,monitor_cycle_id)
            SELECT $1,$2,$3,$4,$5,$6,$7,g.id,$8 FROM rumo.access_grants g WHERE g.account_id=$7 AND g.organization_id=$2 AND g.role_code='client_admin' AND g.revoked_at IS NULL
            AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp()) ORDER BY g.granted_at DESC,g.id LIMIT 1 ON CONFLICT DO NOTHING`, form.ID, org, person, form.Email, form.Role, a.config.Issuer, profile.Account, form.MonitorCycle)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errInviteChanged
		}
		return recordInviteEvent(ctx, tx, org, profile.Account, form.ID, "identity.invitation_created")
	})
	if err != nil {
		inviteFailure(w, err)
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"invitations": result, "emailEnabled": a.config.Mail != nil})
		return
	}
	if decision != "" {
		w.WriteHeader(204)
		return
	}
	w.WriteHeader(201)
}
func recordInviteEvent(ctx context.Context, tx pgx.Tx, org, account, id pgtype.UUID, event string) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,resource_type,resource_id,action) VALUES($1,$2,'account_invitation',$3,$4)`, org, account, id, event)
	return err
}

func checkMonitorCycle(ctx context.Context, tx pgx.Tx, org, cycle pgtype.UUID, issuer string) error {
	var id pgtype.UUID
	return tx.QueryRow(ctx, `SELECT c.id FROM rumo.cycles c
        WHERE c.organization_id=$1 AND c.id=$2 AND c.mode='official' AND c.opened_at IS NOT NULL
        AND `+nativeCycleInIssuer("$3")+`
        AND (SELECT count(*)=2 FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code IN ('ciclo','resultados') AND available)
        FOR UPDATE OF c`, org, cycle, issuer).Scan(&id)
}

func acceptAccountInvitation(ctx context.Context, tx pgx.Tx, invite pgtype.UUID, issuer, subject, email string, verified, mfa bool) error {
	if !verified || !inviteAddress(email) {
		return pgx.ErrNoRows
	}
	var org, person, author, account, cycle pgtype.UUID
	var role string
	err := tx.QueryRow(ctx, `SELECT i.organization_id,i.person_id,i.author_id,i.role_code,i.monitor_cycle_id FROM rumo.account_invitations i JOIN rumo.usable_account_invitations u ON u.id=i.id
        WHERE i.id=$1 AND i.issuer=$2 AND lower(i.email)=lower($3) FOR UPDATE OF i`, invite, issuer, email).Scan(&org, &person, &author, &role, &cycle)
	if err != nil {
		return err
	}
	if role == "client_admin" && !mfa {
		return pgx.ErrNoRows
	}
	if cycle.Valid {
		if err = checkMonitorCycle(ctx, tx, org, cycle, issuer); err != nil {
			return err
		}
	}
	// Preserve the existing issuer/subject binding, including an account with roles in other companies.
	_, err = tx.Exec(ctx, `INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, person, issuer, subject)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT a.id FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations h ON h.id=p.organization_id
        WHERE a.identity_issuer=$1 AND a.identity_subject=$2 AND a.disabled_at IS NULL AND p.archived_at IS NULL AND h.archived_at IS NULL
        AND NOT EXISTS(SELECT FROM rumo.accounts other WHERE other.person_id=$3 AND other.id<>a.id) FOR UPDATE OF a`, issuer, subject, person).Scan(&account)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.access_grants(account_id,organization_id,role_code,granted_by,justification)
        SELECT $1,$2,$3,$4,'Convite individual aceito' WHERE NOT EXISTS(SELECT FROM rumo.access_grants g WHERE g.account_id=$1 AND g.organization_id=$2
        AND g.role_code=$3 AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp()))`, account, org, role, author)
	if err != nil {
		return err
	}
	if cycle.Valid {
		// A pending invitation must not undo a newer revocation. The cycle
		// lock held above also serializes this check with manual grants.
		var current, revoked bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.cycle_monitors WHERE cycle_id=$1 AND account_id=$2 AND revoked_at IS NULL),
            EXISTS(SELECT FROM rumo.cycle_monitors WHERE cycle_id=$1 AND account_id=$2 AND revoked_at>=
                (SELECT created_at FROM rumo.account_invitations WHERE id=$3))`, cycle, account, invite).Scan(&current, &revoked)
		if err != nil {
			return err
		}
		if revoked {
			return pgx.ErrNoRows
		}
		if !current {
			ac := assessmentAccess{actor: author, org: org, cycle: cycle}
			if err = saveMonitor(ctx, tx, ac, monitorChange{AccountID: account}); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE rumo.account_invitations SET state='accepted',accepted_by=$2,decided_at=clock_timestamp(),mail_state=CASE WHEN mail_state='queued' THEN 'cancelled' ELSE mail_state END WHERE id=$1`, invite, account)
	if err != nil {
		return err
	}
	return recordInviteEvent(ctx, tx, org, account, invite, "identity.invitation_accepted")
}

func accountInviteURL(frontend string, id pgtype.UUID) string {
	return frontend + "/#convite=" + url.QueryEscape(id.String())
}
