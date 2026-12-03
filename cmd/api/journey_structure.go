package main

import (
	"context"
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

type journeyStructureChange struct {
	Stage, Action, Activity, Name, Guide, Evidence string
	Revision                                       int
}

func readJourneyStructure(w http.ResponseWriter, r *http.Request) (journeyStructureChange, bool) {
	var in journeyStructureChange
	if !readLimitedJSON(w, r, &in, 32768) {
		return in, false
	}
	if !slices.Contains([]string{"save", "up", "down"}, in.Action) {
		http.Error(w, "Operação desconhecida.", 400)
		return in, false
	}
	if in.Action == "save" {
		var id pgtype.UUID
		if id.Scan(in.Activity) != nil || !id.Valid || !validReviewText(in.Name, 200) || !validReviewText(in.Guide, 2000) || !validReviewText(in.Evidence, 1000) {
			http.Error(w, "Confira o título, orientação e referência da atividade complementar.", 400)
			return in, false
		}
	}
	return in, true
}
func saveJourneyStructure(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in journeyStructureChange) error {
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
}
