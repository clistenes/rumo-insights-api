package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"time"
)

type preliminaryInput struct {
	ID          pgtype.UUID `json:"id"`
	Location    string      `json:"location"`
	Observation string      `json:"observation"`
	Source      string      `json:"source"`
	Response    string      `json:"response"`
}

type preliminaryRecord struct {
	ID          string    `json:"id"`
	Location    string    `json:"location"`
	Observation string    `json:"observation"`
	Source      string    `json:"source"`
	Response    string    `json:"response"`
	Author      string    `json:"author"`
	At          time.Time `json:"at"`
}

func loadPreliminary(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID) ([]preliminaryRecord, error) {
	rows, err := tx.Query(ctx, `SELECT h.id::text,h.location_activity,h.observation,h.source,h.immediate_response,p.name,h.recorded_at
        FROM rumo.preliminary_hazards h JOIN rumo.accounts a ON a.id=h.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE h.cycle_id=$1 ORDER BY h.recorded_at DESC,h.id`, cycle)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[preliminaryRecord])
}

func readPreliminary(w http.ResponseWriter, r *http.Request) (preliminaryInput, bool) {
	var in preliminaryInput
	if !readLimitedJSON(w, r, &in, 65536) {
		return in, false
	}
	if !in.ID.Valid {
		http.Error(w, "Informe o identificador do registro.", 400)
		return in, false
	}
	for _, s := range []string{in.Location, in.Observation, in.Source, in.Response} {
		if !validReviewText(s, 2000) {
			http.Error(w, "Preencha local e atividade, situação, fonte e providência em até 2.000 caracteres cada.", 400)
			return in, false
		}
	}
	return in, true
}

func savePreliminary(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in preliminaryInput) error {
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.preliminary_hazards
            (cycle_id,id,organization_id,location_activity,observation,source,immediate_response,author_id)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (cycle_id,id) DO NOTHING`,
		ac.cycle, in.ID, ac.org, in.Location, in.Observation, in.Source, in.Response, ac.actor)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return recordAssessmentEvent(ctx, tx, ac, "preliminary.recorded", map[string]string{"record": in.ID.String()})
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT (location_activity,observation,source,immediate_response,author_id)=($3,$4,$5,$6,$7)
            FROM rumo.preliminary_hazards WHERE cycle_id=$1 AND id=$2`, ac.cycle, in.ID, in.Location, in.Observation, in.Source, in.Response, ac.actor).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return cycleError("O identificador já foi usado para outro registro.")
	}
	return nil
}
