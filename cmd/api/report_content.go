package main

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var reportTitles = map[string]string{"executive_report": "Avaliação de riscos psicossociais · Resumo executivo", "technical_report": "Avaliação de riscos psicossociais · Relatório técnico"}

type reportSection struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}
type editorialContent struct {
	Analysis   string `json:"analysis"`
	Priorities string `json:"priorities"`
	Listening  string `json:"listening"`
	Next       string `json:"next"`
}
type reportContent struct {
	Brand        *reportBrand    `json:"brand,omitempty"`
	Title        string          `json:"title"`
	Organization string          `json:"organization"`
	Cycle        string          `json:"cycle"`
	Method       string          `json:"method"`
	Collection   string          `json:"collection"`
	Sections     []reportSection `json:"sections"`
}

func (doc *reportContent) add(title string, lines []string) {
	var clean []string
	for _, s := range lines {
		if strings.TrimSpace(s) != "" {
			clean = append(clean, s)
		}
	}
	if len(clean) > 0 {
		doc.Sections = append(doc.Sections, reportSection{title, clean})
	}
}
func originLines(scope scoredScope) []string {
	var lines []string
	for _, r := range scope.Reports {
		label := scope.Name + " · " + r.Type + " · sob apuração"
		if r.Protection != "" {
			label += " · " + r.Protection
		}
		var names []string
		for name, n := range r.Origins {
			names = append(names, fmt.Sprintf("%s · %d", name, n))
		}
		sort.Strings(names)
		if len(names) > 0 {
			label += " · " + strings.Join(names, ", ")
		}
		lines = append(lines, label)
	}
	return lines
}
func makeReportContent(ctx context.Context, tx pgx.Tx, ac assessmentAccess, kind string, n editorialContent) (reportContent, []pgtype.UUID, error) {
	doc := reportContent{Title: reportTitles[kind]}
	var releases []pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT o.name,c.name,c.scope_snapshot->>'method',
        to_char(c.opened_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY')||' a '||to_char(c.closed_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY'),
        ARRAY(SELECT id FROM rumo.cycle_releases WHERE cycle_id=c.id AND kind IN ('survey_results','risk_matrix') AND revoked_at IS NULL ORDER BY id)
        FROM rumo.cycles c JOIN rumo.organizations o ON o.id=c.organization_id WHERE c.id=$1`, ac.cycle).Scan(&doc.Organization, &doc.Cycle, &doc.Method, &doc.Collection, &releases)
	if err != nil {
		return doc, nil, err
	}
	brand, err := reportBrandAtDraft(ctx, tx, ac.org)
	if err != nil {
		return doc, nil, err
	}
	doc.Brand = &brand
	var view assessmentView
	ac.reviewer = false
	if err = loadAssessmentView(ctx, tx, ac, &view); err != nil {
		return doc, nil, err
	}
	general := []string{view.Notice}
	if p := view.Participation; p != nil {
		general = append(general, fmt.Sprintf("Empresa toda · %d elegíveis · %d concluídos · %d excluídos da pontuação · %d válidos.", p.Eligible, p.Completed, p.Excluded, p.Valid))
	}
	if len(view.Scopes) == 0 {
		general = append(general, "Resultados agregados indisponíveis para esta emissão.")
	}
	var riskLines, indicators, sectors, favorable, reports []string
	for i, scope := range view.Scopes {
		if i > 0 {
			sectors = append(sectors, fmt.Sprintf("%s · %d questionários válidos", scope.Name, scope.Base))
		}
		for _, v := range scope.Risks {
			if i == 0 && kind == "executive_report" {
				riskLines = append(riskLines, fmt.Sprintf("%s · %s · %s · P %d × S %d", scope.Name, v.Name, v.Level, v.Probability, v.Severity))
			}
		}
		for _, v := range scope.Indicators {
			line := fmt.Sprintf("%s · %s · %s · base %d · desfavoráveis %g%%", scope.Name, v.Name, v.Class, v.Base, v.UnfavorablePercent)
			if v.Mean != nil {
				line += fmt.Sprintf(" · escore %g", *v.Mean)
			}
			indicators = append(indicators, line)
			if i == 0 && v.Class == "Favorável" {
				favorable = append(favorable, v.Name)
			}
		}
		reports = append(reports, originLines(scope)...)
	}
	rows, err := tx.Query(ctx, `SELECT d.title FROM rumo.prevention_cycle_measures m JOIN LATERAL
       (SELECT title,decision FROM rumo.prevention_decisions WHERE organization_id=m.organization_id AND measure_id=m.measure_id ORDER BY revision DESC LIMIT 1) d ON true
       WHERE m.cycle_id=$1 AND d.decision IN ('accept','adapt','replace','create') ORDER BY d.title,m.measure_id`, ac.cycle)
	if err != nil {
		return doc, nil, err
	}
	measures, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return doc, nil, err
	}
	for _, a := range view.Actions {
		state := "Pendente de comprovação"
		if a.Completed {
			state = "Concluído com evidência"
		}
		line := "Encaminhamento obrigatório · " + a.Scope + " · " + state
		if measure := strings.TrimSpace(a.Measure); measure != "" {
			line += " · " + measure
		}
		measures = append(measures, line)
	}
	if len(measures) == 0 {
		measures = append(measures, "Sem medidas assumidas registradas nesta emissão.")
	}
	if kind == "executive_report" {
		doc.add("Resultado geral", append(append(general, n.Analysis), riskLines...))
		doc.add("Relatos sob apuração", reports)
		doc.add("Medidas prioritárias", append(measures, n.Priorities))
		doc.add("Próximos passos", []string{n.Next})
	} else {
		doc.add("1. Introdução", []string{"Avaliação coletiva das condições de trabalho no ciclo " + doc.Cycle + "."})
		doc.add("2. Resumo executivo", append(general, n.Analysis))
		doc.add("3. Metodologia", []string{"Instrumento e regras do ciclo · " + doc.Method, "Recortes divulgáveis respeitam a base mínima e a proteção complementar."})
		doc.add("4. Resultados por dimensão", indicators)
		doc.add("5. Resultados por setor", sectors)
		for _, t := range annexTables(view) {
			for _, row := range t.Rows {
				riskLines = append(riskLines, t.Scope+" · "+strings.Join(row, " · "))
			}
		}
		doc.add("6. Inventário de riscos psicossociais", riskLines)
		doc.add("7. Dimensões em faixa favorável", favorable)
		doc.add("8. Comportamentos ofensivos relatados", append([]string{view.Notice}, reports...))
		doc.add("9. Escuta qualitativa", []string{n.Listening})
		doc.add("10. Plano de ação", append(measures, n.Priorities))
		doc.add("11. Conclusão", []string{n.Next})
		doc.add("Apêndice A · Critérios de cálculo", []string{
			"Pontuação · as opções e o sentido de cada item seguem a versão do instrumento congelada na abertura.",
			"Interpretação · cortes de 33,33 e 66,67 nas escalas de risco e proteção. Os itens de exposição a comportamentos ofensivos usam a regra específica do método.",
			"Classificação do perigo · a probabilidade e a severidade são apresentadas no inventário com a classificação original e a revisão técnica disponível.",
		})
		var severity []string
		for _, h := range assessmentMethod.Hazards {
			severity = append(severity, fmt.Sprintf("%s · S na matriz 4 × 4 · %d · S na matriz 5 × 5 · %d", h.Name, h.S4, h.S5))
		}
		doc.add("Apêndice B · Severidade por perigo", severity)
	}
	return doc, releases, nil
}

func renderReport(doc reportContent, version int, signer, credential, at, editor, analyst string, images []reportImage) ([]documentFormat, error) {
	stem := "relatorio-executivo"
	if doc.Title == reportTitles["technical_report"] {
		stem = "relatorio-tecnico"
	}
	stem += fmt.Sprintf("-v%d", version)
	header := "Relatórios"
	signature := "Assinatura registrada"
	if doc.Method == assessmentMethod.Version {
		signature = "Assinatura em ambiente de demonstração"
	}
	labels := []string{
		fmt.Sprintf("Versão %d · %s · %s", version, signature, at), "Responsabilidade técnica pelos dados e resultados", "Redação · " + editor, "Análise e aprovação · " + analyst, "Assinatura · " + signer + " · " + credential}
	if doc.Brand != nil {
		labels = append(labels, doc.Brand.Credit)
		if doc.Brand.ShowFarol {
			labels = append(labels, "Método FAROL")
		}
		header = doc.Brand.Issuer + "  /  Relatórios"
	}
	return renderNarrativeDocuments(doc, stem, header, labels, images)
}

func renderNarrativeDocuments(doc reportContent, stem, header string, labels []string, images []reportImage) ([]documentFormat, error) {
	var pdf summaryPDF
	pdf.customHeader = doc.Brand != nil
	if err := pdf.start(header); err != nil {
		return nil, err
	}
	var word strings.Builder
	word.WriteString(`<w:document xmlns:w="` + wordNS + `"><w:body>`)
	parts := map[string]string{}
	media := map[string][]byte{}
	if err := drawReportImages(&pdf, &word, images, parts, media); err != nil {
		return nil, err
	}
	if doc.Brand != nil {
		word.WriteString(wordParagraph(doc.Brand.Issuer, true))
	}
	paragraph := func(s string, bold bool, size float64) error {
		font := "regular"
		if bold {
			font = "bold"
		}
		var emphasis, keepNext string
		if bold {
			emphasis = "<w:b/>"
			keepNext = "<w:keepNext/>"
		}
		fmt.Fprintf(&word, `<w:p><w:pPr><w:spacing w:before="%d" w:after="80"/>%s</w:pPr>`, int(size*5), keepNext)
		for i, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			if i > 0 {
				word.WriteString("<w:r><w:br/></w:r>")
			}
			if strings.TrimSpace(line) == "" {
				pdf.y += size + 4
			} else if err := pdf.paragraph(line, font, size, 0); err != nil {
				return err
			}
			fmt.Fprintf(&word, `<w:r><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri"/>%s<w:color w:val="1B312B"/><w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>`, emphasis, int(size*2), xmlText(line))
		}
		word.WriteString("</w:p>")
		pdf.y += 4
		return nil
	}
	if err := paragraph(doc.Title, true, 19); err != nil {
		return nil, err
	}
	for _, s := range append([]string{doc.Organization + " · " + doc.Cycle, "Coleta efetiva · " + doc.Collection, "Método · " + doc.Method}, labels...) {
		if err := paragraph(s, false, 11); err != nil {
			return nil, err
		}
	}
	for _, section := range doc.Sections {
		if pdf.y > 715 {
			if err := pdf.newPage(); err != nil {
				return nil, err
			}
		}
		if err := paragraph(section.Title, true, 14); err != nil {
			return nil, err
		}
		for _, line := range section.Lines {
			if err := paragraph(line, false, 10); err != nil {
				return nil, err
			}
		}
	}
	word.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="920" w:right="900" w:bottom="920" w:left="900"/></w:sectPr></w:body></w:document>`)
	parts["word/document.xml"] = word.String()
	docx, err := officePackageWithMedia(parts, media, "word/document.xml", officeOverride("word/document.xml", wordMime+".main+xml"))
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	if _, err = pdf.pdf.WriteTo(&buffer); err != nil {
		return nil, err
	}
	return []documentFormat{{Key: "pdf", Name: stem + ".pdf", Media: "application/pdf", Bytes: buffer.Bytes()}, {Key: "docx", Name: stem + ".docx", Media: wordMime, Bytes: docx}}, nil
}
