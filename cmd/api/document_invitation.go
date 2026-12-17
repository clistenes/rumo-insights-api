package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
	"time"
)

type guestInvite struct {
	ID       pgtype.UUID
	Cycle    pgtype.UUID
	Org      pgtype.UUID
	Revision int
	Email    string
	Expires  time.Time
}

func (inv guestInvite) event(ctx context.Context, tx pgx.Tx, kind string, doc string) error {
	details := map[string]any{"invite": inv.ID.String(), "revision": inv.Revision}
	if doc != "" {
		details["document"] = doc
	}
	return recordAssessmentEvent(ctx, tx, assessmentAccess{org: inv.Org, cycle: inv.Cycle}, "document."+kind, details)
}

// Lock the same cycle as a selection or release change, then read the
// currently committed invitation, recipient and expiry within that lock.
func activeInvite(ctx context.Context, tx pgx.Tx, id pgtype.UUID, issuer string) (guestInvite, error) {
	var inv guestInvite
	err := tx.QueryRow(ctx, `SELECT c.id FROM rumo.cycles c JOIN rumo.document_invitations i ON i.cycle_id=c.id WHERE i.id=$1 AND i.issuer IS NOT DISTINCT FROM NULLIF($2,'') FOR SHARE OF c`, id, issuer).Scan(&inv.Cycle)
	if err != nil {
		return inv, err
	}
	err = tx.QueryRow(ctx, `SELECT i.id,c.organization_id,i.revision,i.recipient,i.expires_at FROM rumo.document_invitations i JOIN rumo.cycles c ON c.id=i.cycle_id
        JOIN rumo.organizations o ON o.id=c.organization_id WHERE i.id=$1 AND rumo.contract_access(o.id) NOT IN ('signed_only','expired') AND i.revoked_at IS NULL AND i.expires_at>clock_timestamp() AND o.archived_at IS NULL
        AND (i.issuer IS NULL OR (c.mode='official' AND EXISTS(SELECT FROM rumo.company_menu(o.id,`+publishedMenu+`) WHERE code='fiscal' AND available)))
        AND i.revision=(SELECT max(revision) FROM rumo.document_selections WHERE cycle_id=i.cycle_id) FOR UPDATE OF i`, id).Scan(&inv.ID, &inv.Org, &inv.Revision, &inv.Email, &inv.Expires)
	return inv, err
}
func codeDigest(id pgtype.UUID, code string) []byte {
	sum := sha256.Sum256([]byte(id.String() + " " + strings.ToUpper(strings.TrimSpace(code))))
	return sum[:]
}

// Both guest endpoints keep their existing response bodies, including the
// empty response when the individual login sets an HttpOnly cookie.
type guestDeadlines struct {
	invite, access, resend time.Time
}

func (d guestDeadlines) write(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Expose-Headers", "Rumo-Invite-Expires, Rumo-Access-Expires, Rumo-Resend-At")
	h.Set("Rumo-Invite-Expires", d.invite.UTC().Format(time.RFC3339Nano))
	if !d.access.IsZero() {
		h.Set("Rumo-Access-Expires", d.access.UTC().Format(time.RFC3339Nano))
	}
	if !d.resend.IsZero() {
		h.Set("Rumo-Resend-At", d.resend.UTC().Format(time.RFC3339Nano))
	}
}

func requestDocumentCode(ctx context.Context, tx pgx.Tx, inv guestInvite, send func(context.Context, string, string, string) error) (guestDeadlines, error) {
	deadlines := guestDeadlines{invite: inv.Expires}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return deadlines, err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(random[:])
	var sent time.Time
	err := tx.QueryRow(ctx, `UPDATE rumo.document_invitations SET code_hash=$2,code_sent_at=clock_timestamp(),attempts=0 WHERE id=$1
            AND (code_sent_at IS NULL OR code_sent_at<clock_timestamp()-interval '1 minute') RETURNING code_sent_at`, inv.ID, codeDigest(inv.ID, code)).Scan(&sent)
	available := true
	if errors.Is(err, pgx.ErrNoRows) {
		// A second tab may request the same code during the one-minute wait.
		err = tx.QueryRow(ctx, `SELECT code_sent_at,code_hash IS NOT NULL AND attempts<5
            FROM rumo.document_invitations WHERE id=$1`, inv.ID).Scan(&sent, &available)
	} else if err == nil {
		if err = inv.event(ctx, tx, "code_requested", ""); err == nil {
			err = send(ctx, inv.Email, "Codigo de acesso aos documentos", "Seu código de uso único é "+code+". Ele vale por dez minutos.")
		}
	}
	if err != nil {
		return deadlines, err
	}
	deadlines.resend = sent.Add(time.Minute)
	if available {
		deadlines.access = sent.Add(10 * time.Minute)
		if deadlines.access.After(inv.Expires) {
			deadlines.access = inv.Expires
		}
	}
	return deadlines, nil
}

func verifyDocumentCode(ctx context.Context, tx pgx.Tx, inv guestInvite, code string) (string, guestDeadlines, error) {
	deadlines := guestDeadlines{invite: inv.Expires}
	var digest []byte
	err := tx.QueryRow(ctx, `UPDATE rumo.document_invitations SET attempts=attempts+1 WHERE id=$1 AND code_hash IS NOT NULL
            AND code_sent_at>clock_timestamp()-interval '10 minutes' AND attempts<5 RETURNING code_hash`, inv.ID).Scan(&digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", deadlines, nil
	}
	if err != nil {
		return "", deadlines, err
	}
	if subtle.ConstantTimeCompare(codeDigest(inv.ID, code), digest) != 1 {
		return "", deadlines, inv.event(ctx, tx, "code_rejected", "")
	}
	token := loginRandom()
	err = tx.QueryRow(ctx, `INSERT INTO rumo.document_guest_sessions(token_hash,invite_id,expires_at)
            SELECT $2,id,LEAST(expires_at,clock_timestamp()+interval '30 minutes') FROM rumo.document_invitations WHERE id=$1 RETURNING expires_at`, inv.ID, tokenHash(token)).Scan(&deadlines.access)
	if err != nil {
		return "", deadlines, err
	}
	if _, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET code_hash=NULL WHERE id=$1`, inv.ID); err != nil {
		return "", deadlines, err
	}
	return token, deadlines, inv.event(ctx, tx, "guest_verified", "")
}

type documentInvitationInput struct {
	ID       pgtype.UUID
	Email    string
	Expires  time.Time
	Revision int
}

func readDocumentInvitation(w http.ResponseWriter, r *http.Request) (documentInvitationInput, bool) {
	var in documentInvitationInput
	if !readLimitedJSON(w, r, &in, 8192) {
		return in, false
	}
	in.Email = strings.TrimSpace(in.Email)
	if !inviteAddress(in.Email) || !in.ID.Valid || !in.Expires.After(time.Now()) {
		http.Error(w, "Informe um destinatário e uma validade futura.", 400)
		return in, false
	}
	return in, true
}
func listDocumentInvitations(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, issuer string) (json.RawMessage, error) {
	var data json.RawMessage
	err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',i.id,'email',i.recipient,'revision',i.revision,
	'expires',i.expires_at,'delivery',i.mail_state,'status',CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=statement_timestamp() THEN 'expired'
	WHEN i.revision<>(SELECT max(revision) FROM rumo.document_selections WHERE cycle_id=i.cycle_id) THEN 'superseded' ELSE 'active' END)
	ORDER BY i.created_at DESC),'[]') FROM rumo.document_invitations i WHERE i.cycle_id=$1 AND i.issuer IS NOT DISTINCT FROM NULLIF($2,'')`, cycle, issuer).Scan(&data)
	return data, err
}
func storeDocumentInvitation(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in documentInvitationInput, issuer, visibility string) (bool, error) {
	revision, err := selectionRevision(ctx, tx, ac.cycle)
	if err != nil {
		return false, err
	}
	if revision != in.Revision {
		return false, cycleError("Confira a revisão atual antes de convidar.")
	}
	var available bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+selectionJoin+visibility+`)`, ac.cycle, revision).Scan(&available); err != nil {
		return false, err
	}
	if !available {
		return false, cycleError("Selecione as versões para este convite.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.document_invitations(id,cycle_id,revision,recipient,expires_at,author_id,issuer,mail_state)
	VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''),CASE WHEN $7<>'' THEN 'queued' END) ON CONFLICT(id) DO NOTHING`,
		in.ID, ac.cycle, revision, in.Email, in.Expires, ac.actor, issuer)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.document_invitations WHERE id=$1 AND cycle_id=$2 AND revision=$3
		AND recipient=$4 AND expires_at=$5 AND author_id=$6 AND issuer IS NOT DISTINCT FROM NULLIF($7,'') AND revoked_at IS NULL)`,
			in.ID, ac.cycle, revision, in.Email, in.Expires, ac.actor, issuer).Scan(&same)
		if err == nil && !same {
			err = cycleError("O convite já está registrado.")
		}
		return false, err
	}
	return true, recordAssessmentEvent(ctx, tx, ac, "document.invited", map[string]any{"invite": in.ID.String(), "revision": revision})
}
func revokeDocumentInvitation(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID, issuer string) error {
	var revoked bool
	err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM rumo.document_invitations WHERE id=$1 AND cycle_id=$2 AND issuer IS NOT DISTINCT FROM NULLIF($3,'') FOR UPDATE`, id, ac.cycle, issuer).Scan(&revoked)
	if err != nil || revoked {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET revoked_at=clock_timestamp(),code_hash=NULL,
	mail_state=CASE WHEN mail_state='queued' THEN 'cancelled' ELSE mail_state END WHERE id=$1`, id); err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "document.invite_revoked", map[string]string{"invite": id.String()})
}
