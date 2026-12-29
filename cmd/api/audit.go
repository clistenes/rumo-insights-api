package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const auditScopeSQL = accessSQL + `, scopes AS (
    SELECT o.id,o.name,CASE WHEN EXISTS(SELECT FROM grants WHERE organization_id=o.id AND role_code='client_admin') THEN 'company'
        WHEN o.id IN (` + partnerManagers + `) THEN 'portfolio' ELSE 'commercial' END AS access
    FROM rumo.organizations o WHERE o.archived_at IS NULL AND (
        (o.kind='client' AND EXISTS(SELECT FROM grants WHERE organization_id=o.id AND role_code='client_admin')) OR
        o.id IN (` + partnerManagers + `) OR (o.kind='client' AND (EXISTS(SELECT FROM administrator) OR ` + commercialActor + `)
            AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=o.id AND p.revoked_at IS NULL)))
        AND EXISTS(SELECT FROM rumo.company_menu(o.id,` + publishedMenu + `) WHERE code='auditoria' AND available)
)`

func (api accountDesk) auditScopes(w http.ResponseWriter, r *http.Request) {
	var value json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), auditScopeSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'name',name,'access',access) ORDER BY name,id),'[]') FROM scopes WHERE ($3 OR rumo.organization_in_issuer(id,$2) AND (access='commercial' OR rumo.contract_access(id) IN ('active','warning','read_only','export')))`, actor, api.issuer, api.demo).Scan(&value)
	})
	writeOne(w, 200, value, err)
}

type auditRecord struct {
	Key      string          `json:"key"`
	At       string          `json:"at"`
	Actor    string          `json:"actor"`
	Action   string          `json:"action"`
	Type     string          `json:"type"`
	Resource string          `json:"resource"`
	Previous json.RawMessage `json:"previous"`
	Current  json.RawMessage `json:"current"`
	Reason   string          `json:"reason"`
}

var auditQuery = `, events AS (
    SELECT e.event_key AS key,to_char(e.occurred_at AT TIME ZONE 'America/Fortaleza','YYYY-MM-DD HH24:MI:SS') AS at,
        COALESCE(p.name,CASE WHEN e.action LIKE 'document.%' THEN 'Acesso documental externo' ELSE 'Sistema' END) AS actor,
        e.action,e.resource_type AS type,COALESCE(e.resource,'') AS resource,e.previous_value AS previous,e.current_value AS current,
        COALESCE(e.reason,'') AS reason,e.occurred_at
    FROM rumo.audit_timeline e JOIN scopes s ON s.id=e.organization_id
    LEFT JOIN rumo.accounts a ON a.id=e.actor_id LEFT JOIN rumo.people p ON p.id=a.person_id
    WHERE e.organization_id=$2 AND ($8 OR a.identity_issuer=$7 OR e.actor_id IS NULL AND
        ((e.action IN ('organization.created','account.created','access.granted','access.revoked','credential.granted','credential.revoked') AND EXISTS(
            SELECT FROM rumo.audit_events item WHERE 'account-'||item.id=e.event_key AND item.organization_id=e.organization_id
                AND item.details->>'source'='create-first-admin.sh' AND item.details->>'issuer'=$7))
        OR (e.resource_type='notification' AND EXISTS(SELECT FROM rumo.notice_events n WHERE n.id::text=e.resource AND n.issuer=$7))
        OR (e.resource_type='journey_mail' AND EXISTS(SELECT FROM rumo.journey_mail_requests j JOIN rumo.accounts a ON a.id=j.actor_id
              WHERE j.id::text=e.resource AND j.organization_id=e.organization_id AND a.identity_issuer=$7))
        OR (e.resource_type='cycle' AND (EXISTS(SELECT FROM rumo.cycles c WHERE c.id::text=e.resource AND ` + nativeCycleInIssuer("$7") + `)
            OR EXISTS(SELECT FROM rumo.cycle_events ce JOIN rumo.document_invitations inv ON inv.id::text=ce.details->>'invite'
                WHERE ce.organization_id=e.organization_id AND 'cycle-'||ce.id=e.event_key AND inv.issuer=$7))))) AND (s.access='company' OR s.access='portfolio' AND e.resource_type='portfolio_assignment'
        OR s.access='commercial' AND e.resource_type IN ('organization','contract','portfolio_assignment'))
        AND ($3='' OR strpos(rumo.directory_search_key(COALESCE(p.name,CASE WHEN e.action LIKE 'document.%' THEN 'Acesso documental externo' ELSE 'Sistema' END)),rumo.directory_search_key($3))>0 OR e.actor_id::text=$3)
        AND ($4::date IS NULL OR e.occurred_at >= ($4::date::timestamp AT TIME ZONE 'America/Fortaleza'))
        AND ($5::date IS NULL OR e.occurred_at < (($5::date+1)::timestamp AT TIME ZONE 'America/Fortaleza'))
        AND ($6='' OR strpos(rumo.directory_search_key(e.action),rumo.directory_search_key($6))>0)
)`

func (api accountDesk) auditTimeline(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var from, through *time.Time
	for key, target := range map[string]**time.Time{"from": &from, "through": &through} {
		if raw := q.Get(key); raw != "" {
			d, err := time.Parse(time.DateOnly, raw)
			if err != nil {
				http.Error(w, "Data inválida.", 400)
				return
			}
			*target = &d
		}
	}
	page := 1
	if raw := q.Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 100000 {
			http.Error(w, "Página inválida.", 400)
			return
		}
	}
	actorFilter, action := strings.TrimSpace(q.Get("actor")), strings.TrimSpace(q.Get("action"))
	if len(actorFilter) > 300 || len(action) > 120 || strings.ContainsRune(actorFilter+action, 0) || from != nil && through != nil && from.After(*through) {
		http.Error(w, "Confira a pessoa, a ação e o intervalo.", 400)
		return
	}
	format := chi.URLParam(r, "format")
	if format != "" && format != "csv" && format != "pdf" {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var view json.RawMessage
	var file []byte
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var orgName string
		if err := tx.QueryRow(ctx, auditScopeSQL+` SELECT name FROM scopes WHERE id=$2 AND ($3 OR access='commercial' OR rumo.contract_access(id) IN ('active','warning','read_only','export'))`, actor, org, api.demo).Scan(&orgName); err != nil {
			return err
		}
		args := []any{actor, org, actorFilter, from, through, action, api.issuer, api.demo}
		if format == "" {
			args = append(args, (page-1)*25)
			return tx.QueryRow(ctx, auditScopeSQL+auditQuery+` SELECT jsonb_build_object('total',(SELECT count(*) FROM events),'items',COALESCE((
                SELECT jsonb_agg(to_jsonb(v)-'occurred_at' ORDER BY occurred_at DESC,key DESC)
                FROM (SELECT * FROM events ORDER BY occurred_at DESC,key DESC LIMIT 25 OFFSET $9) v),'[]'))`, args...).Scan(&view)
		}
		rows, err := tx.Query(ctx, auditScopeSQL+auditQuery+` SELECT key,at,actor,action,type,resource,previous,current,reason FROM events ORDER BY occurred_at DESC,key DESC`, args...)
		if err != nil {
			return err
		}
		events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[auditRecord])
		if err != nil {
			return err
		}
		file, err = renderAudit(orgName, events, format)
		return err
	})
	if err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if format == "" {
		writeOne(w, 200, view, nil)
		return
	}
	mime := "application/pdf"
	if format == "csv" {
		mime = "text/csv; charset=utf-8"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="trilha-auditoria.`+format+`"`)
	_, _ = w.Write(file)
}

func auditValue(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func renderAudit(org string, events []auditRecord, format string) ([]byte, error) {
	var buf bytes.Buffer
	if format == "csv" {
		writer := csv.NewWriter(&buf)
		if err := writer.Write([]string{"Empresa", "Data e hora (Fortaleza)", "Pessoa", "Ação", "Tipo", "Recurso", "Anterior", "Novo", "Motivo", "Evento"}); err != nil {
			return nil, err
		}
		for _, e := range events {
			fields := []string{org, e.At, e.Actor, e.Action, e.Type, e.Resource, auditValue(e.Previous), auditValue(e.Current), e.Reason, e.Key}
			for i := range fields {
				fields[i] = spreadsheetCell(fields[i])
			}
			if err := writer.Write(fields); err != nil {
				return nil, err
			}
		}
		writer.Flush()
		return buf.Bytes(), writer.Error()
	}
	var d summaryPDF
	if err := d.start("Trilha de auditoria"); err != nil {
		return nil, err
	}
	if err := d.paragraph(org, "bold", 18, 4); err != nil {
		return nil, err
	}
	if err := d.paragraph(fmt.Sprintf("%d eventos · horário de Fortaleza", len(events)), "regular", 11, 6); err != nil {
		return nil, err
	}
	for _, e := range events {
		if err := d.paragraph(e.At+" · "+e.Actor+" · "+e.Action, "bold", 11, 2); err != nil {
			return nil, err
		}
		fields := []string{e.Type + " · " + e.Resource + " · " + e.Key}
		if v := auditValue(e.Previous); v != "" {
			fields = append(fields, "Anterior · "+v)
		}
		if v := auditValue(e.Current); v != "" {
			fields = append(fields, "Novo · "+v)
		}
		if e.Reason != "" {
			fields = append(fields, "Motivo · "+e.Reason)
		}
		for _, s := range fields {
			if err := d.paragraph(s, "regular", 10, 2); err != nil {
				return nil, err
			}
		}
		d.y += 5
	}
	_, err := d.pdf.WriteTo(&buf)
	return buf.Bytes(), err
}
