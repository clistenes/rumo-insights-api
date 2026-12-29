package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type pairCycle struct {
	ID                                                       pgtype.UUID
	Name, Method, Instrument, Structure, Population, Purpose string
	Eligible, Matrix                                         int
	Results, Risks                                           bool
	ReleasedIDs, Collection                                  string
	Assessment                                               assessment
}
type comparisonReview struct {
	Revision   int    `json:"revision"`
	Comparable bool   `json:"compatible"`
	Rationale  string `json:"rationale"`
	Author     string `json:"author"`
}
type comparisonMetric struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Group     string  `json:"group"`
	Scope     string  `json:"scope"`
	ScopeName string  `json:"scopeName"`
	From      float64 `json:"from"`
	To        float64 `json:"to"`
	Change    float64 `json:"change"`
}
type pairedComparison struct {
	Baseline   string             `json:"baseline"`
	Followup   string             `json:"followup"`
	Reasons    []string           `json:"reasons"`
	Changes    []string           `json:"changes"`
	History    []comparisonReview `json:"history"`
	Metrics    []comparisonMetric `json:"metrics"`
	CanReview  bool               `json:"canReview"`
	CanPublish bool               `json:"canPublish"`
	Basis      string             `json:"basis,omitempty"`
}

func (api accountDesk) comparisonCycles(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withMonitoring(w, r, "v8comparar", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'name',name,'closed',closed_at)
            ORDER BY opened_at,id),'[]') FROM rumo.cycles c WHERE organization_id=$1 AND mode='official' AND status='closed' AND ($3 OR `+nativeCycleInIssuer("$2")+`)`, ac.org, api.issuer, api.demo).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func (api accountDesk) comparisonPair(ctx context.Context, tx pgx.Tx, org, left, right pgtype.UUID) ([]pairCycle, error) {
	// Lock in chronological order for both release changes and concurrent context reviews.
	rows, err := tx.Query(ctx, `SELECT id FROM rumo.cycles c WHERE organization_id=$1 AND mode='official' AND status='closed' AND ($4 OR `+nativeCycleInIssuer("$3")+`)
        AND id=ANY($2::uuid[]) ORDER BY opened_at,id FOR UPDATE`, org, []pgtype.UUID{left, right}, api.issuer, api.demo)
	if err != nil {
		return nil, err
	}
	var ids []pgtype.UUID
	for rows.Next() {
		var id pgtype.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) != 2 {
		return nil, pgx.ErrNoRows
	}
	if ids[0] != left {
		return nil, cycleError("Escolha como referência o ciclo que abriu primeiro.")
	}
	rows, err = tx.Query(ctx, `SELECT c.id,c.name,c.scope_snapshot->>'method',
        c.instrument_version_id::text||encode(sha256(convert_to(((c.scope_snapshot->'instrument')-'adicionais'-'abertas')::text,'UTF8')),'hex'),
        (SELECT COALESCE(jsonb_agg(s-'eligible' ORDER BY s->>'id'),'[]')::text FROM jsonb_array_elements(c.scope_snapshot->'sectors') s),
        (SELECT COALESCE(jsonb_agg(s->'eligible' ORDER BY s->>'id'),'[]')::text FROM jsonb_array_elements(c.scope_snapshot->'sectors') s),
        c.purpose,(c.scope_snapshot->>'eligible')::int,(c.scope_snapshot->>'matrixSize')::int,
        EXISTS(SELECT FROM rumo.cycle_releases WHERE cycle_id=c.id AND kind='survey_results' AND revoked_at IS NULL) AND ($3 OR EXISTS(SELECT FROM rumo.company_menu(c.organization_id,`+publishedMenu+`) WHERE code='resultados' AND available)),
        EXISTS(SELECT FROM rumo.cycle_releases WHERE cycle_id=c.id AND kind='risk_matrix' AND revoked_at IS NULL) AND ($3 OR EXISTS(SELECT FROM rumo.company_menu(c.organization_id,`+publishedMenu+`) WHERE code='inventario' AND available)),
        COALESCE((SELECT string_agg(id::text,',' ORDER BY id) FROM rumo.cycle_releases
            WHERE cycle_id=c.id AND kind IN ('survey_results','risk_matrix') AND revoked_at IS NULL),''),
        to_char(c.opened_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY') || ' a ' ||
            to_char(c.closed_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY'),
        COALESCE(a.result,'{}') FROM rumo.cycles c LEFT JOIN rumo.cycle_assessments a ON a.cycle_id=c.id
        WHERE c.organization_id=$1 AND c.id=ANY($2::uuid[]) ORDER BY c.opened_at,c.id`, org, ids, api.demo)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[pairCycle])
}
func metricsBetween(a, b pairCycle) []comparisonMetric {
	result := []comparisonMetric{}
	for _, s := range a.Assessment.Scopes {
		j := slices.IndexFunc(b.Assessment.Scopes, func(x scoredScope) bool { return x.ID == s.ID })
		if j < 0 {
			continue
		}
		other := b.Assessment.Scopes[j]
		if s.Base < minBase || other.Base < minBase {
			continue
		}
		appendMetric := func(id, name, group string, x, y float64) {
			result = append(result, comparisonMetric{id, name, group, s.ID, s.Name, x, y, round2(y - x)})
		}
		if a.Results && b.Results {
			for _, ind := range s.Indicators {
				i := slices.IndexFunc(other.Indicators, func(x indicator) bool { return x.ID == ind.ID })
				if i >= 0 && ind.Base >= minBase && other.Indicators[i].Base >= minBase {
					appendMetric(ind.ID, ind.Name, "Indicadores desfavoráveis", ind.UnfavorablePercent, other.Indicators[i].UnfavorablePercent)
				}
			}
		}
		if a.Risks && b.Risks && a.Matrix == b.Matrix {
			for _, v := range s.Risks {
				i := slices.IndexFunc(other.Risks, func(x risk) bool { return x.Name == v.Name })
				if i >= 0 {
					appendMetric(v.Name, v.Name, "Prevalência por perigo", v.Prevalence, other.Risks[i].Prevalence)
				}
			}
		}
	}
	return result
}
func (api accountDesk) compareCycles(w http.ResponseWriter, r *http.Request) {
	var left, right pgtype.UUID
	if left.Scan(chi.URLParam(r, "baseline")) != nil || right.Scan(chi.URLParam(r, "followup")) != nil || left == right {
		http.Error(w, "Selecione dois ciclos distintos.", 400)
		return
	}
	var in struct {
		Revision   int
		Compatible *bool
		Rationale  string
	}
	write := r.Method == http.MethodPost
	if write {
		if !readLimitedJSON(w, r, &in, 32768) {
			return
		}
		if in.Compatible == nil || !validReviewText(in.Rationale, 4000) {
			http.Error(w, "Registre a decisão e o fundamento da comparação.", 400)
			return
		}
	}
	view := pairedComparison{Reasons: []string{}, Changes: []string{}, Metrics: []comparisonMetric{}}
	ctx := r.Context()
	err := api.withMonitoring(w, r, "v8comparar", func(tx pgx.Tx, ac assessmentAccess) error {
		if write && !ac.reviewer {
			return pgx.ErrNoRows
		}
		pair, err := api.comparisonPair(ctx, tx, ac.org, left, right)
		if err != nil {
			return err
		}
		if err = describeComparison(ctx, tx, ac, pair, &view); err != nil {
			return err
		}
		if write {
			revision := 0
			if len(view.History) > 0 {
				revision = view.History[0].Revision
			}
			if in.Revision != revision {
				return cycleError("A avaliação de contexto mudou. Confira a revisão.")
			}
			if len(view.Reasons) > 0 && *in.Compatible {
				return cycleError("A incompatibilidade técnica impede confirmar esta comparação.")
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.comparison_reviews(organization_id,baseline_id,followup_id,revision,compatible,rationale,author_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, ac.org, left, right, revision+1, *in.Compatible, in.Rationale, ac.actor)
			if err != nil {
				return err
			}
			ac.cycle = right
			return recordAssessmentEvent(ctx, tx, ac, "comparison.context_reviewed", map[string]any{"baseline": left, "revision": revision + 1})
		}
		return completeComparison(pair, &view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if write {
		w.WriteHeader(204)
		return
	}
	writeOne(w, 200, view, nil)
}

// Build reports and the interactive view from the same method, publication,
// population and human-review checks. The caller already locked both cycles.
func describeComparison(ctx context.Context, tx pgx.Tx, ac assessmentAccess, pair []pairCycle, view *pairedComparison) error {
	var err error
	a, b := pair[0], pair[1]
	view.Baseline, view.Followup = a.Name, b.Name
	{
		if err = tx.QueryRow(ctx, `SELECT rumo.contract_access($1) IN ('active','warning')`, ac.org).Scan(&view.CanPublish); err != nil {
			return err
		}
	}
	view.CanReview = ac.reviewer && view.CanPublish
	if a.Method != b.Method || a.Instrument != b.Instrument {
		view.Reasons = append(view.Reasons, "O instrumento ou as regras de cálculo são diferentes.")
	}
	if a.Structure != b.Structure {
		view.Reasons = append(view.Reasons, "As abrangências ou a estrutura de setores congeladas diferem.")
	}
	if a.Purpose != b.Purpose {
		view.Changes = append(view.Changes, "A finalidade registrada mudou entre os ciclos.")
	}
	if a.Population != b.Population || a.Eligible != b.Eligible {
		view.Reasons = append(view.Reasons, "As populações de elegíveis congeladas são diferentes.")
	}
	if a.Matrix != b.Matrix {
		view.Reasons = append(view.Reasons, "Os ciclos usam matrizes diferentes.")
	}
	if !(a.Results && b.Results) && !(a.Risks && b.Risks && a.Matrix == b.Matrix) {
		view.Reasons = append(view.Reasons, "Nenhum produto comparável está liberado nos dois ciclos.")
	}
	rows, err := tx.Query(ctx, `SELECT r.revision,r.compatible,r.rationale,p.name FROM rumo.comparison_reviews r JOIN rumo.accounts a ON a.id=r.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE r.organization_id=$1 AND r.baseline_id=$2 AND r.followup_id=$3 ORDER BY revision DESC`, ac.org, a.ID, b.ID)
	if err != nil {
		return err
	}
	view.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[comparisonReview])
	if err != nil {
		return err
	}

	return nil
}
func completeComparison(pair []pairCycle, view *pairedComparison) error {
	a, b := pair[0], pair[1]
	if len(view.History) == 0 {
		view.Reasons = append(view.Reasons, "Contexto e população aguardam avaliação técnica.")
	}
	if len(view.History) > 0 && !view.History[0].Comparable {
		view.Reasons = append(view.Reasons, view.History[0].Rationale)
	}
	if len(view.Reasons) == 0 {
		view.Metrics = metricsBetween(a, b)
		if len(view.Metrics) == 0 {
			view.Reasons = append(view.Reasons, "Os ciclos não compartilham indicadores divulgáveis neste recorte.")
		}
	}

	if len(view.Metrics) > 0 {
		basis, err := comparisonBasis(pair, view.Metrics)
		if err != nil {
			return err
		}
		view.Basis = basis
	}
	return nil
}
