//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualPartner(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, cycle, path string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie, hazard string, fields map[string]string) {
	t.Helper()
	ctx := t.Context()
	var partner, assignment, other string
	if err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.organizations(kind,name) VALUES('partner','Consultoria de aceite') RETURNING id)
        INSERT INTO rumo.portfolio_assignments(partner_id,client_id,white_label) SELECT id,$1,true FROM p RETURNING partner_id,id,gen_random_uuid()`, org).Scan(&partner, &assignment, &other); err != nil {
		t.Fatal(err)
	}
	login := func(role string) (string, *http.Cookie) {
		subject := loginRandom()
		var id string
		if err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,$3) RETURNING id),
            a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$4 FROM p RETURNING id)
            INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,$3 FROM a RETURNING account_id`, partner, issuer, role, subject).Scan(&id); err != nil {
			t.Fatal(err)
		}
		signIn(subject, false, 401)
		return id, signIn(subject, true, 303)
	}
	_, manager := login("partner_admin")
	id, staff := login("partner_consultant")
	help := "/auth/organizations/" + org + "/help"
	var operational, technical string
	if err := db.QueryRow(ctx, `WITH articles AS (INSERT INTO rumo.help_articles(id,created_by)
            VALUES(gen_random_uuid(),$1),(gen_random_uuid(),$1) RETURNING id),
        material AS (SELECT id,row_number() OVER (ORDER BY id) AS n FROM articles),
        terms AS (SELECT t.plan_id FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms t ON t.contract_id=c.id WHERE c.organization_id=$2),
        published AS (INSERT INTO rumo.help_revisions(article_id,revision,state,category,plan_id,module_code,audience,partner_id,content,author_id)
            SELECT id,1,'published',CASE WHEN n=1 THEN 'operational' ELSE 'technical' END,
                CASE WHEN n=2 THEN terms.plan_id END,'ciclo','all',$3,'{"title":"Material da carteira"}',$1 FROM material,terms
            RETURNING article_id,category)
        SELECT (SELECT article_id FROM published WHERE category='operational'),(SELECT article_id FROM published WHERE category='technical')`, id, org, partner).Scan(&operational, &technical); err != nil {
		t.Fatal(err)
	}
	checkHelp := func(who *http.Cookie, allowTechnical bool) {
		t.Helper()
		body := call("GET", help, who, nil, 200)
		if !strings.Contains(body, operational) || strings.Contains(body, technical) != allowTechnical {
			t.Fatal("tutoriais divergentes da permissão na carteira")
		}
	}
	checkHelp(manager, false)
	call("GET", help, staff, nil, 404)
	portfolio := "/auth/partner/portfolio"
	assigned := "/auth/partner/clients"
	list := "/auth/organizations/" + org + "/assessments"
	if !strings.Contains(call("GET", portfolio, manager, nil, 200), assignment) {
		t.Fatal("vínculo da parceira ausente")
	}
	call("GET", portfolio, staff, nil, 404)
	call("GET", portfolio, owner, nil, 404)
	if strings.Contains(call("GET", assigned, staff, nil, 200), org) {
		t.Fatal("consultor encontrou cliente não atribuída")
	}
	call("GET", path, manager, nil, 404)
	create := map[string]any{"id": other, "partner": partner, "name": "Outra cliente fictícia", "whiteLabel": false}
	first := call("POST", portfolio, manager, create, 201)
	if call("POST", portfolio, manager, create, 201) != first {
		t.Fatal("retentativa duplicou a empresa")
	}
	call("POST", portfolio, staff, create, 404)
	seat := func(mode string, rev int) {
		call("POST", portfolio+"/"+assignment, manager, map[string]any{"account": id, "mode": mode, "revision": rev, "reason": "Ajuste de teste"}, 204)
	}
	if strings.Contains(call("GET", "/auth/directory?q="+org, staff, nil, 200), org) {
		t.Fatal("empresa de marca própria visível sem atribuição")
	}
	seat("directory", 0)
	checkHelp(staff, false)
	card := call("GET", "/auth/directory?q="+org, staff, nil, 200)
	if !strings.Contains(card, org) || strings.Contains(card, `"completed":14`) {
		t.Fatal("projeção cadastral incorreta")
	}
	if !strings.Contains(call("GET", assigned, staff, nil, 200), org) {
		t.Fatal("cadastro atribuído ausente")
	}
	call("GET", list, staff, nil, 404)
	call("GET", path, staff, nil, 404)
	seat("read", 1)
	opinions := strings.TrimSuffix(path, "/assessment") + "/plan-opinions"
	call("GET", opinions, staff, nil, 404)
	checkHelp(staff, true)
	if !strings.Contains(call("GET", list, staff, nil, 200), cycle) {
		t.Fatal("ciclo atribuído ausente")
	}
	var v assessmentView
	if err := json.Unmarshal([]byte(call("GET", path, staff, nil, 200)), &v); err != nil || len(v.Scopes) != 0 || v.PartnerEditor {
		t.Fatal("leitura técnica mostrou matriz retida")
	}
	entry := map[string]any{"sector": "", "hazard": hazard, "revision": 1, "fields": fields}
	call("POST", path+"/inventory", staff, entry, 404)
	call("GET", strings.Replace(path, org, other, 1), staff, nil, 404)
	requests := "/auth/organizations/" + org + "/cycle-requests"
	call("GET", requests, staff, nil, 404)
	seat("edit", 2)
	t.Run("parecer_plano", func(t *testing.T) { exercisePlanOpinions(t, db, call, "/auth/organizations/"+org, cycle, owner, staff) })
	checkHelp(staff, true)
	form := map[string]any{"id": other, "assignment": assignment}
	call("POST", requests, staff, form, 202)
	call("POST", requests, staff, form, 202)
	call("POST", requests+"/"+other+"/withdraw", manager, nil, 204)
	if !strings.Contains(call("GET", requests, owner, nil, 200), "withdrawn") {
		t.Fatal("retirada do pedido da carteira ausente")
	}

	err := json.Unmarshal([]byte(call("GET", path, staff, nil, 200)), &v)
	if err != nil || !v.PartnerEditor || len(v.Scopes) == 0 || len(v.Scopes[0].Risks) == 0 || len(v.Scopes[0].Indicators) > 0 {
		t.Fatal("escopo técnico da edição incorreto")
	}
	call("POST", path+"/inventory", staff, entry, 204)
	call("POST", path+"/release", staff, map[string]any{"kind": "risk_matrix", "release": true}, 404)
	call("GET", path+"/listening/fieldwork", staff, nil, 404)
	call("GET", strings.TrimSuffix(path, "/assessment")+"/reports", staff, nil, 404)
	seat("revoked", 3)
	call("GET", opinions, staff, nil, 404)
	call("GET", help, staff, nil, 404)
	if strings.Contains(call("GET", "/auth/directory?q="+org, staff, nil, 200), org) {
		t.Fatal("a revogação manteve a empresa no diretório")
	}
	call("GET", requests, staff, nil, 404)
	if strings.Contains(call("GET", assigned, staff, nil, 200), org) {
		t.Fatal("cadastro revogado continua atribuído")
	}
	call("GET", path, staff, nil, 404)
	call("GET", path+"/export/tecnico", staff, nil, 404)
	seat("read", 4)
	t.Run("transferencia_com_autorizacao", func(t *testing.T) {
		exerciseIndividualTransfer(t, db, call, issuer, org, assignment, path, owner, manager, staff, signIn)
	})
}
