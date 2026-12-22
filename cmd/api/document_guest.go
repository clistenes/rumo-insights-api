package main

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const guestCookie = "__Host-rumo-document"

// A stale tab can send the browser's current cookie for a different invitation.
func endDocumentSession(ctx context.Context, tx pgx.Tx, id pgtype.UUID, token, issuer string) (bool, error) {
	result, err := tx.Exec(ctx, `DELETE FROM rumo.document_guest_sessions s USING rumo.document_invitations i
        WHERE s.token_hash=$1 AND s.invite_id=$2 AND i.id=s.invite_id
        AND i.issuer IS NOT DISTINCT FROM NULLIF($3,'')`, tokenHash(token), id, issuer)
	return result.RowsAffected() == 1, err
}

func (a individualLogin) documentGuestRoutes(r chi.Router) {
	r.Options("/{inviteID}/verify", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	r.Post("/{inviteID}/code", a.documentGuest("code"))
	r.Post("/{inviteID}/verify", a.documentGuest("verify"))
	r.Post("/{inviteID}/logout", a.documentGuest("logout"))
	r.Get("/{inviteID}/documents", a.documentGuest("documents"))
	r.Get("/{inviteID}/documents/{docID}/{format}", a.documentGuest("original"))
}
func (a individualLogin) documentGuest(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id, doc pgtype.UUID
		if id.Scan(chi.URLParam(r, "inviteID")) != nil || (page == "original" && doc.Scan(chi.URLParam(r, "docID")) != nil) {
			http.NotFound(w, r)
			return
		}
		var in struct{ Code string }
		if page == "verify" && !readLimitedJSON(w, r, &in, 4096) {
			return
		}
		cookie, err := r.Cookie(guestCookie)
		if (page == "documents" || page == "original" || page == "logout") && (err != nil || !validLoginToken(cookie.Value)) {
			http.NotFound(w, r)
			return
		}
		ctx := r.Context()
		var token string
		var ended bool
		var deadlines guestDeadlines
		var documents []selectedDocument
		var f documentFormat
		err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			if page == "logout" {
				var err error
				ended, err = endDocumentSession(ctx, tx, id, cookie.Value, a.config.Issuer)
				return err
			}
			inv, err := activeInvite(ctx, tx, id, a.config.Issuer)
			if err != nil {
				return err
			}
			switch page {
			case "code":
				if a.config.Mail == nil {
					return errors.New("document mail unavailable")
				}
				deadlines, err = requestDocumentCode(ctx, tx, inv, func(ctx context.Context, to, subject, body string) error {
					return a.config.Mail.send(ctx, to, subject, body, loginRandom())
				})
				return err
			case "verify":
				token, deadlines, err = verifyDocumentCode(ctx, tx, inv, in.Code)
				return err
			}
			var allowed bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.document_guest_sessions WHERE token_hash=$1 AND invite_id=$2 AND expires_at>clock_timestamp())`, tokenHash(cookie.Value), id).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
			if page == "documents" {
				documents, err = selectedVersionsVisible(ctx, tx, inv.Cycle, inv.Revision, individualDocumentVisible)
				if err != nil {
					return err
				}
				return inv.event(ctx, tx, "guest_viewed", "")
			}
			err = tx.QueryRow(ctx, `SELECT f.name,f.media_type,f.content FROM rumo.document_originals f WHERE f.cycle_id=$1 AND f.document_id=$3 AND f.format=$4
    AND EXISTS(SELECT 1`+selectionJoin+individualDocumentVisible+` AND s.document_id=f.document_id AND s.allow_download)`, inv.Cycle, inv.Revision, doc, chi.URLParam(r, "format")).Scan(&f.Name, &f.Media, &f.Bytes)
			if err != nil {
				return err
			}
			return inv.event(ctx, tx, "guest_downloaded", doc.String())
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			http.NotFound(w, r)
		case err != nil:
			loginUnavailable(w)
		case page == "verify" && token == "":
			http.Error(w, "Código inválido ou vencido.", 403)
		case page == "verify":
			deadlines.write(w)
			loginCookie(w, guestCookie, token, 1800)
			w.WriteHeader(204)
		case page == "logout":
			if ended {
				loginCookie(w, guestCookie, "", -1)
			}
			w.WriteHeader(204)
		case page == "code":
			deadlines.write(w)
			w.WriteHeader(204)
		case page == "documents":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(documents)
		default:
			w.Header().Set("Content-Type", f.Media)
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
			_, _ = w.Write(f.Bytes)
		}
	}
}
