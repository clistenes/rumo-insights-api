//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualLibrary(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, org, foreign string, owner, curator, finance *http.Cookie) {
	t.Helper()
	var id, other string
	if err := db.QueryRow(t.Context(), `WITH c AS (INSERT INTO rumo.library_contributions(id,organization_id,source_content,reuse_terms,representative_id)
        SELECT gen_random_uuid(),$1,'{"measure":"Privada de outra instalação"}',$2,a.id FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE p.organization_id=$1
        RETURNING id,representative_id) INSERT INTO rumo.library_contribution_revisions(contribution_id,revision,state,candidate,actor_id)
        SELECT id,1,'published','{"measure":"Outra instalação"}',representative_id FROM c RETURNING gen_random_uuid(),contribution_id`, foreign, libraryTerms).Scan(&id, &other); err != nil {
		t.Fatal(err)
	}
	company := "/auth/organizations/" + org + "/library"
	const desk = "/auth/library/curation"
	offer := map[string]any{"id": id, "terms": "", "content": map[string]string{"measure": "Revisar a passagem de turno", "learning": "origem restrita"}}
	call("POST", company, owner, offer, 400)
	offer["terms"] = libraryTerms
	call("POST", company, owner, offer, 204)
	call("POST", company, owner, offer, 204)
	call("GET", desk, finance, nil, 404)
	if rows := call("GET", desk, curator, nil, 200); !strings.Contains(rows, id) || strings.Contains(rows, other) {
		t.Fatal("curadoria fora da instalação")
	}
	update := func(path string, actor *http.Cookie, op string, rev, status int, more map[string]any) {
		body := map[string]any{"operation": op, "revision": rev}
		for k, v := range more {
			body[k] = v
		}
		call("POST", path, actor, body, status)
	}
	update(desk+"/"+other, curator, "remove", 1, 404, nil)
	update(desk+"/"+id, curator, "prepare", 1, 409, map[string]any{"material": true, "candidate": map[string]string{"measure": "Falar com contato@example.test"}})
	update(desk+"/"+id, curator, "prepare", 1, 204, map[string]any{"material": true, "candidate": map[string]string{"measure": "Reservar tempo coletivo para cada troca"}})
	update(desk+"/"+id, curator, "publish", 2, 409, map[string]any{"reviewed": true})
	update(company+"/"+id, owner, "authorize", 2, 204, nil)
	update(desk+"/"+id, curator, "publish", 3, 204, map[string]any{"reviewed": true})
	var catalog []map[string]json.RawMessage
	published := call("GET", company+"/catalog", owner, nil, 200)
	if err := json.Unmarshal([]byte(published), &catalog); err != nil || len(catalog) != 1 || len(catalog[0]) != 2 || catalog[0]["id"] == nil || catalog[0]["content"] == nil || strings.Contains(published, id) || strings.Contains(published, "origem restrita") || !strings.Contains(published, "tempo coletivo") {
		t.Fatal("catálogo público divergente")
	}
	update(company+"/"+id, owner, "request_removal", 4, 204, nil)
	if got := strings.TrimSpace(call("GET", "/auth/library/catalog", curator, nil, 200)); got != "[]" {
		t.Fatal("catálogo após retirada", got)
	}
	update(desk+"/"+id, curator, "remove", 5, 204, nil)
	if !strings.Contains(call("GET", company, owner, nil, 200), "removal_requested") {
		t.Fatal("histórico da contribuição incompleto")
	}
}
