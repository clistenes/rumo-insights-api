package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type journeyDraft struct {
	Revision int            `json:"revision"`
	Fields   *journeyChange `json:"fields"`
}

type journeyDraftCommand struct {
	journeyDraft
	Action string `json:"action"`
}

func (in journeyDraftCommand) valid(activity string) bool {
	if in.Revision < 0 || !slices.Contains([]string{"save", "discard", "publish"}, in.Action) {
		return false
	}
	if in.Action == "discard" {
		return in.Fields == nil
	}
	f := in.Fields
	if f == nil || f.Activity != activity || f.Revision < 0 {
		return false
	}
	if in.Action == "publish" {
		return f.valid()
	}
	return slices.Contains([]string{"pending", "underway", "completed", "inapplicable"}, f.Status) &&
		utf8.RuneCountInString(f.Responsible) <= 200 && utf8.RuneCountInString(f.Note) <= 2000 && !strings.ContainsRune(f.Responsible+f.Note, 0) &&
		len(f.Due) <= 10 && len(f.Started) <= 10 && len(f.Finished) <= 10
}
func (a individualLogin) journeyDraft(team bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var ac assessmentAccess
		activity := chi.URLParam(r, "task")
		if ac.org.Scan(chi.URLParam(r, "id")) != nil || ac.cycle.Scan(chi.URLParam(r, "cycleID")) != nil || !validReviewText(activity, 200) {
			http.Error(w, "Atividade inválida.", 400)
			return
		}
		writing := r.Method == http.MethodPost
		var command journeyDraftCommand
		if writing {
			if !readLimitedJSON(w, r, &command, 32768) {
				return
			}
			if !command.valid(activity) {
				http.Error(w, "Confira o andamento e os campos do rascunho.", 400)
				return
			}
		}
		ctx := r.Context()
		var draft journeyDraft
		err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
			if errors.Is(err, pgx.ErrNoRows) {
				return errIndividualSession
			}
			if err != nil {
				return err
			}
			ac.actor = profile.Account
			ac.client = !team
			// Private drafts can be read only while the actor still has permission to edit this task.
			if err := authorizeWorkspace(ctx, tx, ac, "draft", team, true, activity); err != nil {
				return err
			}
			if err := checkJourneyActivity(ctx, tx, ac.cycle, activity); err != nil {
				return err
			}
			var previousHash []byte
			err = tx.QueryRow(ctx, `SELECT revision,fields,request_hash FROM rumo.journey_activity_drafts
                WHERE cycle_id=$1 AND activity=$2 AND account_id=$3`, ac.cycle, activity, ac.actor).Scan(&draft.Revision, &draft.Fields, &previousHash)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !writing {
				return nil
			}
			payload, err := json.Marshal(command)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(payload)
			if draft.Revision != command.Revision {
				if draft.Revision == command.Revision+1 && bytes.Equal(previousHash, digest[:]) {
					return nil
				}
				return cycleError("O rascunho mudou em outra sessão. Consulte a versão atual.")
			}
			if command.Action == "publish" {
				if err := saveJourneyChange(ctx, tx, ac, *command.Fields); err != nil {
					return err
				}
			}
			draft.Revision++
			draft.Fields = nil
			if command.Action == "save" {
				draft.Fields = command.Fields
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.journey_activity_drafts(cycle_id,activity,account_id,revision,last_action,fields,request_hash)
                VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(cycle_id,activity,account_id) DO UPDATE
                SET revision=excluded.revision,fields=excluded.fields,request_hash=excluded.request_hash,last_action=excluded.last_action,modified_at=clock_timestamp()`,
				ac.cycle, activity, ac.actor, draft.Revision, command.Action, draft.Fields, digest[:])
			return err
		})
		var conflict cycleError
		switch {
		case errors.Is(err, errIndividualSession):
			authFailure(w)
		case errors.Is(err, pgx.ErrNoRows):
			http.Error(w, "Atividade indisponível.", 404)
		case errors.As(err, &conflict):
			http.Error(w, conflict.Error(), 409)
		case err != nil:
			loginUnavailable(w)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(draft)
		}
	}
}
