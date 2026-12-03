package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"slices"
	"strings"
	"time"
)

//go:embed journey_v8112.json
var journeyCatalog json.RawMessage

const journeyVersion = "V8.1.12-demo"

func startJourney(ctx context.Context, tx pgx.Tx, ac assessmentAccess) error {
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.journeys(cycle_id,organization_id,version,stages,started_by)
        SELECT c.id,$2,$3,rumo.apply_journey_text($4,e.overrides),$5 FROM rumo.cycles c JOIN rumo.journey_editions e ON e.revision=c.journey_edition WHERE c.id=$1 ON CONFLICT(cycle_id) DO NOTHING`, ac.cycle, ac.org, journeyVersion, journeyCatalog, ac.actor)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "journey.started", map[string]string{"version": journeyVersion})
}

type journeyChange struct {
	Activity    string `json:"activity"`
	Revision    int    `json:"revision"`
	Status      string `json:"status"`
	Responsible string `json:"responsible"`
	Due         string `json:"due"`
	Started     string `json:"started"`
	Finished    string `json:"finished"`
	Note        string `json:"note"`
}

func (in journeyChange) valid() bool {
	if !slices.Contains([]string{"pending", "underway", "completed", "inapplicable"}, in.Status) || in.Revision < 0 {
		return false
	}
	for _, d := range []string{in.Due, in.Started, in.Finished} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return false
			}
		}
	}
	return (in.Status == "completed") == (in.Finished != "") && (in.Finished == "" || (in.Started != "" && in.Started <= in.Finished)) &&
		(in.Status != "inapplicable" || strings.TrimSpace(in.Note) != "") &&
		(in.Note == "" || validReviewText(in.Note, 2000)) && (in.Responsible == "" || validReviewText(in.Responsible, 200))
}

const journeyColumns = `activity,revision,status,responsible,COALESCE(due_date::text,''),COALESCE(started_on::text,''),COALESCE(finished_on::text,''),note`

func readJourneyChange(w http.ResponseWriter, r *http.Request) (journeyChange, bool) {
	var in journeyChange
	if !readLimitedJSON(w, r, &in, 32768) {
		return in, false
	}
	if !in.valid() {
		http.Error(w, "Revise a situação e as datas. A conclusão exige início e fim, e a inaplicabilidade exige justificativa.", 400)
		return in, false
	}
	return in, true
}

func saveJourneyChange(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in journeyChange) error {
	if err := startJourney(ctx, tx, ac); err != nil {
		return err
	}
	if err := checkJourneyActivity(ctx, tx, ac.cycle, in.Activity); err != nil {
		return err
	}
	var old journeyChange
	var author pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT `+journeyColumns+`,author_id FROM rumo.journey_updates WHERE cycle_id=$1 AND activity=$2 ORDER BY revision DESC LIMIT 1`,
		ac.cycle, in.Activity).Scan(&old.Activity, &old.Revision, &old.Status, &old.Responsible, &old.Due, &old.Started, &old.Finished, &old.Note, &author)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	previous := old.Revision
	if previous != in.Revision {
		old.Revision--
		if author == ac.actor && old == in {
			return nil
		}
		return cycleError("A atividade mudou. Consulte o histórico antes de salvar.")
	}
	if old.Status == "completed" && in.Status != "completed" && strings.TrimSpace(in.Note) == "" {
		return cycleError("Registre o motivo da reabertura.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.journey_updates (cycle_id,activity,revision,status,responsible,due_date,started_on,finished_on,note,author_id)
            VALUES ($1,$2,$3,$4,$5,NULLIF($6::text,'')::date,NULLIF($7::text,'')::date,NULLIF($8::text,'')::date,$9,$10)`,
		ac.cycle, in.Activity, previous+1, in.Status, in.Responsible, in.Due, in.Started, in.Finished, in.Note, ac.actor)
	if err != nil {
		return err
	}
	event := "journey.activity_updated"
	if old.Status == "completed" && in.Status != "completed" {
		event = "journey.reopened"
	}
	return recordAssessmentEvent(ctx, tx, ac, event, map[string]any{"activity": in.Activity, "revision": previous + 1, "status": in.Status})
}

func checkJourneyActivity(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, activity string) error {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.journeys j,jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) s,
                jsonb_array_elements(s->'activities') a WHERE j.cycle_id=$1 AND a->>'id'=$2)`, cycle, activity).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return pgx.ErrNoRows
	}
	return nil
}
