package main

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strconv"
	"strings"
)

const visibleOrganization = `
	o.archived_at IS NULL AND (
		(EXISTS (SELECT 1 FROM administrator) AND NOT EXISTS (
			SELECT 1 FROM rumo.portfolio_assignments pa
			WHERE pa.client_id = o.id AND pa.white_label AND pa.revoked_at IS NULL
		))
		OR (o.kind = 'client' AND EXISTS (
			SELECT 1 FROM grants g WHERE g.organization_id = o.id AND g.role_code IN ('client_admin', 'client_monitor','cycle_reviewer','journey_member','plan_member')
		))
		OR (o.kind='client' AND EXISTS (SELECT FROM partner_scope s WHERE s.client_id=o.id))
	)
`

const privatePortfolioClient = `EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.client_id=o.id AND a.revoked_at IS NULL AND a.white_label)`
const directoryVisible = `(` + visibleOrganization + ` OR (o.archived_at IS NULL AND NOT ` + privatePortfolioClient + `
    AND ((` + commercialActor + ` AND o.kind IN ('client','partner')) OR (o.kind='client' AND EXISTS(SELECT FROM grants g
        WHERE g.organization_id=o.id AND g.role_code IN ('support_directory','method_directory'))))))`

func (api accountDesk) directory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	kind := q.Get("kind")
	state := q.Get("state")
	sort := q.Get("sort")
	page, size := 1, 20
	var err error
	if value := q.Get("page"); value != "" {
		page, err = strconv.Atoi(value)
	}
	if err == nil && q.Get("size") != "" {
		size, err = strconv.Atoi(q.Get("size"))
	}
	if err != nil || page < 1 || page > 100000 || size < 1 || size > 100 || len(query) > 240 || strings.ContainsRune(query, 0) ||
		kind != "" && kind != "direct" && kind != "partner" || state != "" && state != "none" && state != "draft" && state != "open" && state != "expired" && state != "suspended" && state != "scheduled" && state != "closed" ||
		sort != "" && sort != "name" && sort != "name_desc" && sort != "recent" {
		http.Error(w, "Confira os filtros, a ordenação e a página da carteira.", 400)
		return
	}
	var result json.RawMessage
	err = api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, managers AS (
        SELECT (EXISTS(SELECT FROM administrator) OR `+commercialActor+`) AS commercial
    ), visible AS MATERIALIZED (
        SELECT o.id,o.name,o.document_number,EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.client_id=o.id AND a.revoked_at IS NULL) AS partner
        FROM rumo.organizations o WHERE o.kind='client' AND ($9 OR rumo.organization_in_issuer(o.id,$8)) AND ((SELECT commercial FROM managers) OR rumo.contract_access(o.id) NOT IN ('signed_only','expired')) AND `+directoryVisible+`
    ), scoped AS (
        SELECT v.*,EXISTS(SELECT FROM grants WHERE organization_id=v.id AND role_code='client_admin') AS owner,
          EXISTS(SELECT FROM grants WHERE organization_id=v.id AND role_code='cycle_reviewer') AS reviewer,
          EXISTS(SELECT FROM grants WHERE organization_id=v.id AND role_code='client_monitor') AS monitor,
          EXISTS(SELECT FROM partner_scope WHERE client_id=v.id AND access_mode IN ('read','edit')) AS consultant,
          (SELECT commercial FROM managers) AND NOT v.partner AS direct_commercial,
          EXISTS(SELECT FROM administrator) AND NOT v.partner AS direct_admin
        FROM visible v
    ), cards AS (
        SELECT s.*,COALESCE(c.status,'none') AS cycle_status,CASE WHEN s.partner AND (SELECT commercial FROM managers) AND NOT (s.owner OR s.consultant OR s.reviewer) THEN NULL ELSE c.created_at END AS last_cycle,
            CASE WHEN s.owner OR s.direct_commercial THEN term.label END AS plan,
            CASE WHEN s.owner OR s.direct_commercial THEN COALESCE(term.subscription,false) END AS subscription,
            CASE WHEN s.owner OR s.direct_admin OR s.reviewer OR s.consultant OR s.monitor THEN (
                SELECT count(*) FROM rumo_survey.submissions t JOIN rumo.cycles cycle ON cycle.id=t.cycle_id
                WHERE cycle.organization_id=s.id AND cycle.mode='official' AND ($9 OR EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=cycle.instrument_version_id AND e.issuer=$8)) AND (s.owner OR s.direct_admin OR s.consultant OR
                    s.reviewer AND cycle.status='closed' OR s.monitor AND EXISTS(SELECT FROM rumo.cycle_monitors m
                        WHERE m.cycle_id=cycle.id AND m.account_id=$1 AND m.revoked_at IS NULL))) END AS completed
        FROM scoped s
        LEFT JOIN LATERAL (SELECT CASE WHEN cy.status='open' AND cy.response_deadline_at<=statement_timestamp() THEN 'expired' ELSE cy.status END AS status,cy.created_at
            FROM rumo.cycles cy WHERE cy.organization_id=s.id AND cy.mode='official' AND ($9 OR EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=cy.instrument_version_id AND e.issuer=$8)) AND (
                s.owner OR s.consultant OR (SELECT commercial FROM managers) OR
                EXISTS(SELECT FROM grants g WHERE g.organization_id=s.id AND g.role_code IN ('support_directory','method_directory')) OR
                EXISTS(SELECT FROM partner_scope WHERE client_id=s.id) OR (s.reviewer AND cy.status='closed') OR
                (s.monitor AND EXISTS(SELECT FROM rumo.cycle_monitors m WHERE m.cycle_id=cy.id AND m.account_id=$1 AND m.revoked_at IS NULL)))
            ORDER BY cy.created_at DESC,cy.id DESC LIMIT 1)c ON true
        LEFT JOIN LATERAL (SELECT p.label,c.basis='headcount' AS subscription FROM rumo.capacity_contracts c
            JOIN rumo.current_capacity_terms t ON t.contract_id=c.id JOIN rumo.commercial_plans p ON p.id=t.plan_id
            WHERE c.organization_id=s.id AND `+commercialDay+` BETWEEN t.starts_on AND t.ends_on LIMIT 1)term ON true
    ), filtered AS MATERIALIZED (
        SELECT * FROM cards WHERE
            ($2='' OR strpos(rumo.directory_search_key(name),rumo.directory_search_key($2))>0 OR
                strpos(id::text,lower($2))>0 OR (regexp_replace(upper($2),'[ ./-]','','g') ~ '^[A-Z0-9]+$'
                 AND strpos(regexp_replace(upper(COALESCE(document_number,'')),'[ ./-]','','g'),regexp_replace(upper($2),'[ ./-]','','g'))>0))
            AND ($3='' OR partner=($3='partner')) AND ($4='' OR cycle_status=$4)
    ), numbered AS (
        SELECT f.*,row_number() OVER(ORDER BY CASE WHEN $5='recent' THEN last_cycle END DESC NULLS LAST,
            CASE WHEN $5='name_desc' THEN rumo.directory_search_key(name) END DESC,rumo.directory_search_key(name),id) AS n
        FROM filtered f
    ), anonymous AS (
        SELECT CASE WHEN (SELECT commercial FROM managers) AND $2='' AND $3 IN ('','partner') AND $4='' THEN
            (SELECT count(*) FROM rumo.organizations o WHERE o.kind='client' AND o.archived_at IS NULL AND ($9 OR rumo.organization_in_issuer(o.id,$8)) AND `+privatePortfolioClient+`
                AND NOT EXISTS(SELECT FROM visible v WHERE v.id=o.id)) ELSE 0 END AS total
    )
    SELECT jsonb_build_object('total',count(*),'companies',count(*)+(SELECT total FROM anonymous),'protected',(SELECT total FROM anonymous),
        'partners',count(*) FILTER(WHERE partner)+(SELECT total FROM anonymous),
        'activeSubscriptions',CASE WHEN (SELECT commercial FROM managers) OR bool_or(owner) THEN count(*) FILTER(WHERE subscription) END,
        'completed',sum(completed),'items',COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',id,'name',name,'document',document_number,
        'kind',CASE WHEN partner THEN 'partner' ELSE 'direct' END,'state',cycle_status,'plan',plan,'completed',completed,'latest',last_cycle))
            ORDER BY n) FILTER(WHERE n>$6 AND n<=$7),'[]')) FROM numbered`, actor, query, kind, state, sort, (page-1)*size, page*size, api.issuer, api.demo).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) directoryRoutes(r chi.Router) {
	r.Get("/audit/scopes", api.auditScopes)
	r.Get("/organizations/{id}/audit", api.auditTimeline)
	r.Get("/organizations/{id}/audit/export/{format}", api.auditTimeline)
	r.Get("/directory", api.directory)
}
