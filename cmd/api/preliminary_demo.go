//go:build rumo_demo

package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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

// Client administration can operate before collection. The technical reviewer
// sees the client's observations in the same closed cycles as the assessment.
func (api demoAPI) withWorkingCycle(w http.ResponseWriter, r *http.Request, write bool, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	ac := assessmentAccess{cycle: cycle, org: org, actor: actorID(r)}
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, accessSQL+`, roles AS (
            SELECT g.role_code FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
            WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL
        ) SELECT EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin') FROM rumo.cycles
            WHERE id=$3 AND organization_id=$2 AND mode='official'
            AND (EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin') OR
                (NOT $4::boolean AND status='closed' AND EXISTS(SELECT 1 FROM roles WHERE role_code='cycle_reviewer')))
            FOR UPDATE`, ac.actor, org, cycle, write).Scan(&ac.client)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}

func (api demoAPI) preliminary(w http.ResponseWriter, r *http.Request) {
	var records []preliminaryRecord
	err := api.withWorkingCycle(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		records, err = loadPreliminary(r.Context(), tx, ac.cycle)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, records, nil)
}

func (api demoAPI) addPreliminary(w http.ResponseWriter, r *http.Request) {
	var in preliminaryInput
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Informe o identificador do registro.", 400)
		return
	}
	for _, s := range []string{in.Location, in.Observation, in.Source, in.Response} {
		if !validReviewText(s, 2000) {
			http.Error(w, "Preencha local e atividade, situação, fonte e providência em até 2.000 caracteres cada.", 400)
			return
		}
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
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
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
