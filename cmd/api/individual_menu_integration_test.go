//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualMenu(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, org, foreign string, owner, admin, finance *http.Cookie) {
	t.Helper()
	const desk = "/auth/commercial/modules"
	root := "/auth/organizations/" + org
	call("GET", desk, finance, nil, 404)
	call("GET", "/auth/organizations/"+foreign+"/modules", admin, nil, 404)
	var initial struct {
		Revision int
		Modules  []json.RawMessage
	}
	if err := json.Unmarshal([]byte(call("GET", desk, admin, nil, 200)), &initial); err != nil || initial.Revision != 1 || len(initial.Modules) != 26 {
		t.Fatal("catálogo inicial divergente", err)
	}
	change := func(operation string, revision, status int, fields map[string]any) string {
		body := map[string]any{"operation": operation, "revision": revision}
		for k, v := range fields {
			body[k] = v
		}
		return call("POST", desk, admin, body, status)
	}
	change("draft", 1, 409, map[string]any{"rules": map[string]menuRule{"fiscal": {Hidden: true}}})
	change("draft", 1, 409, map[string]any{"rules": map[string]menuRule{"v8library": {Company: foreign}}})
	change("draft", 1, 204, map[string]any{"rules": map[string]menuRule{"v8library": {Label: "Acervo da instalação", Company: org}, "v7monitor": {Hidden: true}}})
	change("preview", 2, 404, map[string]any{"company": foreign})
	var preview []struct {
		Code, Label string
		Available   bool
	}
	if err := json.Unmarshal([]byte(change("preview", 2, 200, map[string]any{"company": org})), &preview); err != nil {
		t.Fatal(err)
	}
	for _, m := range preview {
		if m.Code == "v8pulso" && m.Available {
			t.Fatal("dependência do monitoramento ignorada")
		}
	}
	call("GET", root+"/monitoring", owner, nil, 200)
	change("publish", 1, 409, nil)
	change("publish", 2, 204, nil)
	menu := call("GET", root+"/modules", owner, nil, 200)
	if !strings.Contains(menu, "Acervo da instalação") || strings.Contains(menu, "v7monitor") || strings.Contains(menu, "v8pulso") {
		t.Fatal("menu publicado divergente")
	}
	call("GET", root+"/monitoring", owner, nil, 404)
	var leaked bool
	if err := db.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM rumo.active_menu_revisions WHERE rules::text LIKE '%Acervo da instalação%')`).Scan(&leaked); err != nil || leaked {
		t.Fatal("configuração apareceu na conexão da demonstração", err)
	}
	change("restore", 3, 204, map[string]any{"restore": 1})
	call("GET", root+"/monitoring", owner, nil, 200)
	if got := call("GET", root+"/modules", owner, nil, 200); strings.Contains(got, "Acervo da instalação") || !strings.Contains(got, "v8pulso") {
		t.Fatal("restauração divergente")
	}
}
