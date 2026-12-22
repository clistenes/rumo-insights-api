//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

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
		var err error
		data, err = listDocumentInvitations(r.Context(), tx, ac.cycle, "")
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, data, nil)
}

func (api demoAPI) createInvite(w http.ResponseWriter, r *http.Request) {
	in, ok := readDocumentInvitation(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		created, err := storeDocumentInvitation(ctx, tx, ac, in, "", documentVisible)
		if err != nil || !created {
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
		return revokeDocumentInvitation(ctx, tx, ac, id, "")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api demoAPI) requestGuestCode(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "inviteID")) != nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var deadlines guestDeadlines
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		inv, err := activeInvite(ctx, tx, id, "")
		if err != nil {
			return err
		}
		deadlines, err = requestDocumentCode(ctx, tx, inv, deliverInviteMail)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	deadlines.write(w)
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
	var deadlines guestDeadlines
	var token string
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		inv, err := activeInvite(ctx, tx, id, "")
		if err != nil {
			return err
		}
		token, deadlines, err = verifyDocumentCode(ctx, tx, inv, in.Code)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if token == "" {
		http.Error(w, "Código inválido ou vencido.", 403)
		return
	}
	deadlines.write(w)
	writeOne(w, 200, map[string]string{"token": token}, nil)
}

func (api demoAPI) endGuestSession(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Guest ")
	if !ok || !validLoginToken(token) || id.Scan(chi.URLParam(r, "inviteID")) != nil {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		_, err := endDocumentSession(ctx, tx, id, token, "")
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) withGuest(r *http.Request, fn func(pgx.Tx, guestInvite) error) error {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Guest ")
	if !ok || !validLoginToken(token) {
		return pgx.ErrNoRows
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var id pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT invite_id FROM rumo.document_guest_sessions WHERE token_hash=$1 AND expires_at>clock_timestamp()`, tokenHash(token)).Scan(&id)
		if err != nil {
			return err
		}
		inv, err := activeInvite(ctx, tx, id, "")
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
