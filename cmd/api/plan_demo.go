//go:build rumo_demo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const planSummaryJSON = `jsonb_build_object('measures',ps.measures,'executions',ps.executions,'completed',ps.completed,'overdue',ps.overdue,'pendingProof',ps.pending_proof)`

type planSummary struct {
	Measures     int `json:"measures"`
	Executions   int `json:"executions"`
	Completed    int `json:"completed"`
	Overdue      int `json:"overdue"`
	PendingProof int `json:"pendingProof"`
}
type executionRow struct {
	ID       string   `json:"id"`
	Measure  string   `json:"measure"`
	Title    string   `json:"title"`
	Sector   string   `json:"sector"`
	Scope    string   `json:"scope"`
	Revision int      `json:"revision"`
	Status   string   `json:"status"`
	Planned  string   `json:"planned"`
	Due      string   `json:"due"`
	Started  string   `json:"started"`
	Finished string   `json:"finished"`
	Accounts []string `json:"accounts"`
	Names    []string `json:"names"`
	Proof    string   `json:"proof"`
	Author   string   `json:"author"`
	Mine     bool     `json:"mine"`
	Overdue  bool     `json:"overdue"`
}

type executionPlanView struct {
	PartnerReadOnly bool            `json:"partnerReadOnly,omitempty"`
	PartnerEditor   bool            `json:"partnerEditor,omitempty"`
	Cycle           string          `json:"cycle"`
	Summary         planSummary     `json:"summary"`
	Rows            []executionRow  `json:"rows"`
	Mandatory       json.RawMessage `json:"mandatory"`
	Measures        json.RawMessage `json:"measures"`
	Sectors         json.RawMessage `json:"sectors"`
	Candidates      json.RawMessage `json:"candidates"`
	Members         json.RawMessage `json:"members"`
	Mode            string          `json:"mode"`
	Revision        int             `json:"revision"`
	Admin           bool            `json:"admin"`
}

const planCandidates = `SELECT DISTINCT a.id,p.name FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id WHERE g.organization_id=$1 AND p.organization_id=$1 AND g.role_code IN ('plan_member','client_admin')
    AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp()) AND a.disabled_at IS NULL AND p.archived_at IS NULL`

func loadExecutionPlan(ctx context.Context, tx pgx.Tx, ac assessmentAccess) (executionPlanView, error) {
	v := executionPlanView{Admin: ac.planAdmin, PartnerReadOnly: ac.partnerRead && !ac.planAdmin && !ac.client, PartnerEditor: ac.partnerEdit && !ac.client}
	err := tx.QueryRow(ctx, `WITH candidates AS (`+planCandidates+`) SELECT c.name,`+planSummaryJSON+`,
        COALESCE(s.mode,'restricted'),COALESCE(s.revision,0),
        COALESCE((SELECT jsonb_agg(jsonb_build_object('id',l.measure_id,'title',d.title,'decision',d.decision) ORDER BY d.title,l.measure_id)
            FROM rumo.prevention_cycle_measures l JOIN LATERAL (SELECT title,decision FROM rumo.prevention_decisions WHERE organization_id=$1
            AND measure_id=l.measure_id ORDER BY revision DESC LIMIT 1) d ON true WHERE l.organization_id=$1 AND l.cycle_id=$2),'[]'),
        CASE WHEN $3 THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('id',s.id,'name',s.name) ORDER BY s.name,s.id)
            FROM rumo.sectors s WHERE s.organization_id=$1 AND s.archived_at IS NULL AND
            (NOT EXISTS(SELECT FROM rumo.cycle_sectors cs WHERE cs.cycle_id=$2) OR EXISTS(SELECT FROM rumo.cycle_sectors cs WHERE cs.cycle_id=$2 AND cs.sector_id=s.id))),'[]') ELSE '[]' END,
        CASE WHEN $3 THEN COALESCE((SELECT jsonb_agg(to_jsonb(candidates) ORDER BY name,id) FROM candidates),'[]') ELSE '[]' END,
        CASE WHEN $3 THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('id',account_id,'admin',administer) ORDER BY account_id)
            FROM rumo.plan_members WHERE cycle_id=$2),'[]') ELSE '[]' END,
        COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'scope',scope_name,'due',due_at,'completed',completed_at IS NOT NULL) ORDER BY due_at,id)
            FROM rumo.report_actions WHERE organization_id=$1 AND cycle_id=$2),'[]')
        FROM rumo.cycles c JOIN rumo.plan_summaries ps ON ps.cycle_id=c.id LEFT JOIN rumo.plan_settings s ON s.cycle_id=c.id
        WHERE c.organization_id=$1 AND c.id=$2`, ac.org, ac.cycle, ac.planAdmin).Scan(&v.Cycle, &v.Summary, &v.Mode, &v.Revision, &v.Measures, &v.Sectors, &v.Candidates, &v.Members, &v.Mandatory)
	if err != nil {
		return v, err
	}
	rows, err := tx.Query(ctx, `SELECT e.id::text,e.measure_id::text,d.title,COALESCE(e.sector_id::text,''),e.scope_name,u.revision,u.status,
        COALESCE(u.planned_start::text,''),u.due_date::text,COALESCE(u.actual_start::text,''),COALESCE(u.actual_finish::text,''),
        u.responsible_ids::text[],ARRAY(SELECT p.name FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id
            WHERE a.id=ANY(u.responsible_ids) ORDER BY p.name,a.id),CASE WHEN $4 OR $3=ANY(u.responsible_ids) OR EXISTS(SELECT FROM rumo.plan_settings WHERE cycle_id=$2 AND mode='general')
        THEN COALESCE(u.proof_name,'') ELSE '' END,author.name,$3=ANY(u.responsible_ids),
        u.status<>'completed' AND u.due_date<(statement_timestamp() AT TIME ZONE 'America/Fortaleza')::date
        FROM rumo.prevention_cycle_executions l JOIN rumo.prevention_executions e ON (e.organization_id,e.measure_id,e.id)=(l.organization_id,l.measure_id,l.execution_id)
        JOIN rumo.current_executions u ON (u.organization_id,u.measure_id,u.execution_id)=(l.organization_id,l.measure_id,l.execution_id)
        JOIN rumo.accounts aa ON aa.id=u.author_id JOIN rumo.people author ON author.id=aa.person_id
        JOIN LATERAL (SELECT title FROM rumo.prevention_decisions WHERE organization_id=l.organization_id AND measure_id=l.measure_id ORDER BY revision DESC LIMIT 1) d ON true
        WHERE l.organization_id=$1 AND l.cycle_id=$2 ORDER BY d.title,e.scope_name,e.id`, ac.org, ac.cycle, ac.actor, ac.planAdmin)
	if err != nil {
		return v, err
	}
	v.Rows, err = pgx.CollectRows(rows, pgx.RowToStructByPos[executionRow])
	return v, err
}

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
	var in struct {
		Mode     string
		Revision int
		Members  []struct {
			ID    pgtype.UUID
			Admin bool
		}
	}
	if !readJSON(w, r, &in) {
		return
	}
	if (in.Mode != "general" && in.Mode != "restricted") || len(in.Members) > 100 {
		http.Error(w, "Revise o modo e os acessos.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, planAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var rev int
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM rumo.plan_settings WHERE cycle_id=$1),0)`, ac.cycle).Scan(&rev)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("Os acessos do projeto mudaram.")
		}
		var old json.RawMessage
		err = tx.QueryRow(ctx, `SELECT jsonb_build_object('mode',COALESCE((SELECT mode FROM rumo.plan_settings WHERE cycle_id=$1),'restricted'),
            'members',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',account_id,'admin',administer)) FROM rumo.plan_members WHERE cycle_id=$1),'[]'))`, ac.cycle).Scan(&old)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM rumo.plan_members WHERE cycle_id=$1`, ac.cycle)
		if err != nil {
			return err
		}
		seen := map[pgtype.UUID]bool{}
		for _, m := range in.Members {
			if seen[m.ID] {
				return cycleError("Conta repetida no projeto.")
			}
			seen[m.ID] = true
			tag, err := tx.Exec(ctx, `WITH candidates AS (`+planCandidates+`) INSERT INTO rumo.plan_members(organization_id,cycle_id,account_id,administer)
                SELECT $1,$2,id,$4 FROM candidates WHERE id=$3`, ac.org, ac.cycle, m.ID, m.Admin)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.plan_settings(organization_id,cycle_id,mode,revision) VALUES($1,$2,$3,$4)
            ON CONFLICT(cycle_id) DO UPDATE SET mode=excluded.mode,revision=excluded.revision`, ac.org, ac.cycle, in.Mode, rev+1)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "plan.access_changed", map[string]any{"previous": old, "mode": in.Mode, "members": in.Members})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
