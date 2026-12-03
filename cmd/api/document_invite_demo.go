//go:build rumo_demo

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type guestInvite struct {
	ID       pgtype.UUID
	Cycle    pgtype.UUID
	Org      pgtype.UUID
	Revision int
	Email    string
}

func (inv guestInvite) event(ctx context.Context, tx pgx.Tx, kind string, doc string) error {
	details := map[string]any{"invite": inv.ID.String(), "revision": inv.Revision}
	if doc != "" {
		details["document"] = doc
	}
	return recordAssessmentEvent(ctx, tx, assessmentAccess{org: inv.Org, cycle: inv.Cycle}, "document."+kind, details)
}

// Development transport terminates in the local Compose mailbox.
func deliverInviteMail(ctx context.Context, to, subject, body string) error {
	return deliverLocalMail(ctx, "documentos@rumo.test", to, subject, body, "")
}

func deliverLocalMail(ctx context.Context, sender, to, subject, body, messageID string) error {
	return deliverLocalMessage(ctx, sender, to, subject, messageID, func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "Content-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", body)
		return err
	})
}

func deliverLocalMessage(ctx context.Context, sender, to, subject, messageID string, writeBody func(io.Writer) error) error {
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", "mailpit:1025")
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, "mailpit")
	if err != nil {
		return err
	}
	defer client.Close()
	if err = client.Mail(sender); err != nil {
		return err
	}
	if err = client.Rcpt(to); err != nil {
		return err
	}
	msg, err := client.Data()
	if err != nil {
		return err
	}
	if messageID != "" {
		if _, err = fmt.Fprintf(msg, "Message-ID: <%s>\r\n", messageID); err != nil {
			return err
		}
	}
	if _, err = fmt.Fprintf(msg, "From: Rumo Insights <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", sender, to, mime.QEncoding.Encode("utf-8", subject)); err != nil {
		return err
	}
	if err = writeBody(msg); err != nil {
		return err
	}
	return msg.Close()
}

func (api demoAPI) inviteList(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',i.id,'email',i.recipient,'revision',i.revision,
            'expires',i.expires_at,'status',CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=statement_timestamp() THEN 'expired'
            WHEN i.revision<>(SELECT max(revision) FROM rumo.document_selections WHERE cycle_id=i.cycle_id) THEN 'superseded' ELSE 'active' END)
            ORDER BY i.created_at DESC),'[]') FROM rumo.document_invitations i WHERE cycle_id=$1`, ac.cycle).Scan(&data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, data, nil)
}

func (api demoAPI) createInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       pgtype.UUID
		Email    string
		Expires  time.Time
		Revision int
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Email = strings.TrimSpace(in.Email)
	address, err := mail.ParseAddress(in.Email)
	if err != nil || address.Address != in.Email || strings.ContainsAny(in.Email, "\r\n") || len(in.Email) > 254 || !in.ID.Valid || !in.Expires.After(time.Now()) {
		http.Error(w, "Informe um destinatário e uma validade futura.", 400)
		return
	}
	ctx := r.Context()
	err = api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		revision, err := selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if revision != in.Revision {
			return cycleError("Confira a revisão atual antes de convidar.")
		}
		docs, err := selectedVersions(ctx, tx, ac.cycle, revision)
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			return cycleError("Selecione as versões para este convite.")
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT recipient=$3 AND revision=$4 AND expires_at=$5 AND author_id=$6 AND revoked_at IS NULL
            FROM rumo.document_invitations WHERE id=$1 AND cycle_id=$2`, in.ID, ac.cycle, in.Email, revision, in.Expires, ac.actor).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O convite já está registrado.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_invitations(id,cycle_id,revision,recipient,expires_at,author_id) VALUES($1,$2,$3,$4,$5,$6)`,
			in.ID, ac.cycle, revision, in.Email, in.Expires, ac.actor)
		if err != nil {
			return err
		}
		err = recordAssessmentEvent(ctx, tx, ac, "document.invited", map[string]any{"invite": in.ID.String(), "revision": revision})
		if err != nil {
			return err
		}
		link := strings.TrimRight(os.Getenv("FRONTEND_ORIGIN"), "/") + "/documentos/#" + in.ID.String()
		return deliverInviteMail(ctx, in.Email, "Convite para documentos", "Você recebeu um convite individual para consultar documentos do ciclo. Abra este endereço e solicite o código de acesso.\r\n"+link)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api demoAPI) revokeInvite(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "inviteID")) != nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var revoked bool
		err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM rumo.document_invitations WHERE id=$1 AND cycle_id=$2`, id, ac.cycle).Scan(&revoked)
		if err != nil || revoked {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET revoked_at=clock_timestamp(),code_hash=NULL WHERE id=$1`, id)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "document.invite_revoked", map[string]string{"invite": id.String()})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

// Lock the same cycle as a selection or release change, then read the
// currently committed invitation, recipient and expiry within that lock.
func activeInvite(ctx context.Context, tx pgx.Tx, id pgtype.UUID) (guestInvite, error) {
	var inv guestInvite
	err := tx.QueryRow(ctx, `SELECT c.id FROM rumo.cycles c JOIN rumo.document_invitations i ON i.cycle_id=c.id WHERE i.id=$1 FOR SHARE OF c`, id).Scan(&inv.Cycle)
	if err != nil {
		return inv, err
	}
	err = tx.QueryRow(ctx, `SELECT i.id,c.organization_id,i.revision,i.recipient FROM rumo.document_invitations i JOIN rumo.cycles c ON c.id=i.cycle_id
        JOIN rumo.organizations o ON o.id=c.organization_id WHERE i.id=$1 AND rumo.contract_access(o.id) NOT IN ('signed_only','expired') AND i.revoked_at IS NULL AND i.expires_at>clock_timestamp() AND o.archived_at IS NULL
        AND i.revision=(SELECT max(revision) FROM rumo.document_selections WHERE cycle_id=i.cycle_id) FOR UPDATE OF i`, id).Scan(&inv.ID, &inv.Org, &inv.Revision, &inv.Email)
	return inv, err
}
func codeDigest(id pgtype.UUID, code string) []byte {
	sum := sha256.Sum256([]byte(id.String() + " " + strings.ToUpper(strings.TrimSpace(code))))
	return sum[:]
}
func (api demoAPI) requestGuestCode(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "inviteID")) != nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		inv, err := activeInvite(ctx, tx, id)
		if err != nil {
			return err
		}
		var random [8]byte
		if _, err = rand.Read(random[:]); err != nil {
			return err
		}
		code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(random[:])
		res, err := tx.Exec(ctx, `UPDATE rumo.document_invitations SET code_hash=$2,code_sent_at=clock_timestamp(),attempts=0 WHERE id=$1
            AND (code_sent_at IS NULL OR code_sent_at<clock_timestamp()-interval '1 minute')`, id, codeDigest(id, code))
		if err != nil || res.RowsAffected() == 0 {
			return err
		}
		if err = inv.event(ctx, tx, "code_requested", ""); err != nil {
			return err
		}
		return deliverInviteMail(ctx, inv.Email, "Codigo de acesso aos documentos", "Seu código de uso único é "+code+". Ele vale por dez minutos.")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func (api demoAPI) verifyGuestCode(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !readJSON(w, r, &in) {
		return
	}
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "inviteID")) != nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var token string
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		inv, err := activeInvite(ctx, tx, id)
		if err != nil {
			return err
		}
		var digest []byte
		err = tx.QueryRow(ctx, `UPDATE rumo.document_invitations SET attempts=attempts+1 WHERE id=$1 AND code_hash IS NOT NULL
            AND code_sent_at>clock_timestamp()-interval '10 minutes' AND attempts<5 RETURNING code_hash`, id).Scan(&digest)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(codeDigest(id, in.Code), digest) != 1 {
			return inv.event(ctx, tx, "code_rejected", "")
		}
		var random [32]byte
		if _, err = rand.Read(random[:]); err != nil {
			return err
		}
		token = base64.RawURLEncoding.EncodeToString(random[:])
		hash := sha256.Sum256([]byte(token))
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_guest_sessions(token_hash,invite_id,expires_at)
            SELECT $2,id,LEAST(expires_at,clock_timestamp()+interval '30 minutes') FROM rumo.document_invitations WHERE id=$1`, id, hash[:])
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET code_hash=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		return inv.event(ctx, tx, "guest_verified", "")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if token == "" {
		http.Error(w, "Código inválido ou vencido.", 403)
		return
	}
	writeOne(w, 200, map[string]string{"token": token}, nil)
}

func (api demoAPI) withGuest(r *http.Request, fn func(pgx.Tx, guestInvite) error) error {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Guest ")
	if !ok || len(token) != 43 {
		return pgx.ErrNoRows
	}
	hash := sha256.Sum256([]byte(token))
	ctx := r.Context()
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var id pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT invite_id FROM rumo.document_guest_sessions WHERE token_hash=$1 AND expires_at>clock_timestamp()`, hash[:]).Scan(&id)
		if err != nil {
			return err
		}
		inv, err := activeInvite(ctx, tx, id)
		if err != nil {
			return err
		}
		return fn(tx, inv)
	})
}
func (api demoAPI) guestDocuments(w http.ResponseWriter, r *http.Request) {
	var data []selectedDocument
	ctx := r.Context()
	err := api.withGuest(r, func(tx pgx.Tx, inv guestInvite) error {
		var err error
		data, err = selectedVersions(ctx, tx, inv.Cycle, inv.Revision)
		if err != nil {
			return err
		}
		return inv.event(ctx, tx, "guest_viewed", "")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, data, nil)
}
func (api demoAPI) guestOriginal(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "docID")) != nil {
		http.NotFound(w, r)
		return
	}
	var name string
	var data []byte
	ctx := r.Context()
	err := api.withGuest(r, func(tx pgx.Tx, inv guestInvite) error {
		err := tx.QueryRow(ctx, `SELECT f.name,f.content FROM rumo.document_originals f WHERE f.cycle_id=$1 AND f.document_id=$3 AND f.format=$4
            AND EXISTS(SELECT 1`+selectedDocuments+` AND s.document_id=f.document_id AND s.allow_download)`,
			inv.Cycle, inv.Revision, id, chi.URLParam(r, "format")).Scan(&name, &data)
		if err != nil {
			return err
		}
		return inv.event(ctx, tx, "guest_downloaded", id.String())
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, data)
}
