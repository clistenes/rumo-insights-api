//go:build rumo_demo

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func annexTables(v assessmentView) []annexTable {
	var tables []annexTable
	for _, scope := range v.Scopes {
		t := annexTable{Scope: scope.Name, Base: scope.Base}
		for _, r := range scope.Risks {
			level := r.Level
			var reviewText string
			for _, review := range v.Reviews {
				if review.Sector == scope.ID && review.Hazard == r.Name {
					level = review.Level
					reviewText = fmt.Sprintf("Revisão %d · %s\n%s · %s\n%s", review.Revision, review.Author, review.Source, review.Justification, review.Evidence)
					break
				}
			}
			label := fmt.Sprintf("%s\n%s · P %d × S %d\nPrevalência %g%% · Cálculo original %s", r.Name, level, r.Probability, r.Severity, r.Prevalence, r.Level)
			if r.UnderReview {
				label += "\nSob apuração"
			}
			exposure, controls, evidence := "Caracterização pendente", "", ""
			for _, e := range v.Inventory {
				if e.Sector == scope.ID && e.Hazard == r.Name {
					f := e.Fields
					exposure = fmt.Sprintf("Fonte · %s\nCircunstâncias · %s\nAtividades · %s\nGrupos expostos · %s\nAgravos potenciais · %s", f.Source, f.Circumstances, f.Activities, f.Groups, f.Harm)
					controls = f.Controls
					evidence = fmt.Sprintf("%s\nRegistro %d · %s", f.Evidence, e.Revision, e.Author)
					if e.PreliminaryLocation != "" {
						evidence += "\nLevantamento preliminar · " + e.PreliminaryLocation
					}
					break
				}
			}
			if reviewText != "" {
				evidence = strings.TrimSpace(evidence + "\n" + reviewText)
			}
			names := map[string]string{"D20": "Assédio sexual", "D21": "Ameaças de violência", "D22": "Violência física", "D23": "Assédio moral"}
			for _, report := range scope.Reports {
				if names[report.Type] != r.Name {
					continue
				}
				if report.Protection != "" {
					evidence = strings.TrimSpace(evidence + "\n" + report.Protection)
				}
				var origins []string
				for origin, n := range report.Origins {
					origins = append(origins, fmt.Sprintf("%s · %d", origin, n))
				}
				sort.Strings(origins)
				if len(origins) > 0 {
					evidence = strings.TrimSpace(evidence + "\nOrigens · " + strings.Join(origins, ", "))
				}
			}
			for _, a := range v.Actions {
				if a.Sector == scope.ID && names[a.Type] == r.Name {
					state := "Pendente"
					if a.Completed {
						state = "Concluída"
					}
					controls = strings.TrimSpace(controls + "\nEncaminhamento obrigatório · " + state)
					if a.Measure != "" {
						controls += "\n" + a.Measure
					}
				}
			}
			t.Rows = append(t.Rows, []string{label, exposure, controls, evidence})
		}
		tables = append(tables, t)
	}
	return tables
}

func emitInventory(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID, pathRevision int) error {
	var same bool
	err := tx.QueryRow(ctx, `SELECT d.kind='inventory' AND d.pathway_revision=$3 AND d.author_id=$4 FROM rumo.cycle_documents d
        WHERE d.cycle_id=$1 AND d.id=$2 AND `+documentVisible, ac.cycle, id, pathRevision, ac.actor).Scan(&same)
	if err == nil {
		if same {
			return nil
		}
		return cycleError("O identificador já pertence a outro documento.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	pathway, err := checkPathVersion(ctx, tx, ac.cycle, pathRevision)
	if err != nil {
		return err
	}
	if pathway != "pgr" {
		return cycleError("O percurso registrado segue da AEP às medidas.")
	}
	var matrix pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM rumo.cycle_releases WHERE cycle_id=$1 AND kind='risk_matrix' AND revoked_at IS NULL`, ac.cycle).Scan(&matrix)
	if errors.Is(err, pgx.ErrNoRows) {
		return cycleError("Aguarde a liberação da matriz e do inventário.")
	}
	if err != nil {
		return err
	}
	var annex inventoryAnnex
	var aepID pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT id,title||' · versão '||version FROM rumo.cycle_documents WHERE cycle_id=$1 AND kind='aep' AND pathway_revision=$2 ORDER BY version DESC LIMIT 1`, ac.cycle, pathRevision).Scan(&aepID, &annex.AEP)
	if errors.Is(err, pgx.ErrNoRows) {
		return cycleError("Registre a versão da AEP que fundamenta este inventário.")
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT o.name,c.name,(SELECT COALESCE(max(version),0)+1 FROM rumo.cycle_documents WHERE cycle_id=c.id AND kind='inventory')
        FROM rumo.cycles c JOIN rumo.organizations o ON o.id=c.organization_id WHERE c.id=$1`, ac.cycle).Scan(&annex.Company, &annex.Cycle, &annex.Version)
	if err != nil {
		return err
	}
	var view assessmentView
	// All issuers use the released client projection, even if the technical
	// profile can read private review history elsewhere.
	ac.reviewer = false
	if err = loadAssessmentView(ctx, tx, ac, &view); err != nil {
		return err
	}
	annex.Method, annex.Notice, annex.Tables = view.Version, view.Notice, annexTables(view)
	if len(annex.Tables) == 0 {
		return cycleError("Base insuficiente para emissão do inventário.")
	}
	word, err := wordAnnex(annex)
	if err != nil {
		return err
	}
	excel, err := excelAnnex(annex)
	if err != nil {
		return err
	}
	stem := fmt.Sprintf("inventario-v%d", annex.Version)
	formats := []documentFormat{{Key: "docx", Name: stem + ".docx", Media: wordMime, Bytes: word}, {Key: "xlsx", Name: stem + ".xlsx", Media: excelMime, Bytes: excel}}
	scopes := make([]string, 0, len(annex.Tables))
	for _, t := range annex.Tables {
		scopes = append(scopes, t.Scope)
	}
	err = saveDocument(ctx, tx, ac, id, "inventory", "Anexo psicossocial · Inventário", pathRevision, &matrix, map[string]any{
		"pathway": pathway, "aep": aepID.String(), "method": annex.Method, "scopes": scopes}, formats)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.document_sources(cycle_id,document_id,source_id) VALUES($1,$2,$3)`, ac.cycle, id, aepID)
	if err != nil {
		return err
	}
	if view.Release["survey_results"] {
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_release_dependencies(cycle_id,document_id,release_id) SELECT $1,$2,id FROM rumo.cycle_releases
            WHERE cycle_id=$1 AND kind='survey_results' AND revoked_at IS NULL`, ac.cycle, id)
	}
	return err
}

func (api demoAPI) inventoryDocument(w http.ResponseWriter, r *http.Request) {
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
	err := api.withWorkingCycle(w, r, workRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return emitInventory(r.Context(), tx, ac, in.ID, in.PathwayRevision)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
