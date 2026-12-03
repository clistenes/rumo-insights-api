//go:build rumo_demo

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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

func (api demoAPI) openJourney(w http.ResponseWriter, r *http.Request) {
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error { return startJourney(r.Context(), tx, ac) })
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

func (api demoAPI) updateJourney(w http.ResponseWriter, r *http.Request) {
	var in journeyChange
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	if !in.valid() {
		http.Error(w, "Revise a situação e as datas. A conclusão exige início e fim, e a inaplicabilidade exige justificativa.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, journeyWrite, in.Activity, func(tx pgx.Tx, ac assessmentAccess) error {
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
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) journey(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `WITH current_journey AS (
            SELECT COALESCE(j.custom_stages,j.stages,rumo.apply_journey_text($2,e.overrides)) AS stages,COALESCE(j.version,$3) AS version,j.started_at,p.name AS starter
            FROM rumo.cycles c JOIN rumo.journey_editions e ON e.revision=c.journey_edition LEFT JOIN rumo.journeys j ON j.cycle_id=c.id
            LEFT JOIN rumo.accounts a ON a.id=j.started_by LEFT JOIN rumo.people p ON p.id=a.person_id WHERE c.id=$1
        ), history AS (
            SELECT u.*,p.name AS author
            FROM rumo.journey_updates u JOIN rumo.accounts a ON a.id=u.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE u.cycle_id=$1
        ) SELECT jsonb_build_object('showFarol',rumo.show_farol((SELECT organization_id FROM rumo.cycles WHERE id=$1)),'version',version,'startedAt',started_at,'starter',starter,'stages',stages,
            'total',COALESCE(summary.total,(SELECT sum(jsonb_array_length(s->'activities')) FROM jsonb_array_elements(stages) s)),
            'done',COALESCE(summary.done,0),'next',CASE WHEN started_at IS NULL THEN stages->0->'activities'->0 ELSE summary.next END,
            'coordinator',COALESCE((SELECT coordinator FROM rumo.journeys WHERE cycle_id=$1),''),
            'structureRevision',COALESCE((SELECT structure_revision FROM rumo.journeys WHERE cycle_id=$1),0),
            'receiveUpdates',COALESCE((SELECT receive_updates FROM rumo.journey_preferences WHERE cycle_id=$1 AND account_id=$4),false),
            'coordinationRevision',COALESCE((SELECT coordination_revision FROM rumo.journeys WHERE cycle_id=$1),0),
            'editMode',COALESCE((SELECT edit_mode FROM rumo.journeys WHERE cycle_id=$1),'admin'),
            'accessRevision',COALESCE((SELECT access_revision FROM rumo.journeys WHERE cycle_id=$1),0),
            'assignedToMe',ARRAY(SELECT activity FROM rumo.journey_assignments WHERE cycle_id=$1 AND account_id=$4 ORDER BY activity),
            'assignments',COALESCE((SELECT jsonb_agg(jsonb_build_object('activity',d.activity,'account',d.account_id,'name',p.name) ORDER BY d.activity,p.name,d.account_id)
                FROM rumo.journey_assignments d JOIN rumo.accounts a ON a.id=d.account_id JOIN rumo.people p ON p.id=a.person_id WHERE d.cycle_id=$1),'[]'::jsonb),
             'edition',(SELECT journey_edition FROM rumo.cycles WHERE id=$1),'activeEdition',`+activeEdition+`,
            'updates',COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',e.revision,'kind',e.kind,'stage',e.stage,'reference',e.reference,'reason',e.reason,'effective',e.effective_on,
                'text',e.overrides->e.stage::text) ORDER BY e.revision) FROM rumo.journey_editions e JOIN rumo.cycles c ON c.id=$1 WHERE e.revision>c.journey_edition),'[]'),
            'history',COALESCE((SELECT jsonb_agg(jsonb_build_object('activity',activity,'revision',revision,'status',status,
                'responsible',responsible,'due',due_date,'started',started_on,'finished',finished_on,'note',note,'author',author,'at',saved_at)
                ORDER BY saved_at DESC,activity,revision DESC) FROM history),'[]'::jsonb)) FROM current_journey LEFT JOIN rumo.journey_summaries summary ON summary.cycle_id=$1`,
			ac.cycle, journeyCatalog, journeyVersion, ac.actor).Scan(&data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, data, nil)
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
