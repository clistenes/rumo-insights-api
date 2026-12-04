//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualEditions(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, home, today string, owner, admin, finance *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	var instrument, sector, first, next string
	if err := db.QueryRow(ctx, `SELECT e.published_version,s.id,gen_random_uuid(),gen_random_uuid() FROM rumo.native_method_editions e
        CROSS JOIN rumo.sectors s WHERE e.issuer=$1 AND s.organization_id=$2 AND e.published_version IS NOT NULL LIMIT 1`, issuer, org).Scan(&instrument, &sector, &first, &next); err != nil {
		t.Fatal(err)
	}
	const desk = "/auth/commercial/journey-editions"
	root := "/auth/organizations/" + org
	var initial struct {
		Latest, Active int
		Stages         []stageText
	}
	if err := json.Unmarshal([]byte(call("GET", desk, admin, nil, 200)), &initial); err != nil || initial.Latest != 1 || len(initial.Stages) != 8 {
		t.Fatal("edição inicial fora da instalação", err)
	}
	call("GET", desk, finance, nil, 404)
	create := func(id string) {
		call("POST", root+"/cycles/preparation", owner, map[string]any{"id": id, "instrument": instrument, "name": "Ciclo editorial", "purpose": "Revisão do roteiro", "eligible": 9,
			"deadline": time.Now().Add(48 * time.Hour), "matrixSize": 4, "sectors": []map[string]any{{"id": sector, "eligible": 9}}, "closingMessage": "Obrigado."}, 204)
		call("POST", root+"/dashboard/"+id+"/journey/start", owner, nil, 204)
	}
	create(first)
	text := initial.Stages[0]
	text.Example = "Orientação editorial da instalação " + first
	publication := map[string]any{"stage": 1, "revision": 1, "kind": "normative", "effective": today, "reference": "Referência fictícia", "reason": "Revisão de teste", "text": text}
	call("POST", desk, admin, publication, 204)
	call("POST", desk, admin, publication, 409)
	create(next)
	var preparation struct {
		ActiveCycles []struct {
			ID      string
			Sectors []string
		}
	}
	if err := json.Unmarshal([]byte(call("GET", root+"/cycles/preparation", owner, nil, 200)), &preparation); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range preparation.ActiveCycles {
		if c.ID == first || c.ID == next {
			seen[c.ID] = len(c.Sectors) == 1 && c.Sectors[0] == sector
		}
	}
	if !seen[first] || !seen[next] {
		t.Fatal("ciclos de períodos e setores compartilhados ausentes na preparação")
	}
	snapshot := func(id string) (int, []stageText) {
		var view struct {
			Edition int
			Stages  []stageText
		}
		if err := json.Unmarshal([]byte(call("GET", root+"/dashboard/"+id+"/journey", owner, nil, 200)), &view); err != nil || len(view.Stages) != 8 {
			t.Fatal("roteiro incompleto", err)
		}
		return view.Edition, view.Stages
	}
	if rev, stages := snapshot(first); rev != 1 || stages[0].Example != initial.Stages[0].Example {
		t.Fatal("atualização alterou o ciclo anterior")
	}
	if rev, stages := snapshot(next); rev != 2 || stages[0].Example != text.Example {
		t.Fatal("novo ciclo não adotou a edição vigente")
	}
	var leaked bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.active_journey_editions WHERE overrides->'1'->>'example'=$1)`, text.Example).Scan(&leaked); err != nil || leaked {
		t.Fatal("publicação apareceu na demonstração", err)
	}
	adopt := map[string]any{"from": 1, "to": 2, "operation": "adopt", "rationale": "A empresa conferiu as orientações."}
	endpoint := root + "/cycles/" + first + "/journey/edition"
	call("POST", endpoint, owner, adopt, 409)
	review := map[string]any{"from": 1, "to": 2, "operation": "review", "decision": "apply", "rationale": "Aplicável ao ciclo fictício."}
	call("POST", endpoint, owner, review, 404)
	subject := loginRandom()
	if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Parecer editorial fictício') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$3,$4 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code)
        SELECT id,$1,'method_reviewer' FROM a UNION ALL SELECT id,$2,'cycle_reviewer' FROM a`, home, org, issuer, subject); err != nil {
		t.Fatal(err)
	}
	reviewer := signIn(subject, true, 303)
	if !strings.Contains(call("GET", root+"/edition-reviews", reviewer, nil, 200), first) {
		t.Fatal("fila editorial omitiu ciclo elegível")
	}
	call("POST", endpoint, reviewer, review, 204)
	call("POST", endpoint, owner, adopt, 204)
	if rev, stages := snapshot(first); rev != 2 || stages[0].Example != text.Example {
		t.Fatal("parecer e adoção não atualizaram a Jornada")
	}
}
