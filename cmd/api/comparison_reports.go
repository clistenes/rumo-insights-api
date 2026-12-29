package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type comparisonEdit struct {
	Model     string `json:"model"`
	Title     string `json:"title"`
	Analysis  string `json:"analysis"`
	Next      string `json:"next"`
	Selection []int  `json:"selection"`
}
type comparisonInput struct {
	ID       pgtype.UUID
	Basis    string
	Revision int
	Edit     comparisonEdit
}

// Bind the selection to server-calculated, disclosable figures and the actual
// release IDs. Revoking and reissuing a release must not unlock a prior file.
func comparisonBasis(pair []pairCycle, metrics []comparisonMetric) (string, error) {
	value, err := json.Marshal([]any{pair[0].ID, pair[1].ID, pair[0].ReleasedIDs, pair[1].ReleasedIDs, metrics})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(value)), nil
}

func (api accountDesk) comparisonReports(w http.ResponseWriter, r *http.Request) {
	var left, right, id pgtype.UUID
	var input comparisonInput
	format := chi.URLParam(r, "format")
	mime := map[string]string{"pdf": "application/pdf", "docx": wordMime, "pptx": pptMime}[format]
	if left.Scan(chi.URLParam(r, "baseline")) != nil || right.Scan(chi.URLParam(r, "followup")) != nil || left == right ||
		format != "" && (mime == "" || id.Scan(chi.URLParam(r, "reportID")) != nil) {
		http.NotFound(w, r)
		return
	}
	writing := r.Method == http.MethodPost
	if writing {
		if !readLimitedJSON(w, r, &input, 128<<10) {
			return
		}
		edit := &input.Edit
		edit.Title = strings.TrimSpace(edit.Title)
		edit.Analysis = strings.TrimSpace(edit.Analysis)
		edit.Next = strings.TrimSpace(edit.Next)
		if !input.ID.Valid || input.Revision < 1 || !slices.Contains([]string{"executive", "detailed"}, edit.Model) ||
			!validReviewText(edit.Title, 160) || !validReviewText(edit.Analysis, 12000) ||
			edit.Next != "" && !validReviewText(edit.Next, 4000) || len(edit.Selection) == 0 {
			http.Error(w, "Confira o modelo, o título, os indicadores e a análise.", 400)
			return
		}
		slices.Sort(edit.Selection)
	}
	ctx := r.Context()
	var data []byte
	var version int
	err := api.withMonitoring(w, r, "v8comparar", func(tx pgx.Tx, ac assessmentAccess) error {
		pair, err := api.comparisonPair(ctx, tx, ac.org, left, right)
		if err != nil {
			return err
		}
		var view pairedComparison
		if err = describeComparison(ctx, tx, ac, pair, &view); err != nil {
			return err
		}
		if err = completeComparison(pair, &view); err != nil {
			return err
		}
		if len(view.Metrics) == 0 {
			return pgx.ErrNoRows
		}
		if writing {
			if input.Basis != view.Basis || input.Revision != view.History[0].Revision {
				return cycleError("A base ou o parecer mudou. Atualize a comparação e confira novamente.")
			}
			return issueComparisonReport(ctx, tx, ac, pair, view, input)
		}
		if format != "" {
			return tx.QueryRow(ctx, `SELECT version,CASE $6::text WHEN 'docx' THEN docx WHEN 'pdf' THEN pdf WHEN 'pptx' THEN pptx END
                FROM rumo.comparison_reports WHERE organization_id=$1 AND baseline_id=$2 AND followup_id=$3 AND source_digest=$4 AND id=$5`,
				ac.org, left, right, view.Basis, id, format).Scan(&version, &data)
		}
		return tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',r.id,'version',r.version,'revision',r.review_revision,
            'edit',r.edit,'author',p.name,'at',r.generated_at) ORDER BY r.version DESC),'[]')
            FROM rumo.comparison_reports r JOIN rumo.accounts a ON a.id=r.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE r.organization_id=$1 AND r.baseline_id=$2 AND r.followup_id=$3 AND r.source_digest=$4`,
			ac.org, left, right, view.Basis).Scan(&data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if writing {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if format == "" {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="comparativo-v%d.%s"`, version, format))
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	_, _ = w.Write(data)
}

func issueComparisonReport(ctx context.Context, tx pgx.Tx, ac assessmentAccess, pair []pairCycle, view pairedComparison, input comparisonInput) error {
	a, b := pair[0], pair[1]
	edit := input.Edit
	var same bool
	err := tx.QueryRow(ctx, `SELECT (source_digest,author_id,review_revision,edit)=($5,$6,$7,$8::jsonb)
        FROM rumo.comparison_reports WHERE organization_id=$1 AND baseline_id=$2 AND followup_id=$3 AND id=$4`,
		ac.org, a.ID, b.ID, input.ID, view.Basis, ac.actor, input.Revision, edit).Scan(&same)
	if err == nil {
		if same {
			return nil
		}
		return cycleError("Esta versão já foi emitida. Confira o histórico.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	doc := reportContent{Title: edit.Title, Cycle: a.Name + " → " + b.Name, Collection: a.Collection + " / " + b.Collection, Method: a.Method}
	var version int
	var author, at string
	err = tx.QueryRow(ctx, `SELECT o.name,p.name,to_char(statement_timestamp() AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI'),
        COALESCE((SELECT max(version) FROM rumo.comparison_reports WHERE organization_id=$1 AND baseline_id=$2 AND followup_id=$3),0)+1
        FROM rumo.organizations o JOIN rumo.accounts a ON a.id=$4 JOIN rumo.people p ON p.id=a.person_id WHERE o.id=$1`,
		ac.org, a.ID, b.ID, ac.actor).Scan(&doc.Organization, &author, &at, &version)
	if err != nil {
		return err
	}
	model := "Executivo"
	if edit.Model == "detailed" {
		model = "Detalhado"
	}
	label := fmt.Sprintf("Comparativo %s · Versão %d · %s · %s", model, version, author, at)
	if err = fillComparisonReport(&doc, view, edit); err != nil {
		return err
	}

	files, err := renderNarrativeDocuments(doc, fmt.Sprintf("comparativo-v%d", version), "Comparação entre ciclos", []string{label}, nil)
	if err != nil {
		return err
	}
	originals := map[string][]byte{}
	for _, f := range files {
		originals[f.Key] = f.Bytes
	}
	slides, err := feedbackSlides(doc.Title, doc.Organization+" · "+doc.Cycle+" · "+label, doc.Sections)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.comparison_reports(organization_id,baseline_id,followup_id,review_revision,id,version,source_digest,author_id,edit,snapshot,docx,pdf,pptx)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		ac.org, a.ID, b.ID, input.Revision, input.ID, version, view.Basis, ac.actor, edit, doc, originals["docx"], originals["pdf"], slides)
	if err != nil {
		return err
	}
	ac.cycle = b.ID
	return recordAssessmentEvent(ctx, tx, ac, "comparison.report_generated", map[string]any{"baseline": a.ID, "report": input.ID, "version": version, "review": input.Revision, "model": edit.Model})
}

func fillComparisonReport(doc *reportContent, view pairedComparison, edit comparisonEdit) error {
	review := view.History[0]
	if edit.Model == "detailed" {
		doc.add("Contexto e comparabilidade", append([]string{fmt.Sprintf("Revisão %d · %s", review.Revision, review.Author), review.Rationale}, view.Changes...))
		doc.add("Critério de leitura", []string{"A variação em pontos percentuais corresponde à reavaliação menos a referência. Os resultados são coletivos e não permitem atribuir causa a uma intervenção."})
	}
	doc.add("Análise da equipe", []string{edit.Analysis})
	var heading string
	var lines []string
	for i, id := range edit.Selection {
		if id < 0 || id >= len(view.Metrics) || i > 0 && edit.Selection[i-1] == id {
			return cycleError("Confira a seleção de indicadores disponíveis.")
		}
		m := view.Metrics[id]
		group := m.ScopeName + " · " + m.Group
		if group != heading {
			doc.add(heading, lines)
			heading = group
			lines = nil
		}
		from := strings.Replace(fmt.Sprintf("%.2f%%", m.From), ".", ",", 1)
		to := strings.Replace(fmt.Sprintf("%.2f%%", m.To), ".", ",", 1)
		delta := strings.Replace(fmt.Sprintf("%+.2f p.p.", m.Change), ".", ",", 1)
		line := from + " → " + to + " (" + delta + ")"
		if edit.Model == "detailed" {
			line = "Referência " + from + " · Reavaliação " + to + " · Variação " + delta
		}
		lines = append(lines, m.Name+" · "+line)
	}
	doc.add(heading, lines)
	doc.add("Próximos passos", []string{edit.Next})
	return nil
}
