//go:build rumo_demo

package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (api demoAPI) executionPlan(w http.ResponseWriter, r *http.Request) {
	var view executionPlanView
	err := api.withWorkingCycle(w, r, planRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		view, err = loadExecutionPlan(r.Context(), tx, ac)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, view, nil)
}

func (api demoAPI) plans(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,'plan',`+planSummaryJSON+`) ORDER BY c.created_at DESC)
        FROM rumo.plan_account_access m JOIN rumo.cycles c ON c.id=m.cycle_id JOIN rumo.plan_summaries ps ON ps.cycle_id=c.id
        WHERE m.organization_id=$2 AND m.account_id=$1),'[]') WHERE EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
        WHERE o.id=$2 AND o.archived_at IS NULL AND g.role_code='plan_member')`, actorID(r), org).Scan(&result)
	writeOne(w, http.StatusOK, result, err)
}

var planExtract = template.Must(template.New("plan").Funcs(template.FuncMap{"status": func(s string) string {
	return map[string]string{"planned": "Planejada", "underway": "Em andamento", "completed": "Concluída"}[s]
}}).Parse(`<!doctype html><html lang="pt-BR"><meta charset="utf-8"><title>Extrato do Plano</title>
<h1>Plano de ação · {{.Cycle}}</h1><p>Extrato de desenvolvimento</p>{{with .Summary}}<p>{{.Measures}} medidas · {{.Executions}} execuções · {{.Completed}} concluídas · {{.Overdue}} atrasadas · {{.PendingProof}} com evidência pendente</p>{{end}}
{{range .Groups}}<section><h2>{{.Title}}</h2>{{range .Rows}}<p>{{.Scope}} · {{status .Status}} · prazo {{.Due}}{{if .Overdue}} · Atrasada{{end}}</p>
{{range .Names}}<p>Responsável · {{.}}</p>{{end}}{{with .Started}}<p>Início efetivo · {{.}}</p>{{end}}{{with .Finished}}<p>Conclusão efetiva · {{.}}</p>{{end}}{{with .Proof}}<p>Evidência · {{.}}</p>{{end}}{{end}}</section>{{end}}
{{range .Referrals}}<section><h2>Encaminhamento obrigatório · {{.Scope}}</h2><p>{{if .Completed}}Concluída{{else}}Pendente{{end}} · prazo {{.Due}}</p></section>{{end}}</html>`))

type planReferral struct {
	Scope, Due string
	Completed  bool
}

func (api demoAPI) planExport(w http.ResponseWriter, r *http.Request) {
	type group struct {
		ID, Title string
		Rows      []executionRow
	}
	var data struct {
		Groups []group
		executionPlanView
		Referrals []planReferral
	}
	err := api.withWorkingCycle(w, r, planRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		data.executionPlanView, err = loadExecutionPlan(r.Context(), tx, ac)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data.Measures, &data.Groups); err != nil {
			return err
		}
		byID := map[string]*group{}
		for i := range data.Groups {
			byID[data.Groups[i].ID] = &data.Groups[i]
		}
		for _, row := range data.Rows {
			g := byID[row.Measure]
			if g != nil {
				g.Rows = append(g.Rows, row)
			}
		}
		return json.Unmarshal(data.Mandatory, &data.Referrals)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	var buf bytes.Buffer
	if err = planExtract.Execute(&buf, data); err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="extrato-plano.html"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}

func (api demoAPI) planAccess(w http.ResponseWriter, r *http.Request) {
	in, ok := readPlanAccess(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return savePlanAccess(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
