//go:build rumo_demo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type planDocExecution struct {
	Scope    string `json:"scope"`
	Status   string `json:"status"`
	Owners   string `json:"owners"`
	Planned  string `json:"planned,omitempty"`
	Due      string `json:"due"`
	Started  string `json:"started,omitempty"`
	Finished string `json:"finished,omitempty"`
	Proof    bool   `json:"proof"`
	Overdue  bool   `json:"overdue"`
}
type planDocMeasure struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Decision string             `json:"decision"`
	Rows     []planDocExecution `json:"executions"`
}
type planDocument struct {
	Pathway   string           `json:"pathway"`
	Source    string           `json:"source"`
	Company   string           `json:"company"`
	Cycle     string           `json:"cycle"`
	Generated string           `json:"generated"`
	Version   int              `json:"version"`
	Counts    planSummary      `json:"counts"`
	Measures  []planDocMeasure `json:"measures"`
}

var planStatusLabels = map[string]string{"planned": "Planejada", "underway": "Em andamento", "completed": "Concluída"}
var decisionLabels = map[string]string{"accept": "Aceita", "adapt": "Adaptada", "replace": "Substituída", "create": "Criada pela empresa", "defer": "Adiada", "decline": "Recusada"}

func documentDate(s string) string {
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[8:10] + "/" + s[5:7] + "/" + s[:4]
	}
	return s
}

func renderPlanDocument(doc planDocument) ([]byte, error) {
	var d summaryPDF
	if err := d.start("Plano de ação e acompanhamento"); err != nil {
		return nil, err
	}
	if err := d.paragraph(doc.Company+" · "+doc.Cycle, "bold", 18, 4); err != nil {
		return nil, err
	}
	lines := []string{fmt.Sprintf("Versão %d · Gerada em %s", doc.Version, doc.Generated), "Documento de origem · " + doc.Source,
		fmt.Sprintf("Medidas · %d    Execuções · %d    Concluídas · %d    Atrasadas · %d    Evidência pendente · %d",
			doc.Counts.Measures, doc.Counts.Executions, doc.Counts.Completed, doc.Counts.Overdue, doc.Counts.PendingProof)}
	for _, s := range lines {
		if err := d.paragraph(s, "regular", 11, 2); err != nil {
			return nil, err
		}
	}
	for _, m := range doc.Measures {
		if d.y > 718 {
			if err := d.newPage(); err != nil {
				return nil, err
			}
		}
		d.y += 7
		if err := d.paragraph(m.Title+" · "+m.Decision, "bold", 13, 2); err != nil {
			return nil, err
		}
		if len(m.Rows) == 0 {
			if err := d.paragraph("Sem execução registrada.", "regular", 10, 3); err != nil {
				return nil, err
			}
		}
		for _, ex := range m.Rows {
			if d.y > 736 {
				if err := d.newPage(); err != nil {
					return nil, err
				}
			}
			text := ex.Scope + " · " + ex.Status
			if ex.Overdue {
				text += " · Atrasada"
			}
			if err := d.paragraph(text, "bold", 11, 0); err != nil {
				return nil, err
			}
			proof := "Pendente"
			if ex.Proof {
				proof = "Registrada"
			}
			text = "Responsáveis · " + ex.Owners + "    Prazo · " + documentDate(ex.Due) + "    Evidência · " + proof
			if ex.Planned != "" {
				text += "    Início previsto · " + documentDate(ex.Planned)
			}
			if ex.Started != "" {
				text += "    Início efetivo · " + documentDate(ex.Started)
			}
			if ex.Finished != "" {
				text += "    Conclusão efetiva · " + documentDate(ex.Finished)
			}
			if err := d.paragraph(text, "regular", 10, 4); err != nil {
				return nil, err
			}
		}
	}
	var b bytes.Buffer
	_, err := d.pdf.WriteTo(&b)
	return b.Bytes(), err
}

func emitPlanDocument(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID, pathRevision int) error {
	var same bool
	err := tx.QueryRow(ctx, `SELECT d.kind='plan' AND d.pathway_revision=$3 AND d.author_id=$4 FROM rumo.cycle_documents d
        WHERE d.cycle_id=$1 AND d.id=$2 AND `+documentVisible, ac.cycle, id, pathRevision, ac.actor).Scan(&same)
	if err == nil {
		if same {
			return nil
		}
		return cycleError("O identificador pertence a outro documento.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	pathway, err := checkPathVersion(ctx, tx, ac.cycle, pathRevision)
	if err != nil {
		return err
	}
	doc := planDocument{Pathway: pathway}
	sourceKind := "inventory"
	if pathway == "dispensa" {
		sourceKind = "aep"
	}
	var source, release pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT d.id,d.title||' · versão '||d.version,d.release_id FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.pathway_revision=$2
        AND d.kind=$3 AND `+documentVisible+` ORDER BY d.version DESC LIMIT 1`, ac.cycle, pathRevision, sourceKind).Scan(&source, &doc.Source, &release)
	if errors.Is(err, pgx.ErrNoRows) {
		return cycleError("Registre o documento de origem do percurso antes de emitir o extrato.")
	}
	if err != nil {
		return err
	}
	view, err := loadExecutionPlan(ctx, tx, ac)
	if err != nil {
		return err
	}
	doc.Cycle, doc.Counts = view.Cycle, view.Summary
	err = tx.QueryRow(ctx, `SELECT name,to_char(statement_timestamp() AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI'),
        (SELECT COALESCE(max(version),0)+1 FROM rumo.cycle_documents WHERE cycle_id=$2 AND kind='plan') FROM rumo.organizations WHERE id=$1`, ac.org, ac.cycle).Scan(&doc.Company, &doc.Generated, &doc.Version)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(view.Measures, &doc.Measures); err != nil {
		return err
	}
	byID := map[string]*planDocMeasure{}
	for i := range doc.Measures {
		m := &doc.Measures[i]
		m.Decision = decisionLabels[m.Decision]
		m.Rows = []planDocExecution{}
		byID[m.ID] = m
	}
	for _, r := range view.Rows {
		owners := strings.Join(r.Names, ", ")
		if owners == "" {
			owners = "A definir"
		}
		m := byID[r.Measure]
		m.Rows = append(m.Rows, planDocExecution{Scope: r.Scope, Status: planStatusLabels[r.Status], Owners: owners, Planned: r.Planned, Due: r.Due, Started: r.Started, Finished: r.Finished,
			Proof: r.Proof != "", Overdue: r.Overdue})
	}
	rows, err := tx.Query(ctx, `SELECT id::text,scope_name,COALESCE(measure,'Encaminhamento obrigatório'),COALESCE(responsible,'A definir'),
        to_char(due_at AT TIME ZONE 'America/Fortaleza','YYYY-MM-DD'),COALESCE(to_char(completed_at AT TIME ZONE 'America/Fortaleza','YYYY-MM-DD'),''),
        completed_at IS NULL AND due_at<statement_timestamp() FROM rumo.report_actions WHERE organization_id=$1 AND cycle_id=$2 ORDER BY due_at,id`, ac.org, ac.cycle)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m planDocMeasure
		var ex planDocExecution
		if err = rows.Scan(&m.ID, &ex.Scope, &m.Title, &ex.Owners, &ex.Due, &ex.Finished, &ex.Overdue); err != nil {
			return err
		}
		ex.Status = "Pendente"
		if ex.Finished != "" {
			ex.Status = "Concluída"
			ex.Proof = true
		}
		m.Decision = "Obrigatória"
		m.Rows = []planDocExecution{ex}
		doc.Measures = append(doc.Measures, m)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	pdf, err := renderPlanDocument(doc)
	if err != nil {
		return err
	}
	var guard *pgtype.UUID
	if release.Valid {
		guard = &release
	}
	if err = saveDocument(ctx, tx, ac, id, "plan", "Extrato do Plano de ação", pathRevision, guard, doc, []documentFormat{{Key: "pdf", Name: fmt.Sprintf("plano-v%d.pdf", doc.Version), Media: "application/pdf", Bytes: pdf}}); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.document_sources(cycle_id,document_id,source_id) VALUES($1,$2,$3)`, ac.cycle, id, source)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.document_release_dependencies(cycle_id,document_id,release_id)
        SELECT cycle_id,$2,release_id FROM rumo.document_release_dependencies WHERE cycle_id=$1 AND document_id=$3`, ac.cycle, id, source)
	return err
}

func (api demoAPI) planDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID              pgtype.UUID
		PathwayRevision int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Informe o identificador do documento.", 400)
		return
	}
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return emitPlanDocument(r.Context(), tx, ac, in.ID, in.PathwayRevision)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
