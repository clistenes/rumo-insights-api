//go:build rumo_demo

package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api demoAPI) adaptJourney(w http.ResponseWriter, r *http.Request) {
	in, ok := readJourneyStructure(w, r)
	if !ok {
		return
	}
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return saveJourneyStructure(r.Context(), tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) setJourneyPreference(w http.ResponseWriter, r *http.Request) {
	var in struct{ Receive *bool }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Receive == nil {
		http.Error(w, "Informe a preferência.", 400)
		return
	}
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO rumo.journey_preferences(organization_id,cycle_id,account_id,receive_updates)
            VALUES($1,$2,$3,$4) ON CONFLICT(cycle_id,account_id) DO UPDATE SET receive_updates=excluded.receive_updates`,
			ac.org, ac.cycle, ac.actor, *in.Receive)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) visitJourney(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Informe o identificador da visita.", 400)
		return
	}
	ctx := r.Context()
	var updates json.RawMessage
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var last pgtype.UUID
		var after int64
		err := tx.QueryRow(ctx, `SELECT last_visit_id,last_event_id,last_updates FROM rumo.journey_preferences WHERE cycle_id=$1 AND account_id=$2`,
			ac.cycle, ac.actor).Scan(&last, &after, &updates)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if last == in.ID {
			return nil
		}
		var latest int64
		err = tx.QueryRow(ctx, `WITH visible AS (
            SELECT e.id,e.occurred_at,e.event_type,p.name FROM rumo.cycle_events e LEFT JOIN rumo.accounts a ON a.id=e.actor_id LEFT JOIN rumo.people p ON p.id=a.person_id
            WHERE e.cycle_id=$1 AND e.id>$2 AND ($3 OR starts_with(e.event_type,'journey.')) ORDER BY e.id DESC LIMIT 3
        ) SELECT COALESCE(max(id),$2),COALESCE(jsonb_agg(jsonb_build_object('event',event_type,'at',occurred_at,'author',COALESCE(name,'Sistema')) ORDER BY id DESC),'[]') FROM visible`, ac.cycle, after, ac.client).Scan(&latest, &updates)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.journey_preferences(organization_id,cycle_id,account_id,last_visit_id,last_event_id,last_updates)
            VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(cycle_id,account_id) DO UPDATE SET last_visit_id=excluded.last_visit_id,last_event_id=excluded.last_event_id,last_updates=excluded.last_updates`,
			ac.org, ac.cycle, ac.actor, in.ID, latest, updates)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, updates, nil)
}
