package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func (a individualLogin) privateListening() assessmentHTTP {
	api := a.assessmentModule("escuta")
	if p := privateListeningConfig(); p != nil {
		api.suggestFieldTheme = a.listeningAssist(api, p, false)
		api.draftListening = a.listeningAssist(api, p, true)
	}
	return api
}

type listeningOperation struct {
	ac                assessmentAccess
	ticket            int64
	contract, feature string
	revision          int
}

// Reserve before calling the local service. A failed, cancelled or incomplete
// operation consumes its slot. Serialize different cycles of the same contract.
func (op *listeningOperation) reserve(ctx context.Context, tx pgx.Tx, p *privateListeningModel) error {
	if err := tx.QueryRow(ctx, `SELECT e.contract_id::text,e.revision FROM rumo.capacity_entries e
        JOIN rumo.capacity_contracts c ON c.id=e.contract_id AND c.organization_id=e.organization_id
        WHERE e.organization_id=$1 AND e.cycle_id=$2 FOR UPDATE OF c`, op.ac.org, op.ac.cycle).Scan(&op.contract, &op.revision); err != nil {
		return err
	}
	err := tx.QueryRow(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
        SELECT $1,$2,'listening.ai_reserved','cycle',$3,$4 WHERE $5::int>(
          SELECT count(*) FROM rumo.audit_events WHERE organization_id=$1 AND action='listening.ai_reserved'
          AND details->>'contract'=$6 AND occurred_at>=date_trunc('month',now(),'America/Fortaleza')
        ) RETURNING id`, op.ac.org, op.ac.actor, op.ac.cycle, map[string]any{
		"contract": op.contract, "contractRevision": op.revision, "feature": op.feature, "monthlyLimit": p.monthly,
		"provider": "ollama", "model": p.model, "modelDigest": p.digest, "promptVersion": fieldThemePromptVersion,
		"projectionVersion": 1, "currency": "BRL", "inputCentsPerMillion": p.inputRate, "outputCentsPerMillion": p.outputRate,
	}, p.monthly, op.contract).Scan(&op.ticket)
	if errors.Is(err, pgx.ErrNoRows) {
		return cycleError("O limite mensal da IA deste contrato foi atingido. Continue a revisão manualmente.")
	}
	return err
}

// Keep cost accounting independent of review changes, access revocations and
// cancellation of the original request. A missing result remains a reservation.
func (op listeningOperation) finish(ctx context.Context, a individualLogin, p *privateListeningModel, u fieldThemeResult, status string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	details := map[string]any{"reservation": op.ticket, "contract": op.contract, "contractRevision": op.revision, "feature": op.feature,
		"status": status, "inputTokens": u.InputTokens, "outputTokens": u.OutputTokens}
	if u.InputTokens+u.OutputTokens > 0 {
		details["estimatedMillionthsOfCentBRL"] = int64(p.inputRate)*int64(u.InputTokens) + int64(p.outputRate)*int64(u.OutputTokens)
	}
	_, err := a.db.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
        VALUES($1,$2,'listening.ai_finished','cycle',$3,$4)`, op.ac.org, op.ac.actor, op.ac.cycle, details)
	return err
}

func (a individualLogin) listeningAssist(api assessmentHTTP, p *privateListeningModel, draft bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in listeningDraftRequest
		var note struct{ Note string }
		op := listeningOperation{feature: "field_theme"}
		key := "theme"
		if draft {
			if !readJSON(w, r, &in) {
				return
			}
			op.feature = "listening_draft"
			key = "synthesis"
		} else {
			if !readJSON(w, r, &note) {
				return
			}
			note.Note = strings.TrimSpace(note.Note)
			if note.Note == "" || utf8.RuneCountInString(note.Note) > 1500 || strings.ContainsRune(note.Note, 0) {
				http.Error(w, "Escreva uma nota de até 1.500 caracteres.", 400)
				return
			}
		}
		ctx := r.Context()
		check := func(tx pgx.Tx, ac assessmentAccess) (int, error) {
			if !ac.reviewer {
				return 0, pgx.ErrNoRows
			}
			if draft {
				return in.check(ctx, tx, ac)
			}
			calc, err := ensureAssessment(ctx, tx, ac.cycle)
			if err == nil && len(calc.Scopes) == 0 {
				return 0, pgx.ErrNoRows
			}
			return 1, err
		}
		var people int
		var groups map[string]map[string]bool
		err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
			var err error
			if people, err = check(tx, ac); err != nil {
				return err
			}
			texts := draftTexts{note.Note: {"note"}}
			if draft {
				if texts, err = in.texts(ctx, tx, ac); err != nil {
					return err
				}
			}
			groups = privateListeningGroups(texts, people, !draft)
			if len(groups) == 0 {
				return nil
			}
			op.ac = ac
			return op.reserve(ctx, tx, p)
		})
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		if len(groups) == 0 {
			writeOne(w, 200, map[string]string{key: ""}, nil)
			return
		}
		// The inference runs without any database connection or cycle lock.
		usage, inferenceErr := p.classify(ctx, groups)
		status := "failed"
		if inferenceErr == nil {
			err = api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
				if ac.actor != op.ac.actor {
					return pgx.ErrNoRows
				}
				_, err := check(tx, ac)
				return err
			})
			status = "completed"
			if err != nil {
				status = "discarded"
			}
		}
		if logErr := op.finish(ctx, a, p, usage, status); inferenceErr != nil || logErr != nil {
			http.Error(w, "A IA local não está disponível. Continue a revisão manualmente.", 503)
			return
		}
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		output := usage.Theme
		if draft && output != "" {
			output = composeListeningDraft(in.Basis, people, map[string]map[string]bool{output: groups[output]})
		}
		writeOne(w, 200, map[string]string{key: output}, nil)
	}
}
