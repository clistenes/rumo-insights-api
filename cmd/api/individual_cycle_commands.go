package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type cycleCommand struct {
	ID        pgtype.UUID
	Action    string
	Sector    pgtype.UUID
	Time      time.Time
	InviteKey string
	Confirmed bool
}

func (in cycleCommand) valid() bool {
	if in.Action == "recover-invite" {
		return in.ID.Valid && validLoginToken(in.InviteKey) && !in.Sector.Valid && in.Time.IsZero()
	}
	if !in.ID.Valid || !slices.Contains([]string{"test", "open", "suspend", "resume", "extend", "close", "rotate-invite", "sector-invite", "revoke-invites", "schedule", "cancel-schedule"}, in.Action) {
		return false
	}
	link := in.createsInvite()
	return (link && validLoginToken(in.InviteKey) || !link && in.InviteKey == "") && (in.Action == "sector-invite") == in.Sector.Valid &&
		(in.Action == "schedule" || in.Action == "extend") == !in.Time.IsZero() && ((in.Action != "close" && in.Action != "suspend") || in.Confirmed)
}
func (in cycleCommand) createsInvite() bool {
	return slices.Contains([]string{"test", "open", "schedule", "sector-invite", "rotate-invite"}, in.Action)
}

// Both the browser's per-command secret and the database salt are needed to recover a link on retry.
func (in cycleCommand) invite(salt []byte) []byte {
	if len(salt) == 0 {
		return nil
	}
	h := hmac.New(sha256.New, []byte(in.InviteKey))
	h.Write(salt)
	return h.Sum(nil)
}
func (a individualLogin) cycleCommands(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(c.Value) {
		authFailure(w)
		return
	}
	var ac assessmentAccess
	if ac.org.Scan(chi.URLParam(r, "id")) != nil || ac.cycle.Scan(chi.URLParam(r, "cycleID")) != nil {
		http.NotFound(w, r)
		return
	}
	var in cycleCommand
	if r.Method == http.MethodPost {
		if !readLimitedJSON(w, r, &in, 4096) {
			return
		}
		if !in.valid() {
			http.Error(w, "Confira a operação, a confirmação e os dados do ciclo.", 400)
			return
		}
	}
	ctx := r.Context()
	var result cycleResult
	var view json.RawMessage
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := individualSession(ctx, tx, c.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		ac.actor = p.Account
		if err = authorizeCyclePreparation(ctx, tx, ac.actor, ac.org); err != nil {
			return err
		}
		const nativeCycle = ` FROM rumo.cycles c JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
   WHERE e.issuer=$1 AND c.organization_id=$2 AND c.id=$3 AND c.mode='official'`
		if r.Method == http.MethodGet {
			return tx.QueryRow(ctx, `SELECT jsonb_build_object('status',c.status,'deadline',c.response_deadline_at,'scheduled',c.scheduled_start_at,
    'eligible',c.eligible_count,'draftSettings',CASE WHEN c.status='draft' AND EXISTS(SELECT FROM rumo.company_menu(c.organization_id,`+publishedMenu+`) WHERE code='v7config' AND available) THEN c.settings END,
    'expired',c.response_deadline_at<=clock_timestamp(),'sectors',COALESCE(c.scope_snapshot->'sectors',`+cycleSectorSnapshot+`),
    'test',(SELECT jsonb_build_object('id',t.id,'status',t.status,'completed',(SELECT count(*) FROM rumo_survey.submissions s WHERE s.cycle_id=t.id))
        FROM rumo.cycles t WHERE t.test_for_cycle_id=c.id AND t.mode='test' AND c.status IN ('draft','scheduled')
        AND (t.status='open' OR EXISTS(SELECT FROM rumo.rehearsal_assessments x WHERE x.cycle_id=t.id))
        ORDER BY t.opened_at DESC,t.id LIMIT 1))`+nativeCycle, a.config.Issuer, ac.org, ac.cycle).Scan(&view)
		}
		state := cycleState{Org: ac.org, ID: ac.cycle, Native: true}
		var digest string
		if err = tx.QueryRow(ctx, `SELECT c.mode,c.status,c.response_deadline_at,c.response_deadline_at>clock_timestamp(),e.package_digest`+nativeCycle+` FOR UPDATE OF c`, a.config.Issuer, ac.org, ac.cycle).Scan(&state.Mode, &state.Status, &state.Deadline, &state.FutureDeadline, &digest); err != nil {
			return err
		}
		result, err = executeCycleCommand(ctx, tx, state, ac.actor, in, digest)
		return err
	})
	var conflict cycleError
	switch {
	case errors.Is(err, errIndividualSession):
		authFailure(w)
	case errors.Is(err, pgx.ErrNoRows):
		http.NotFound(w, r)
	case errors.As(err, &conflict):
		http.Error(w, conflict.Error(), 409)
	case err != nil:
		loginUnavailable(w)
	default:
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write(view)
		} else {
			_ = json.NewEncoder(w).Encode(result)
		}
	}
}
func executeCycleCommand(ctx context.Context, tx pgx.Tx, c cycleState, actor pgtype.UUID, in cycleCommand, digest string) (cycleResult, error) {
	var result cycleResult
	in.Time = in.Time.UTC()
	data, err := json.Marshal(in)
	if err != nil {
		return result, err
	}
	hash := sha256.Sum256(data)
	var salt, prior []byte
	var requester pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT actor_id,request_hash,result_cycle::text,invite_salt FROM rumo.cycle_commands WHERE cycle_id=$1 AND id=$2`, c.ID, in.ID).Scan(&requester, &prior, &result.ID, &salt)
	if err == nil {
		// Recovery only reads a previously issued link. Revalidate the issuing account,
		// the per-command secret, the current grant and the invitation's lifetime.
		if in.Action == "recover-invite" && (requester != actor || salt == nil) {
			return cycleResult{}, pgx.ErrNoRows
		}
		if requester != actor || (in.Action != "recover-invite" && !bytes.Equal(hash[:], prior)) {
			return cycleResult{}, cycleError("O identificador já pertence a outra operação.")
		}
		if salt != nil {
			raw := in.invite(salt)
			h := sha256.Sum256(raw)
			var active bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo_survey.invites i JOIN rumo.cycles c ON i.cycle_id=c.id WHERE i.cycle_id=$1 AND i.token_digest=$2 AND i.revoked_at IS NULL
   AND c.status IN ('open','suspended','scheduled') AND i.expires_at>clock_timestamp())`, result.ID, h[:]).Scan(&active); err != nil {
				return result, err
			}
			if active {
				result.Token = base64.RawURLEncoding.EncodeToString(raw)
			}
		}
		return result, nil
	}
	if in.Action == "recover-invite" || !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	if !in.Time.IsZero() && !in.Time.After(time.Now()) {
		return result, cycleError("Informe uma data futura.")
	}
	if slices.Contains([]string{"test", "open", "schedule"}, in.Action) {
		pkg, err := currentNativePackage()
		if err != nil {
			return result, err
		}
		if digest != pkg.Digest {
			return result, cycleError("A edição do ciclo requer o pacote metodológico correspondente.")
		}
	}
	if in.createsInvite() {
		salt = make([]byte, 32)
		if _, err = rand.Read(salt); err != nil {
			return result, err
		}
		c.InviteBytes = in.invite(salt)
	}
	result, err = applyCycleAction(ctx, tx, c, actor, in.Action, in.Time, in.Sector)
	if err != nil {
		return result, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_commands(cycle_id,id,actor_id,request_hash,invite_salt,result_cycle) VALUES($1,$2,$3,$4,$5,$6)`, c.ID, in.ID, actor, hash[:], salt, result.ID)
	return result, err
}
