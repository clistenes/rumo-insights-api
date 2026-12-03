//go:build rumo_demo

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type adaptiveTask struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Guide         string `json:"guide"`
	Area          string `json:"area"`
	Evidence      string `json:"evidence"`
	Complementary bool   `json:"complementary,omitempty"`
}
type adaptiveStage struct {
	Name       string         `json:"name"`
	Purpose    string         `json:"purpose"`
	Basis      string         `json:"basis"`
	Example    string         `json:"example"`
	Mistake    string         `json:"mistake"`
	Outcome    string         `json:"outcome"`
	Activities []adaptiveTask `json:"activities"`
}

func (api demoAPI) adaptJourney(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stage, Action, Activity, Name, Guide, Evidence string
		Revision                                       int
	}
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	if !slices.Contains([]string{"save", "up", "down"}, in.Action) {
		http.Error(w, "Operação desconhecida.", 400)
		return
	}
	if in.Action == "save" {
		var id pgtype.UUID
		if id.Scan(in.Activity) != nil || !id.Valid || !validReviewText(in.Name, 200) || !validReviewText(in.Guide, 2000) || !validReviewText(in.Evidence, 1000) {
			http.Error(w, "Confira o título, orientação e referência da atividade complementar.", 400)
			return
		}
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		if err := startJourney(ctx, tx, ac); err != nil {
			return err
		}
		var stages []adaptiveStage
		var current int
		err := tx.QueryRow(ctx, `SELECT COALESCE(custom_stages,stages),structure_revision FROM rumo.journeys WHERE cycle_id=$1`, ac.cycle).Scan(&stages, &current)
		if err != nil {
			return err
		}
		if current != in.Revision {
			return cycleError("O roteiro mudou. Confira a sequência antes de salvar.")
		}
		pos := slices.IndexFunc(stages, func(s adaptiveStage) bool { return s.Name == in.Stage })
		if pos < 0 {
			return pgx.ErrNoRows
		}
		s := &stages[pos]
		var before any
		i := slices.IndexFunc(s.Activities, func(t adaptiveTask) bool { return t.ID == in.Activity })
		if in.Action == "save" {
			task := adaptiveTask{ID: in.Activity, Name: strings.TrimSpace(in.Name), Guide: strings.TrimSpace(in.Guide), Evidence: strings.TrimSpace(in.Evidence), Complementary: true}
			if i >= 0 {
				if !s.Activities[i].Complementary {
					return cycleError("O conteúdo técnico pertence ao roteiro versionado da Rumo.")
				}
				before = s.Activities[i]
				s.Activities[i] = task
			} else {
				for _, other := range stages {
					if slices.ContainsFunc(other.Activities, func(t adaptiveTask) bool { return t.ID == task.ID }) {
						return cycleError("O identificador já existe em outra etapa.")
					}
				}
				s.Activities = append(s.Activities, task)
			}
		} else {
			if i < 0 {
				return pgx.ErrNoRows
			}
			to := i - 1
			if in.Action == "down" {
				to = i + 1
			}
			if to < 0 || to >= len(s.Activities) {
				return cycleError("A atividade já está no limite desta etapa.")
			}
			before = i
			s.Activities[i], s.Activities[to] = s.Activities[to], s.Activities[i]
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.journeys SET custom_stages=$2,structure_revision=structure_revision+1 WHERE cycle_id=$1`, ac.cycle, stages)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.structure_updated", map[string]any{"stage": in.Stage, "activity": in.Activity, "action": in.Action, "before": before, "after": s.Activities, "revision": current + 1})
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
