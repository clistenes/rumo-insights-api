//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (api demoAPI) openJourney(w http.ResponseWriter, r *http.Request) {
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error { return startJourney(r.Context(), tx, ac) })
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) updateJourney(w http.ResponseWriter, r *http.Request) {
	in, ok := readJourneyChange(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, journeyWrite, in.Activity, func(tx pgx.Tx, ac assessmentAccess) error {
		return saveJourneyChange(ctx, tx, ac, in)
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
             'edition',(SELECT e.revision FROM rumo.cycles c JOIN rumo.active_journey_editions e ON e.edition_id=c.journey_edition WHERE c.id=$1),'activeEdition',`+activeEdition+`,
            'updates',COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',e.revision,'kind',e.kind,'stage',e.stage,'reference',e.reference,'reason',e.reason,'effective',e.effective_on,
                'text',e.overrides->e.stage::text) ORDER BY e.revision) FROM rumo.active_journey_editions e JOIN rumo.cycles c ON c.id=$1 JOIN rumo.active_journey_editions frozen ON frozen.edition_id=c.journey_edition WHERE e.revision>frozen.revision),'[]'),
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
