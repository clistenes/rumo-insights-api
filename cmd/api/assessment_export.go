package main

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/go-chi/chi/v5"
)

var assessmentExtract = template.Must(template.New("extract").Funcs(template.FuncMap{"reportName": reportTypeLabel, "date": reportDeadline}).Parse(`<!doctype html>
<html lang="pt-BR"><meta charset="utf-8"><title>Extrato {{.Title}} de apuração</title>
<h1>Extrato {{.Title}} de apuração</h1><p>Ciclo {{.Cycle}}{{if .Demo}} · demonstração{{end}} · consulta autorizada</p>
{{with .View.Notice}}<p>{{.}}</p>{{end}}
{{with .View.Version}}<p>Método {{.}}</p>{{end}}
{{with .View.Participation}}<p>Empresa toda · {{.Completed}} concluídos · {{.Excluded}} excluídos da pontuação · {{.Valid}} válidos · {{.Eligible}} elegíveis</p>{{end}}
{{range .View.Actions}}<section><h2>{{reportName .Type}} · {{.Scope}}</h2>
<p>Prioridade 1 · prazo {{date .Due}} · {{if .Completed}}Concluída{{else}}Pendente{{end}}</p>
{{with .Responsible}}<p>Responsável: {{.}}</p>{{end}}{{with .Measure}}<p>Medida: {{.}}</p>{{end}}
{{with .Protection}}<p>{{.}}</p>{{end}}{{range $origin,$count:=.Origins}}<p>{{$origin}}: {{$count}}</p>{{end}}</section>{{end}}
{{range .View.Scopes}}{{$scope := .}}<section><h2>{{.Name}}</h2><p>Base válida: {{.Base}}</p>
{{range .Reports}}<p>{{reportName .Type}} · sob apuração</p>{{with .Protection}}<p>{{.}}</p>{{end}}{{range $origin,$count:=.Origins}}<p>{{$origin}}: {{$count}}</p>{{end}}{{end}}
{{range .Indicators}}{{if or $.Technical .Domain (eq .Direction "exposicao")}}<p>{{if $.Technical}}{{.ID}} · {{end}}{{.Name}} · {{.Class}} · base {{.Base}} · desfavorável {{.UnfavorablePercent}}%{{with .Mean}} · escore {{.}}{{end}}{{with .MeanSum}} · soma média {{.}}{{end}}</p>{{end}}{{end}}
{{range .Risks}}{{$risk := .}}<p>{{.Name}} · cálculo {{.Level}}{{if $.Technical}} · P {{.Probability}} × S {{.Severity}} · prevalência {{.Prevalence}}%{{end}}{{if .UnderReview}} · sob apuração{{end}}</p>
{{if $.Technical}}{{range $.View.Inventory}}{{if and (eq .Hazard $risk.Name) (eq .Sector $scope.ID)}}<h3>Caracterização · {{.Hazard}} · revisão {{.Revision}}</h3>
<p>{{.Author}} · {{.At}}</p>{{with .PreliminaryLocation}}<p>Levantamento preliminar · {{.}}</p>{{end}}<dl>{{with .Fields}}<dt>Fonte</dt><dd>{{.Source}}</dd><dt>Circunstâncias</dt><dd>{{.Circumstances}}</dd>
<dt>Atividades</dt><dd>{{.Activities}}</dd><dt>Grupos expostos</dt><dd>{{.Groups}}</dd><dt>Agravos potenciais</dt><dd>{{.Harm}}</dd>
<dt>Controles existentes</dt><dd>{{.Controls}}</dd><dt>Referência de evidência</dt><dd>{{.Evidence}}</dd>{{end}}</dl>{{end}}{{end}}{{end}}{{end}}</section>{{end}}
{{range .View.Reviews}}<p>Revisão {{.Revision}} · {{.Hazard}} · {{.ScopeName}} · {{.Level}} · {{.Author}}{{if $.Technical}} · {{.Source}} · {{.Justification}} · {{.Evidence}}{{end}}</p>{{end}}
</html>`))

func (api assessmentHTTP) exportAssessment(w http.ResponseWriter, r *http.Request) {
	format := chi.URLParam(r, "format")
	if format != "tecnico" && format != "executivo" {
		http.NotFound(w, r)
		return
	}
	view, err := api.readAssessmentView(w, r, true)
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	title := "executivo"
	if format == "tecnico" {
		title = "técnico"
	}
	var buf bytes.Buffer
	err = assessmentExtract.Execute(&buf, struct {
		Title, Cycle    string
		Technical, Demo bool
		View            assessmentView
	}{title, chi.URLParam(r, "cycleID"), format == "tecnico", api.demo, view})
	if err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="extrato-`+format+`.html"`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}
