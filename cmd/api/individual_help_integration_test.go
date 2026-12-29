//go:build rumo_oidc_test

package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualHelp(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, org, company, foreign, plan string, owner, admin, finance *http.Cookie) {
	t.Helper()
	var id, other string
	if err := db.QueryRow(t.Context(), `INSERT INTO rumo.help_articles(id,created_by)
        SELECT gen_random_uuid(),a.id FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE p.organization_id=$1
        RETURNING gen_random_uuid(),id`, foreign).Scan(&id, &other); err != nil {
		t.Fatal(err)
	}
	const desk = "/auth/commercial/help"
	call("GET", desk+"-partners", finance, nil, 404)
	call("GET", desk+"-partners", owner, nil, 404)
	if list := call("GET", desk+"-partners", admin, nil, 200); strings.Contains(list, foreign) || strings.Contains(list, company) || strings.Contains(list, org) {
		t.Fatal("cliente ou empresa externa no seletor de parceiras")
	}
	root := "/auth/organizations/" + org + "/help"
	contracted := "/auth/organizations/" + company + "/help"
	content := helpContent{Title: "Planejar o ciclo", Description: "Orientação fictícia", Transcript: "Conferir as datas da coleta.", Language: "pt-BR", Version: "1", URL: "https://youtu.be/TESTE000001"}
	body := map[string]any{"id": id, "revision": 0, "operation": "save", "category": "operational", "module": "ciclo", "audience": "all", "content": content}
	call("POST", desk, finance, body, 404)
	body["id"] = other
	call("POST", desk, admin, body, 404)
	body["id"] = id
	call("POST", desk, admin, body, 204)
	edit := func(op string, rev, status int) {
		call("POST", desk, admin, map[string]any{"id": id, "operation": op, "revision": rev}, status)
	}
	read := func(path string, who *http.Cookie) string { return call("GET", path, who, nil, 200) }
	if strings.Contains(read(root, owner), id) {
		t.Fatal("rascunho prematuro")
	}
	edit("publish", 1, 204)
	if public := read(root, owner); !strings.Contains(public, "youtube-nocookie.com") || !strings.Contains(public, content.Transcript) {
		t.Fatal("orientação operacional não chegou")
	}
	body["category"], body["plan"], body["revision"] = "technical", plan, 2
	call("POST", desk, admin, body, 409)
	content.Version, content.URL, content.Transcript = "2", "", "Texto técnico do contrato."
	body["content"] = content
	call("POST", desk, admin, body, 204)
	if strings.Contains(read(contracted, admin), content.Transcript) {
		t.Fatal("versão técnica divulgada antes da publicação")
	}
	edit("publish", 3, 204)
	if strings.Contains(read(root, owner), id) || !strings.Contains(read(contracted, admin), content.Transcript) {
		t.Fatal("plano incorreto para o tutorial técnico")
	}
	edit("retire", 2, 409)
	edit("retire", 4, 204)
	if strings.Contains(read(contracted, admin), id) || !strings.Contains(read(desk, admin), "retired") {
		t.Fatal("retirada editorial divergente")
	}
}
