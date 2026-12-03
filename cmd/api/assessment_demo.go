//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Callers hold the cycle row lock. A close and all its derived records commit
// together. Previously closed demonstration cycles use the same path on first read.
func ensureAssessment(ctx context.Context, tx pgx.Tx, id pgtype.UUID) (assessment, error) {
	var result assessment
	err := tx.QueryRow(ctx, `SELECT result FROM rumo.cycle_assessments WHERE cycle_id=$1`, id).Scan(&result)
	if !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	result, err = calculateAssessment(ctx, tx, id)
	if err != nil {
		return result, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_assessments (organization_id,cycle_id,method_version,result)
        SELECT organization_id,id,$2,$3 FROM rumo.cycles WHERE id=$1`, id, assessmentMethod.Version, result)
	if err != nil {
		return result, err
	}
	for _, a := range result.Referrals {
		_, err = tx.Exec(ctx, `INSERT INTO rumo.report_actions (organization_id,cycle_id,report_type,sector_id,scope_name,due_at)
            SELECT organization_id,id,$2,NULLIF($3::text,'')::uuid,$4,closed_at+interval '30 days' FROM rumo.cycles WHERE id=$1`,
			id, a.Type, a.Sector, a.Scope)
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func calculateAssessment(ctx context.Context, tx pgx.Tx, id pgtype.UUID) (assessment, error) {
	var result assessment
	var snapshot frozenAssessment
	var org pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT organization_id,scope_snapshot FROM rumo.cycles WHERE id=$1 AND mode='official' AND status='closed'`, id).Scan(&org, &snapshot)
	if err != nil {
		return result, err
	}
	engine, err := newAssessmentEngine(snapshot)
	if err != nil {
		return result, err
	}
	rows, err := tx.Query(ctx, `SELECT COALESCE(sector_id::text,''),scoring_eligible,closed_answers,
        COALESCE(optional_answers->'origins','{}'::jsonb) FROM rumo_survey.submissions WHERE cycle_id=$1 AND organization_id=$2`, id, org)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var sector string
		var eligible bool
		var answers map[string]*int
		var origins map[string][]string
		if err = rows.Scan(&sector, &eligible, &answers, &origins); err != nil {
			return result, err
		}
		if err = engine.add(sector, eligible, answers, origins); err != nil {
			return result, err
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	return engine.finish(), nil
}

type assessmentAccess struct {
	cycle, org, actor           pgtype.UUID
	reviewer, client, planAdmin bool
	partnerRead, partnerEdit    bool
}

// Permissions are checked on the specific organization even for users who can
// view several portfolios. Read-only RH grants do not confer technical access.
func (api demoAPI) withAssessment(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx, assessmentAccess) error) error {
	return api.assessmentAccessFor(w, r, false, fn)
}

func (api demoAPI) assessmentAccessFor(w http.ResponseWriter, r *http.Request, partners bool, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	ac := assessmentAccess{cycle: id, org: org, actor: actorID(r)}
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, accessSQL+`, roles AS (
            SELECT g.role_code FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
            WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND g.role_code IN ('client_admin','cycle_reviewer')
        ) SELECT EXISTS(SELECT 1 FROM roles WHERE role_code='cycle_reviewer'),
                 EXISTS(SELECT 1 FROM roles WHERE role_code='client_admin'),
                 $4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')),
                 $4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode='edit')
            FROM rumo.cycles WHERE organization_id=$2 AND id=$3 AND mode='official' AND status='closed'
              AND scope_snapshot->>'method'='V8.1.12-demo' AND (EXISTS (SELECT 1 FROM roles) OR ($4 AND EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')))) FOR UPDATE`,
			ac.actor, org, id, partners).Scan(&ac.reviewer, &ac.client, &ac.partnerRead, &ac.partnerEdit)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}

var errRouteWritten = errors.New("invalid route already answered")

func assessmentFailure(w http.ResponseWriter, err error) {
	if !errors.Is(err, errRouteWritten) {
		cycleFailure(w, err)
	}
}

type actionView struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Scope       string         `json:"scope"`
	Sector      string         `json:"sector,omitempty"`
	Revision    int            `json:"revision"`
	Priority    int            `json:"priority"`
	Due         string         `json:"due"`
	Responsible string         `json:"responsible,omitempty"`
	Measure     string         `json:"measure,omitempty"`
	Evidence    string         `json:"evidence,omitempty"`
	Completed   bool           `json:"completed"`
	Origins     map[string]int `json:"origins,omitempty"`
	Protection  string         `json:"protection,omitempty"`
}

type participation struct {
	Completed int `json:"completed"`
	Valid     int `json:"valid"`
	Excluded  int `json:"excluded"`
	Eligible  int `json:"eligible"`
}

type assessmentView struct {
	SupportChannel *externalChannel `json:"supportChannel,omitempty"`
	MatrixLegend   [][]string       `json:"matrixLegend,omitempty"`
	PartnerEditor  bool             `json:"partnerEditor,omitempty"`
	Inventory      []inventoryEntry `json:"inventory,omitempty"`
	Participation  *participation   `json:"participation,omitempty"`
	Notice         string           `json:"notice,omitempty"`
	Version        string           `json:"version,omitempty"`
	Scopes         []scoredScope    `json:"scopes,omitempty"`
	Actions        []actionView     `json:"actions,omitempty"`
	Alternatives   []string         `json:"alternatives,omitempty"`
	Release        map[string]bool  `json:"release,omitempty"`
	Reviews        []riskReview     `json:"reviews,omitempty"`
}

func (api demoAPI) readAssessmentView(w http.ResponseWriter, r *http.Request, partners bool) (assessmentView, error) {
	var view assessmentView
	ctx := r.Context()
	err := api.assessmentAccessFor(w, r, partners, func(tx pgx.Tx, ac assessmentAccess) error {
		return loadAssessmentView(ctx, tx, ac, &view)
	})
	return view, err
}

func loadAssessmentView(ctx context.Context, tx pgx.Tx, ac assessmentAccess, view *assessmentView) error {
	calc, err := ensureAssessment(ctx, tx, ac.cycle)
	if err != nil {
		return err
	}
	view.PartnerEditor = ac.partnerEdit
	view.Notice = calc.Notice
	if len(calc.Scopes) == 0 {
		return nil
	}
	view.Version = assessmentMethod.Version
	view.Release = map[string]bool{"survey_results": false, "risk_matrix": false}
	rows, err := tx.Query(ctx, `SELECT kind FROM rumo.cycle_releases WHERE cycle_id=$1 AND revoked_at IS NULL`, ac.cycle)
	if err != nil {
		return err
	}
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, kind := range kinds {
		view.Release[kind] = true
	}
	results, matrix := ac.reviewer || view.Release["survey_results"], ac.reviewer || ac.partnerEdit || view.Release["risk_matrix"]
	if results || matrix {
		var p participation
		err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM rumo_survey.submissions WHERE cycle_id=$1 AND organization_id=$2),
                    COALESCE((scope_snapshot->>'eligible')::int,eligible_count,0)
                    FROM rumo.cycles WHERE id=$1`, ac.cycle, ac.org).Scan(&p.Completed, &p.Eligible)
		if err != nil {
			return err
		}
		p.Valid = calc.Scopes[0].Base
		p.Excluded = p.Completed - p.Valid
		view.Participation = &p
		for _, scope := range calc.Scopes {
			if !results {
				scope.Indicators = nil
				scope.Reports = nil
			}
			if !matrix {
				scope.Risks = nil
			}
			view.Scopes = append(view.Scopes, scope)
		}
	}
	if matrix {
		var size int
		if err = tx.QueryRow(ctx, `SELECT matrix_size FROM rumo.cycles WHERE id=$1`, ac.cycle).Scan(&size); err != nil {
			return err
		}
		for prob := 1; prob <= size; prob++ {
			row := make([]string, size)
			for sev := 1; sev <= size; sev++ {
				row[sev-1] = matrixLevel(size, prob, sev)
			}
			view.MatrixLegend = append(view.MatrixLegend, row)
		}
		view.Reviews, err = loadReviews(ctx, tx, ac.cycle, ac.reviewer)
		if err != nil {
			return err
		}
		view.Inventory, err = loadInventory(ctx, tx, ac.cycle, ac.reviewer)
		if err != nil {
			return err
		}
	}
	if len(view.Reviews) > 0 {
		names := map[string]string{}
		for _, scope := range view.Scopes {
			names[scope.ID] = scope.Name
		}
		for i := range view.Reviews {
			view.Reviews[i].ScopeName = names[view.Reviews[i].Sector]
		}
	}
	var actions json.RawMessage
	err = tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
            'id',id,'type',report_type,'scope',scope_name,'sector',sector_id,'revision',revision,'priority',1,'due',due_at,
            'responsible',responsible,'measure',measure,'evidence',evidence_name,'completed',completed_at IS NOT NULL
        )) ORDER BY report_type,scope_name,id),'[]'::jsonb) FROM rumo.report_actions WHERE cycle_id=$1`, ac.cycle).Scan(&actions)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(actions, &view.Actions); err != nil {
		return err
	}
	if len(view.Actions) > 0 {
		view.Alternatives = assessmentMethod.Alternatives
		if err = tx.QueryRow(ctx, `SELECT rumo.external_channel($1)`, ac.org).Scan(&view.SupportChannel); err != nil {
			return err
		}
	}
	if results {
		for i, a := range view.Actions {
			for _, ref := range calc.Referrals {
				if a.Type == ref.Type && a.Sector == ref.Sector {
					view.Actions[i].Origins, view.Actions[i].Protection = ref.Origins, ref.Protection
					break
				}
			}
		}
	}
	return nil
}

func (api demoAPI) assessmentView(w http.ResponseWriter, r *http.Request) {
	view, err := api.readAssessmentView(w, r, true)
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, view, nil)
}

func (api demoAPI) releaseAssessment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string
		Release *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if (in.Kind != "survey_results" && in.Kind != "risk_matrix") || in.Release == nil {
		http.Error(w, "Informe o produto e a liberação desejada.", 400)
		return
	}
	ctx := r.Context()
	err := api.withAssessment(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		calc, err := ensureAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if len(calc.Scopes) == 0 {
			return cycleError("Base protegida por confidencialidade.")
		}
		event := "assessment.released"
		var count int64
		if *in.Release {
			tag, err := tx.Exec(ctx, `INSERT INTO rumo.cycle_releases(organization_id,cycle_id,kind,released_by)
                VALUES($1,$2,$3,$4) ON CONFLICT (organization_id,cycle_id,kind) WHERE revoked_at IS NULL DO NOTHING`,
				ac.org, ac.cycle, in.Kind, ac.actor)
			if err != nil {
				return err
			}
			count = tag.RowsAffected()
		} else {
			event = "assessment.withheld"
			tag, err := tx.Exec(ctx, `UPDATE rumo.cycle_releases SET revoked_at=clock_timestamp()
                WHERE cycle_id=$1 AND kind=$2 AND revoked_at IS NULL`, ac.cycle, in.Kind)
			if err != nil {
				return err
			}
			count = tag.RowsAffected()
		}
		if count == 0 {
			return nil
		}
		if *in.Release && in.Kind == "risk_matrix" {
		prioritySearch:
			for _, s := range calc.Scopes {
				for _, risk := range s.Risks {
					if risk.Level == "Crítico" {
						if err = enqueueNotice(ctx, tx, ac.org, "critico", ac.cycle.String(), "Há uma prioridade técnica para acompanhamento pelos perfis autorizados.", nil); err != nil {
							return err
						}
						break prioritySearch
					}
				}
			}
		}
		return recordAssessmentEvent(ctx, tx, ac, event, map[string]string{"product": in.Kind})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func recordAssessmentEvent(ctx context.Context, tx pgx.Tx, ac assessmentAccess, event string, details any) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.cycle_events(organization_id,cycle_id,actor_id,event_type,details)
        VALUES($1,$2,$3,$4,$5)`, ac.org, ac.cycle, ac.actor, event, details)
	return err
}

func (api demoAPI) reprocessAssessment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := api.withAssessment(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		if _, err := ensureAssessment(ctx, tx, ac.cycle); err != nil {
			return err
		}
		fresh, err := calculateAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT result=$2::jsonb FROM rumo.cycle_assessments WHERE cycle_id=$1`, ac.cycle, fresh).Scan(&same)
		if err != nil {
			return err
		}
		if !same {
			return cycleError("A conferência divergiu da versão gravada. O ciclo exige revisão técnica.")
		}
		return nil
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
