package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

type assessmentAccess struct {
	cycle, org, actor           pgtype.UUID
	reviewer, client, planAdmin bool
	partnerRead, partnerEdit    bool
}

func recordAssessmentEvent(ctx context.Context, tx pgx.Tx, ac assessmentAccess, event string, details any) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.cycle_events(organization_id,cycle_id,actor_id,event_type,details)
        VALUES($1,$2,$3,$4,$5)`, ac.org, ac.cycle, ac.actor, event, details)
	return err
}

type cycleError string

func (e cycleError) Error() string { return string(e) }

func validReviewText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}

func readLimitedJSON(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		err = decoder.Decode(new(any))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "O conteúdo excede o tamanho permitido para esta operação.", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, "Corpo JSON inválido.", http.StatusBadRequest)
	}
	return false
}
