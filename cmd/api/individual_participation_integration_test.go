//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseParticipation(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	subject := loginRandom()
	var monitor, cycle string
	if err := db.QueryRow(t.Context(), `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'RH do aceite') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'client_monitor' FROM a RETURNING account_id`, org, issuer, subject).Scan(&monitor); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(t.Context(), `INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,matrix_size,status,eligible_count,opened_at,response_deadline_at,scope_snapshot)
        SELECT $1,id,'Participação com RH',4,'open',10,now(),now()+interval '7 days','{"eligible":10,"sectors":[]}' FROM rumo.instrument_versions ORDER BY id LIMIT 1 RETURNING id`, org).Scan(&cycle); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO rumo_survey.submissions(organization_id,cycle_id,submission_key,closed_answers,scoring_eligible)
        SELECT $1,$2,gen_random_uuid(),'{"teste":"conteúdo privado fictício"}',i<4 FROM generate_series(1,4) i`, org, cycle); err != nil {
		t.Fatal(err)
	}
	session := signIn(subject, false, 303)
	base := "/auth/organizations/" + org
	list := base + "/participation"
	detail := list + "/" + cycle
	call := func(method, path, body string, c *http.Cookie, want int) string {
		t.Helper()
		w := individualRequest(router, method, path, front, body, c)
		if w.Code != want {
			t.Fatalf("%s %s: %d, esperava %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	if strings.Contains(call("GET", list, "", session, 200), cycle) {
		t.Fatal("RH encontrou ciclo sem designação")
	}
	call("GET", detail, "", session, 404)
	call("GET", detail+"/monitors", "", session, 404)
	if !strings.Contains(call("GET", detail+"/monitors", "", owner, 200), monitor) {
		t.Fatal("conta não apareceu na lista da empresa")
	}
	grant := `{"accountId":"` + monitor + `","revoke":false}`
	call("POST", detail+"/monitors", grant, owner, 204)
	if !strings.Contains(call("GET", list, "", session, 200), cycle) {
		t.Fatal("ciclo designado não aparece para o RH")
	}
	raw := call("GET", detail, "", session, 200)
	var v participationDashboard
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v.Company.Completed != 4 || v.Company.Percent == nil || *v.Company.Percent != 40 || len(v.Dates) != 0 || !v.ProtectedDates {
		t.Fatal("projeção de adesão divergente", err)
	}
	csv := call("GET", detail+"/export", "", session, 200)
	if strings.Contains(raw, "conteúdo privado") || strings.Contains(csv, "conteúdo privado") || strings.Contains(csv, ",Dia,") || !strings.Contains(csv, ",4,10,40.00") {
		t.Fatal("CSV de adesão divergente da projeção")
	}
	call("GET", base+"/dashboard/"+cycle, "", session, 404)
	call("POST", detail+"/monitors", strings.Replace(grant, "false", "true", 1), owner, 204)
	call("GET", detail, "", session, 404)
	call("GET", detail+"/export", "", session, 404)
}
