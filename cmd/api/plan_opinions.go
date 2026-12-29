package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// A pending recommendation has no row in prevention_measures. Serialize both
// entry points even before the ID exists and when a measure is shared by cycles.
func lockPlanMeasure(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::uuid::text || $2::uuid::text,0))`, ac.org, id)
	return err
}

func validatePlanHazards(ctx context.Context, tx pgx.Tx, ac assessmentAccess, ids []pgtype.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM rumo.preliminary_hazards WHERE organization_id=$1 AND cycle_id=$2 AND id=ANY($3::uuid[])`,
		ac.org, ac.cycle, ids).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return pgx.ErrNoRows
	}
	return nil
}

type planOpinionInput struct {
	ID                      pgtype.UUID
	Revision                int
	Stage, Title, Rationale string
	Hazards                 []pgtype.UUID
}

func readPlanOpinion(w http.ResponseWriter, r *http.Request) (planOpinionInput, bool) {
	var in planOpinionInput
	if !readLimitedJSON(w, r, &in, 32768) {
		return in, false
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Rationale = strings.TrimSpace(in.Rationale)
	setsTitle := in.Stage == "recommend" || in.Stage == "submit"
	if !in.ID.Valid || in.Revision < 0 || len(in.Hazards) > 100 || !validReviewText(in.Rationale, 2000) ||
		!slices.Contains([]string{"recommend", "submit", "support", "oppose", "approve", "reject"}, in.Stage) ||
		setsTitle && !validReviewText(in.Title, 1000) || !setsTitle && (in.Title != "" || len(in.Hazards) > 0) {
		http.Error(w, "Confira a proposta, a etapa e a justificativa.", 400)
		return in, false
	}
	return in, true
}

func registerPlanReviewRoutes(r chi.Router, login individualLogin) {
	const company = "/organizations/{id}/plans/{cycleID}/opinions"
	const technical = "/organizations/{id}/cycles/{cycleID}/plan-opinions"
	r.Get(company, login.plan("opinions"))
	r.Post(company, login.plan("opinions"))
	api := login.assessmentModule("plano")
	r.Get(technical, api.technicalPlanOpinion)
	r.Post(technical, api.technicalPlanOpinion)
}

// The technical route checks the current assignment, the assessment and plan
// modules, the active contract and the closed official cycle on every request.
func (api assessmentHTTP) technicalPlanOpinion(w http.ResponseWriter, r *http.Request) {
	var input planOpinionInput
	writing := r.Method == http.MethodPost
	if writing {
		var ok bool
		input, ok = readPlanOpinion(w, r)
		if !ok {
			return
		}
	}
	var view json.RawMessage
	err := api.authorize(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer && !ac.partnerEdit {
			return pgx.ErrNoRows
		}
		if writing {
			return savePlanOpinion(r.Context(), tx, ac, input, true)
		}
		return readPlanOpinions(r.Context(), tx, ac, &view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if writing {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeOne(w, 200, view, nil)
}

func readPlanOpinions(ctx context.Context, tx pgx.Tx, ac assessmentAccess, view *json.RawMessage) error {
	return tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(q) ORDER BY q.updated DESC,q.id),'[]')
        FROM (SELECT s.measure_id AS id,s.reviewer_kind AS kind,max(s.recorded_at) AS updated,
              jsonb_agg(jsonb_build_object('revision',s.revision,'stage',s.stage,'title',s.title,'rationale',s.rationale,
                'author',p.name,'at',s.recorded_at,'decisionRevision',s.decision_revision,
                'hazards',ARRAY(SELECT jsonb_build_object('id',h.id,'location',h.location_activity,'observation',h.observation)
                    FROM rumo.preliminary_hazards h WHERE h.organization_id=s.organization_id AND h.cycle_id=s.cycle_id
                      AND h.id=ANY(s.hazards) ORDER BY h.location_activity,h.id)) ORDER BY s.revision DESC) AS history
            FROM rumo.plan_opinions s JOIN rumo.accounts a ON a.id=s.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE s.organization_id=$1 AND s.cycle_id=$2 AND ($3 OR ($4 AND s.reviewer_kind='technical') OR ($5 AND s.reviewer_kind='partner'))
            GROUP BY s.measure_id,s.reviewer_kind) q`, ac.org, ac.cycle, ac.planAdmin, ac.reviewer, ac.partnerEdit).Scan(view)
}

func savePlanOpinion(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in planOpinionInput, technical bool) error {
	if technical != slices.Contains([]string{"recommend", "support", "oppose"}, in.Stage) ||
		(!technical && !ac.planAdmin) || (technical && !ac.reviewer && !ac.partnerEdit) {
		return pgx.ErrNoRows
	}
	if err := lockPlanMeasure(ctx, tx, ac, in.ID); err != nil {
		return err
	}
	var revision, approved int
	var prior, title, kind string
	var author pgtype.UUID
	var hazards []pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT stage,revision,title,reviewer_kind,author_id,hazards,
        COALESCE(max(decision_revision) OVER (),0) FROM rumo.plan_opinions
        WHERE organization_id=$1 AND cycle_id=$2 AND measure_id=$3 ORDER BY revision DESC LIMIT 1`,
		ac.org, ac.cycle, in.ID).Scan(&prior, &revision, &title, &kind, &author, &hazards, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		if in.Stage != "recommend" {
			return pgx.ErrNoRows
		}
		var taken bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.prevention_measures WHERE organization_id=$1 AND id=$2)
            OR EXISTS(SELECT FROM rumo.plan_opinions WHERE organization_id=$1 AND measure_id=$2)`, ac.org, in.ID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return cycleError("Identificador já utilizado. Atualize a lista de propostas.")
		}
		kind = "technical"
		if ac.partnerEdit && !ac.reviewer {
			kind = "partner"
		}
	} else if err != nil {
		return err
	}
	if technical && ((kind == "partner" && !ac.partnerEdit) || (kind == "technical" && !ac.reviewer)) {
		return pgx.ErrNoRows
	}
	if in.Revision != revision {
		return cycleError("A proposta mudou. Confira o histórico antes de continuar.")
	}
	// A person may have several roles. The company cannot review its own submission,
	// and the technical reviewer cannot perform the final acceptance.
	var samePerson bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.plan_opinions s JOIN rumo.accounts a ON a.id=s.author_id
        JOIN rumo.accounts actor ON actor.id=$4 AND a.person_id=actor.person_id
        WHERE s.organization_id=$1 AND s.cycle_id=$2 AND s.measure_id=$3 AND (s.stage IN ('recommend','support','oppose'))<>$5)`,
		ac.org, ac.cycle, in.ID, ac.actor, technical).Scan(&samePerson)
	if err != nil {
		return err
	}
	if samePerson {
		return cycleError("A revisão técnica e a decisão da empresa exigem pessoas distintas.")
	}
	var decisionRevision *int
	switch {
	case in.Stage == "recommend" && prior == "":
		title, hazards = in.Title, in.Hazards
	case in.Stage == "submit" && (prior == "recommend" || prior == "support" || prior == "oppose" || prior == "approve" || prior == "reject" && approved > 0):
		title, hazards = in.Title, in.Hazards
	case (in.Stage == "support" || in.Stage == "oppose") && prior == "submit":
		// The opinion always refers to the exact title and links submitted by the company.
	case in.Stage == "approve" && (prior == "support" || prior == "oppose"):
		decision := measureDecision{ID: in.ID, Revision: approved, Decision: "create", Title: title, Justification: in.Rationale, Hazards: hazards}
		if err = recordMeasureDecision(ctx, tx, ac, decision, nil); err != nil {
			return err
		}
		n := approved + 1
		decisionRevision = &n
	case in.Stage == "reject" && (prior == "recommend" || prior == "submit" || prior == "support" || prior == "oppose"):
		// Closing a proposal leaves earlier approved versions effective.
	default:
		return cycleError("A etapa não permite essa ação. Alterações exigem novo parecer antes da aprovação.")
	}
	if err = validatePlanHazards(ctx, tx, ac, hazards); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.plan_opinions(organization_id,cycle_id,measure_id,revision,reviewer_kind,stage,title,rationale,hazards,decision_revision,author_id)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,COALESCE($9::uuid[],'{}'),$10,$11)`,
		ac.org, ac.cycle, in.ID, revision+1, kind, in.Stage, title, in.Rationale, hazards, decisionRevision, ac.actor)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "plan.opinion_"+in.Stage, map[string]any{"measure": in.ID, "revision": revision + 1, "stage": in.Stage, "previousStage": prior, "decisionRevision": decisionRevision})
}
