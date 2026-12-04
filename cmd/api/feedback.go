package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type feedbackMeasure struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type feedbackEdit struct {
	Variant  string   `json:"variant"`
	Opening  string   `json:"opening"`
	Next     string   `json:"next"`
	Measures []string `json:"measures"`
}

var feedbackVariants = map[string]string{"full": "Completa", "brief": "Resumida", "text": "Comunicado em texto"}

func availableMeasures(ctx context.Context, tx pgx.Tx, ac assessmentAccess) ([]feedbackMeasure, error) {
	rows, err := tx.Query(ctx, `SELECT m.measure_id::text,d.title FROM rumo.prevention_cycle_measures m JOIN LATERAL (SELECT title,decision FROM rumo.prevention_decisions
        WHERE organization_id=m.organization_id AND measure_id=m.measure_id ORDER BY revision DESC LIMIT 1)d ON true WHERE m.cycle_id=$1 AND d.decision IN ('accept','adapt','replace','create')
        UNION ALL SELECT id::text,measure FROM rumo.report_actions WHERE cycle_id=$1 AND NULLIF(btrim(measure),'') IS NOT NULL ORDER BY 2,1`, ac.cycle)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[feedbackMeasure])
}
func (api assessmentHTTP) feedbackOptions(w http.ResponseWriter, r *http.Request) {
	var measures []feedbackMeasure
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		measures, err = availableMeasures(r.Context(), tx, ac)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, measures, nil)
}

func feedbackContent(ctx context.Context, tx pgx.Tx, ac assessmentAccess, edit feedbackEdit) (reportContent, []pgtype.UUID, error) {
	doc := reportContent{Title: "Devolutiva aos trabalhadores · " + feedbackVariants[edit.Variant]}
	var releases []pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT o.name,c.name,c.scope_snapshot->>'method',
        to_char(opened_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY')||' a '||to_char(closed_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY'),
        ARRAY(SELECT id FROM rumo.cycle_releases WHERE cycle_id=c.id AND kind IN ('survey_results','risk_matrix') AND revoked_at IS NULL ORDER BY id)
        FROM rumo.cycles c JOIN rumo.organizations o ON o.id=c.organization_id WHERE c.id=$1`, ac.cycle).Scan(&doc.Organization, &doc.Cycle, &doc.Method, &doc.Collection, &releases)
	if err != nil {
		return doc, nil, err
	}
	ac.reviewer = false
	var view assessmentView
	if err = loadAssessmentView(ctx, tx, ac, &view); err != nil {
		return doc, nil, err
	}
	doc.add("Apresentação", []string{edit.Opening})
	if view.Notice != "" {
		doc.add("Comunicado geral", []string{view.Notice})
	}
	levels := map[[2]string]string{}
	for _, v := range view.Reviews {
		levels[[2]string{v.Sector, v.Hazard}] = v.Level
	}
	var risks, strengths, reports []string
	for _, scope := range view.Scopes {
		reports = append(reports, originLines(scope)...)
		for _, v := range scope.Risks {
			level := v.Level
			if reviewed := levels[[2]string{scope.ID, v.Name}]; reviewed != "" {
				level = reviewed
			}
			if level == "Baixo" && !v.UnderReview {
				continue
			}
			line := scope.Name + " · " + v.Name + " · " + level
			if v.UnderReview {
				line += " · Sob apuração"
			}
			if edit.Variant == "full" {
				line += fmt.Sprintf(" · Base válida %d · Prevalência %g%%", scope.Base, v.Prevalence)
			}
			risks = append(risks, line)
		}
		if scope.ID == "" {
			for _, v := range scope.Indicators {
				if v.Direction == "protecao" && v.Class == "Favorável" {
					strengths = append(strengths, v.Name)
				}
			}
		}
	}
	doc.add("Riscos prioritários por abrangência", risks)
	doc.add("Pontos fortes", strengths)
	doc.add("Encaminhamentos coletivos", reports)
	available, err := availableMeasures(ctx, tx, ac)
	if err != nil {
		return doc, nil, err
	}
	selected := map[string]bool{}
	for _, id := range edit.Measures {
		selected[id] = true
	}
	var measures []string
	for _, m := range available {
		if selected[m.ID] {
			measures = append(measures, m.Title)
			delete(selected, m.ID)
		}
	}
	if len(selected) > 0 {
		return doc, nil, cycleError("Uma medida selecionada já não está assumida neste ciclo.")
	}
	if len(measures) == 0 {
		measures = []string{"Nenhuma medida selecionada para esta versão."}
	}
	doc.add("Medidas assumidas selecionadas", measures)
	doc.add("Próximos passos", []string{edit.Next})
	return doc, releases, nil
}

func (api assessmentHTTP) editFeedback(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     pgtype.UUID
		Digest string
		Edit   feedbackEdit
	}
	if !readLimitedJSON(w, r, &in, 512<<10) {
		return
	}
	if feedbackVariants[in.Edit.Variant] == "" || (in.Edit.Opening != "" && !validReviewText(in.Edit.Opening, 12000)) || (in.Edit.Next != "" && !validReviewText(in.Edit.Next, 12000)) {
		http.Error(w, "Revise o formato e a redação da devolutiva.", 400)
		return
	}
	ctx := r.Context()
	var doc reportContent
	var digest string
	sort.Strings(in.Edit.Measures)
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if in.ID.Valid {
			var prior string
			err := tx.QueryRow(ctx, `SELECT d.projection->>'digest' FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.id=$2 AND d.author_id=$3 AND d.kind='feedback' AND `+documentVisible, ac.cycle, in.ID, ac.actor).Scan(&prior)
			if err == nil {
				if prior == in.Digest {
					return nil
				}
				return cycleError("Este identificador pertence a outra versão.")
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var err error
		var releases []pgtype.UUID
		doc, releases, err = feedbackContent(ctx, tx, ac, in.Edit)
		if err != nil {
			return err
		}
		raw, err := json.Marshal([]any{doc, releases, in.Edit})
		if err != nil {
			return err
		}
		digest = fmt.Sprintf("%x", sha256.Sum256(raw))
		if !in.ID.Valid {
			return nil
		}
		if in.Digest != digest {
			return cycleError("A base ou a redação mudou. Confira a prévia atualizada.")
		}
		var version int
		var author string
		err = tx.QueryRow(ctx, `SELECT (SELECT COALESCE(max(version),0)+1 FROM rumo.cycle_documents WHERE cycle_id=$1 AND kind='feedback'),p.name
            FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE a.id=$2`, ac.cycle, ac.actor).Scan(&version, &author)
		if err != nil {
			return err
		}
		stem := fmt.Sprintf("devolutiva-v%d", version)
		edition := fmt.Sprintf("Versão %d · %s", version, author)
		formats, err := renderNarrativeDocuments(doc, stem, "Rumo Insights · Devolutiva", []string{edition}, nil)
		if err != nil {
			return err
		}
		caption := strings.Join([]string{doc.Organization, doc.Cycle, edition, doc.Collection}, " · ")
		slides, err := feedbackSlides(doc.Title, caption, doc.Sections)
		if err != nil {
			return err
		}
		lines := []string{doc.Title, caption}
		for _, s := range doc.Sections {
			lines = append(lines, s.Title, strings.Join(s.Lines, "\n"))
		}
		formats = append(formats, documentFormat{Key: "pptx", Name: stem + ".pptx", Media: pptMime, Bytes: slides},
			documentFormat{Key: "txt", Name: stem + ".txt", Media: "text/plain; charset=utf-8", Bytes: []byte(strings.Join(lines, "\n\n"))})
		if err = saveDocument(ctx, tx, ac, in.ID, "feedback", doc.Title, 0, nil, map[string]any{"feedback": doc, "digest": digest, "edit": in.Edit}, formats); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_release_dependencies(cycle_id,document_id,release_id) SELECT $1,$2,unnest($3::uuid[])`, ac.cycle, in.ID, releases)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if in.ID.Valid {
		w.WriteHeader(204)
		return
	}
	writeOne(w, 200, map[string]any{"preview": doc, "digest": digest}, nil)
}

func (api assessmentHTTP) feedbackOriginals(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if raw := chi.URLParam(r, "docID"); raw != "" && id.Scan(raw) != nil {
		http.NotFound(w, r)
		return
	}
	var list json.RawMessage
	var f documentFormat
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		const visible = ` FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.organization_id=$2 AND d.kind='feedback' AND ` + documentVisible
		if !id.Valid {
			return tx.QueryRow(r.Context(), `SELECT jsonb_build_object('documents',COALESCE(jsonb_agg(jsonb_build_object('id',d.id,'title',d.title,'version',d.version,
                'details',jsonb_build_object('edit',d.projection->'edit'),'formats',(SELECT jsonb_agg(jsonb_build_object('name',f.name,'format',f.format) ORDER BY f.format)
                    FROM rumo.document_originals f WHERE f.cycle_id=d.cycle_id AND f.document_id=d.id)) ORDER BY d.version DESC),'[]'))`+visible, ac.cycle, ac.org).Scan(&list)
		}
		return tx.QueryRow(r.Context(), `SELECT f.name,f.media_type,f.content FROM rumo.document_originals f WHERE f.cycle_id=$1 AND f.document_id=$3 AND f.format=$4
            AND EXISTS(SELECT 1`+visible+` AND d.id=f.document_id)`, ac.cycle, ac.org, id, chi.URLParam(r, "format")).Scan(&f.Name, &f.Media, &f.Bytes)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if !id.Valid {
		writeOne(w, 200, list, nil)
		return
	}
	w.Header().Set("Content-Type", f.Media)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	_, _ = w.Write(f.Bytes)
}
