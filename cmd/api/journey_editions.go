package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const activeEdition = `(SELECT revision FROM rumo.active_journey_editions WHERE effective_on <= ` + commercialDay + ` ORDER BY revision DESC LIMIT 1)`

const activeEditionID = `(SELECT edition_id FROM rumo.active_journey_editions WHERE effective_on <= ` + commercialDay + ` ORDER BY revision DESC LIMIT 1)`

const journeyEditionUpdates = `COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'stage',h.stage,'kind',h.kind,'reference',h.reference,'reason',h.reason,
    'text',h.overrides->h.stage::text,'effective',h.effective_on) ORDER BY h.revision)
    FROM rumo.active_journey_editions h WHERE h.revision>frozen.revision),'[]')`

type stageText struct {
	Purpose string `json:"purpose"`
	Basis   string `json:"basis"`
	Example string `json:"example"`
	Mistake string `json:"mistake"`
}

func (api accountDesk) editionDesk(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT jsonb_build_object('latest',e.revision,'active',`+activeEdition+`,
        'stages',rumo.apply_journey_text($2,e.overrides),'history',(SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'kind',h.kind,
        'stage',h.stage,'effective',h.effective_on::text,'reference',h.reference,'reason',h.reason,'author',p.name)
        ORDER BY h.revision DESC) FROM rumo.active_journey_editions h LEFT JOIN rumo.accounts a ON a.id=h.author_id LEFT JOIN rumo.people p ON p.id=a.person_id))
        FROM rumo.active_journey_editions e WHERE EXISTS(SELECT FROM administrator) ORDER BY revision DESC LIMIT 1`, actor, journeyCatalog).Scan(&view)
	})
	writeOne(w, 200, view, err)
}

func (api accountDesk) publishEdition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision, Stage                    int
		Kind, Effective, Reference, Reason string
		Text                               stageText
	}
	if !readLimitedJSON(w, r, &in, 64<<10) {
		return
	}
	effective, dateErr := time.Parse(time.DateOnly, in.Effective)
	if dateErr != nil || in.Stage < 1 || in.Stage > 8 || (in.Kind != "educational" && in.Kind != "normative") ||
		!validReviewText(in.Reference, 1000) || !validReviewText(in.Reason, 2000) || !validReviewText(in.Text.Purpose, 4000) ||
		!validReviewText(in.Text.Basis, 4000) || !validReviewText(in.Text.Example, 4000) || !validReviewText(in.Text.Mistake, 4000) {
		http.Error(w, "Confira a etapa, as orientações, a referência e a vigência.", 400)
		return
	}
	ctx := r.Context()
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var allowed bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM administrator)`, actor).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		if _, err := tx.Exec(ctx, `LOCK TABLE rumo.journey_editions IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `WITH publication AS (INSERT INTO rumo.journey_editions(revision,stage,kind,effective_on,reference,reason,overrides,author_id)
            SELECT (SELECT max(revision)+1 FROM rumo.journey_editions),$2,$3,$4,$5,$6,e.overrides||jsonb_build_object($2::smallint::text,$7::jsonb),$8
            FROM rumo.active_journey_editions e WHERE e.revision=$1 AND e.revision=(SELECT max(revision) FROM rumo.active_journey_editions)
            AND $4::date>=e.effective_on AND $4::date>=`+commercialDay+` RETURNING revision)
            INSERT INTO rumo.journey_edition_channels(issuer,revision,edition_id) SELECT $9,$1+1,revision FROM publication`, in.Revision, in.Stage, in.Kind, effective, in.Reference, in.Reason, in.Text, actor, api.issuer)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return cycleError("Confira a edição mais recente e a vigência de hoje em diante, em sequência de publicação.")
		}
		return nil
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

const canReviewEdition = `EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
    WHERE o.kind='client' AND o.archived_at IS NULL AND o.id=$2 AND g.role_code='cycle_reviewer')
    AND EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id WHERE o.kind='rumo' AND g.role_code='method_reviewer')`

func (api accountDesk) editionQueue(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	cycle, index, ok := cycleListQuery(w, r)
	if !ok {
		return
	}
	var list json.RawMessage
	err := api.clientModule(r, org, "v7journey", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,'from',frozen.revision,
        'to',e.revision,'changes',CASE WHEN NOT $4 THEN (SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'stage',h.stage,'kind',h.kind,'reference',h.reference,'reason',h.reason,
            'text',h.overrides->h.stage::text,'effective',h.effective_on) ORDER BY h.revision) FROM rumo.active_journey_editions h WHERE h.revision>frozen.revision AND h.revision<=e.revision) END,
        'review',(SELECT decision FROM rumo.journey_edition_reviews WHERE cycle_id=c.id AND from_revision=c.journey_edition AND to_revision=e.edition_id))
        ORDER BY c.created_at DESC,c.id),'[]') FROM rumo.cycles c JOIN rumo.active_journey_editions frozen ON frozen.edition_id=c.journey_edition JOIN rumo.active_journey_editions e ON e.revision=`+activeEdition+`
        WHERE c.organization_id=$2 AND ($3::uuid IS NULL OR c.id=$3) AND c.mode='official' AND c.status<>'closed' AND frozen.revision<e.revision HAVING `+canReviewEdition, actor, org, cycle, index).Scan(&list)
	})
	writeOne(w, 200, list, err)
}

func (api accountDesk) adoptEdition(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var in struct {
		From, To                       int
		Operation, Decision, Rationale string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.From < 1 || in.To <= in.From || !validReviewText(in.Rationale, 2000) ||
		(in.Operation != "adopt" && in.Operation != "review") || (in.Operation == "review" && in.Decision != "retain" && in.Decision != "apply") {
		http.Error(w, "Confira as edições e registre a fundamentação.", 400)
		return
	}
	ctx := r.Context()
	err := api.clientModule(r, org, "v7journey", func(tx pgx.Tx, actor pgtype.UUID) error {
		var allowed bool
		role := canReviewEdition
		if in.Operation == "adopt" {
			role = `EXISTS(` + clientScope + `)`
		}
		if err := tx.QueryRow(ctx, accessSQL+` SELECT `+role, actor, org).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		var current, latest, fromID, toID int
		var status string
		if err := tx.QueryRow(ctx, `SELECT frozen.revision,active.revision,frozen.edition_id,active.edition_id,c.status FROM rumo.cycles c
            JOIN rumo.active_journey_editions frozen ON frozen.edition_id=c.journey_edition JOIN rumo.active_journey_editions active ON active.edition_id=`+activeEditionID+`
            WHERE c.id=$1 AND c.organization_id=$2 AND c.mode='official' FOR UPDATE OF c`,
			cycle, org).Scan(&current, &latest, &fromID, &toID, &status); err != nil {
			return err
		}
		if current != in.From || latest != in.To || status == "closed" {
			return cycleError("Confira a edição atual e o estado deste ciclo.")
		}
		ac := assessmentAccess{org: org, cycle: cycle, actor: actor}
		if in.Operation == "review" {
			_, err := tx.Exec(ctx, `INSERT INTO rumo.journey_edition_reviews(cycle_id,from_revision,to_revision,decision,rationale,reviewer_id) VALUES($1,$2,$3,$4,$5,$6)`,
				cycle, fromID, toID, in.Decision, in.Rationale, ac.actor)
			if err != nil {
				return err
			}
			return recordAssessmentEvent(ctx, tx, ac, "journey.edition_reviewed", map[string]any{"from": current, "to": latest, "decision": in.Decision, "reason": in.Rationale})
		}
		var needsReview bool
		var decision string
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.active_journey_editions WHERE revision>$2 AND revision<=$3 AND kind='normative'),
            COALESCE((SELECT decision FROM rumo.journey_edition_reviews WHERE cycle_id=$1 AND from_revision=$4 AND to_revision=$5),'')`,
			cycle, current, latest, fromID, toID).Scan(&needsReview, &decision)
		if err != nil {
			return err
		}
		if decision == "retain" || needsReview && decision != "apply" {
			return cycleError("A migração requer parecer técnico favorável para este ciclo.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET journey_edition=$2 WHERE id=$1`, cycle, toID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.journeys j SET stages=rumo.apply_journey_text(j.stages,e.overrides),
            custom_stages=rumo.apply_journey_text(j.custom_stages,e.overrides) FROM rumo.active_journey_editions e WHERE j.cycle_id=$1 AND e.edition_id=$2`, cycle, toID)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.edition_adopted", map[string]any{"from": current, "to": latest, "reason": in.Rationale})
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) editionRoutes(r chi.Router) {
	r.Get("/commercial/journey-editions", api.editionDesk)
	r.Post("/commercial/journey-editions", api.publishEdition)
	r.Get("/organizations/{id}/edition-reviews", api.editionQueue)
	r.Post("/organizations/{id}/cycles/{cycleID}/journey/edition", api.adoptEdition)
}
