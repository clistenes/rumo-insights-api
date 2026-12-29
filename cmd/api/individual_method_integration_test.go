//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseMethods(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front string, client *http.Cookie, signIn func(string, bool, int) *http.Cookie) string {
	t.Helper()
	ctx := t.Context()
	var home, proposal, other string
	if err := db.QueryRow(ctx, `INSERT INTO rumo.organizations(kind,name) VALUES('rumo','Metodologia de teste') RETURNING id,gen_random_uuid(),gen_random_uuid()`).Scan(&home, &proposal, &other); err != nil {
		t.Fatal(err)
	}
	member := func(name, role string) (string, *http.Cookie) {
		t.Helper()
		subject := loginRandom()
		var account string
		err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,$2) RETURNING id),
  a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$3,$4 FROM p RETURNING id)
  INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,$5 FROM a RETURNING account_id`, home, name, issuer, subject, role).Scan(&account)
		if err != nil {
			t.Fatal(err)
		}
		signIn(subject, false, 401)
		return account, signIn(subject, true, 303)
	}
	author, editor := member("Edição de teste", "method_admin")
	peer, reviewer := member("Revisão de teste", "method_reviewer")
	if _, err := db.Exec(ctx, `INSERT INTO rumo.access_grants(account_id,organization_id,role_code) VALUES($1,$2,'method_reviewer')`, author, home); err != nil {
		t.Fatal(err)
	}
	call := func(method, route string, form any, c *http.Cookie, want int) string {
		t.Helper()
		var data string
		if form != nil {
			b, err := json.Marshal(form)
			if err != nil {
				t.Fatal(err)
			}
			data = string(b)
		}
		w := individualRequest(router, method, "/auth/methods"+route, front, data, c)
		if w.Code != want {
			t.Fatalf("catálogo %s: %d esperava %d: %s", route, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	call("GET", "", nil, client, 404)
	call("GET", "", nil, nil, 401)
	q := privateAttachment{Name: "perguntas.json", Data: []byte(`{"items":[{"id":"Q1","text":"A etapa foi combinada?","reference":"Roteiro fictício, 1","options":[{"label":"Sim","score":1},{"label":"Não","score":0}]}]}`)}
	m := privateAttachment{Name: "manual.json", Data: []byte(`{"dimensions":[{"id":"D","name":"Preparação","items":["Q1"],"operation":"sum","decimals":0,"interpretation":"score_only","reference":"Manual fictício, 1"}],"examples":[{"reference":"Caso 1","answers":{"Q1":0},"expected":{"D":{"score":1}}}]}`)}
	form := map[string]any{"id": proposal, "name": "Roteiro fictício", "questionnaire": q, "manual": m}
	call("POST", "", form, editor, 204)
	call("POST", "", form, editor, 204)
	route := "/" + proposal
	if call("GET", route+"/sources/manual", nil, reviewer, 200) != string(m.Data) {
		t.Fatal("manual divergente")
	}
	if _, err := db.Exec(ctx, `INSERT INTO rumo.method_proposals(id,name,author_id) VALUES($1,'Proposta simulada', $2)`, other, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO rumo.method_source_files(proposal_id,kind,name,content,author_id) VALUES($1,'manual','manual.txt',$2,$3)`, other, []byte("Simulação"), author); err != nil {
		t.Fatal(err)
	}
	call("GET", "/"+other+"/sources/manual", nil, reviewer, 404)
	var list struct {
		Proposals []struct {
			ID         string
			Definition declarativeMethod
		}
	}
	if err := json.Unmarshal([]byte(call("GET", "", nil, editor, 200)), &list); err != nil || len(list.Proposals) != 1 || list.Proposals[0].ID != proposal {
		t.Fatal("catálogo fora do emissor")
	}
	change := func(op string, rev int) map[string]any { return map[string]any{"operation": op, "revision": rev} }
	call("POST", route, change("review", 1), reviewer, 409)
	save := change("save", 1)
	save["rights"] = "Autorização fictícia para o ensaio."
	save["definition"] = list.Proposals[0].Definition
	call("POST", route, save, editor, 204)
	call("POST", route, change("review", 2), editor, 409)
	call("POST", route, change("publish", 2), editor, 409)
	call("POST", route, change("review", 2), reviewer, 204)
	call("POST", route, change("publish", 3), editor, 204)
	var published string
	if err := db.QueryRow(ctx, `SELECT published_version FROM rumo.method_revisions WHERE proposal_id=$1 AND state='published'`, proposal).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("GET", "", nil, editor, 200), published) {
		t.Fatal("versão publicada ausente")
	}
	var textID string
	if err := db.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&textID); err != nil {
		t.Fatal(err)
	}
	source := privateAttachment{Name: "roteiro.txt", Data: []byte("Há apoio?\nSim = 1\nNão = 0")}
	call("POST", "", map[string]any{"id": textID, "name": "Texto local", "questionnaire": source}, editor, 204)
	passage := methodPassage{Kind: "questionnaire", Start: 1, Revision: 1}
	endpoint := "/" + textID + "/suggest"
	call("POST", endpoint, passage, reviewer, 404)
	call("POST", endpoint, passage, client, 404)
	call("POST", "/"+other+"/suggest", passage, editor, 404)
	var out methodSuggestion
	if err := json.Unmarshal([]byte(call("POST", endpoint, passage, editor, 200)), &out); err != nil || len(out.Lines) != 3 || out.Lines[0].Role != "item" || out.Lines[1].Role != "option" || out.Lines[2].Text != "Não = 0" {
		t.Fatal("extração local divergente", out, err)
	}
	passage.Revision++
	call("POST", endpoint, passage, editor, 409)
	published = exerciseNativeMethod(t, db, call, editor, reviewer, client)
	if _, err := db.Exec(ctx, `UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE account_id=$1 AND role_code='method_reviewer'`, peer); err != nil {
		t.Fatal(err)
	}
	call("GET", route+"/sources/questionnaire", nil, reviewer, 401)
	return published
}
