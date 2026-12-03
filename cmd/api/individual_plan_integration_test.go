//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualPlan(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org, cycle, ownerID string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	subject := loginRandom()
	var member, measure, execution string
	err := db.QueryRow(t.Context(), `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Integrante do plano') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'plan_member' FROM a RETURNING account_id,gen_random_uuid(),gen_random_uuid()`,
		org, issuer, subject).Scan(&member, &measure, &execution)
	if err != nil {
		t.Fatal(err)
	}
	session := signIn(subject, false, 303)
	list := "/auth/organizations/" + org + "/plans"
	project := list + "/" + cycle
	call := func(method, path string, body any, c *http.Cookie, want int) string {
		t.Helper()
		data := ""
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			data = string(b)
		}
		w := individualRequest(router, method, path, front, data, c)
		if w.Code != want {
			t.Fatalf("%s %s: %d, esperava %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	if strings.Contains(call("GET", list, nil, session, 200), cycle) {
		t.Fatal("projeto visível antes da concessão")
	}
	call("GET", project, nil, session, 404)
	call("POST", project+"/prevention/decisions", map[string]any{"id": measure, "decision": "create", "title": "Passagem de turno de teste"}, owner, 204)
	row := map[string]any{"id": execution, "measure": measure, "status": "planned", "due": "2027-03-01", "accounts": []string{ownerID}, "revision": 0}
	call("POST", project+"/executions", row, owner, 204)
	grant := func(mode string, rev int, admin, remove bool) {
		t.Helper()
		members := []map[string]any{}
		if !remove {
			members = append(members, map[string]any{"id": member, "admin": admin})
		}
		call("POST", project+"/access", map[string]any{"mode": mode, "revision": rev, "members": members}, owner, 204)
	}
	grant("restricted", 0, false, false)
	if !strings.Contains(call("GET", list, nil, session, 200), cycle) {
		t.Fatal("projeto atribuído ausente")
	}
	call("GET", project, nil, session, 200)
	row["revision"] = 1
	row["status"] = "completed"
	row["started"] = "2026-12-02"
	row["finished"] = "2026-12-03"
	row["proof"] = map[string]string{"name": "registro.txt", "data": "QXRh"}
	call("POST", project+"/executions", row, session, 404)
	grant("general", 1, false, false)
	call("POST", project+"/executions", row, session, 409)
	row["confirmOther"] = true
	call("POST", project+"/executions", row, session, 204)
	call("POST", project+"/executions", row, session, 204)
	proof := project + "/executions/" + measure + "/" + execution + "/evidence"
	if call("GET", proof, nil, session, 200) != "Ata" {
		t.Fatal("original da execução divergente")
	}
	var plan executionPlanView
	if err := json.Unmarshal([]byte(call("GET", project, nil, owner, 200)), &plan); err != nil || plan.Summary.Completed != 1 || plan.Summary.Executions != 1 ||
		len(plan.Rows) != 1 || plan.Rows[0].Revision != 2 || plan.Rows[0].Author != "Integrante do plano" || len(plan.Rows[0].Accounts) != 1 || plan.Rows[0].Accounts[0] != ownerID {
		t.Fatal("autoria, responsabilidade ou contagem divergente", err)
	}
	grant("restricted", 2, true, false)
	call("GET", project, nil, session, 401)
	session = signIn(subject, true, 303)
	if err := json.Unmarshal([]byte(call("GET", project, nil, session, 200)), &plan); err != nil || !plan.Admin {
		t.Fatal("administração do projeto ausente após MFA")
	}
	grant("restricted", 3, false, true)
	call("GET", project, nil, session, 404)
	call("GET", proof, nil, session, 404)
}
