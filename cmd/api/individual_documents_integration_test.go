//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseDocuments(t *testing.T, db *pgxpool.Pool, router http.Handler, front, org, cycle, account string, one, two *http.Cookie) {
	path := "/auth/organizations/" + org + "/dashboard/" + cycle + "/documents"
	call := func(method, route string, body any, c *http.Cookie, want int) string {
		t.Helper()
		data := ""
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			data = string(b)
		}
		w := individualRequest(router, method, path+route, front, data, c)
		if w.Code != want {
			t.Fatalf("documentos %s: %d esperava %d: %s", route, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	var aep, plan, second, inventory string
	if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&aep, &plan, &second, &inventory); err != nil {
		t.Fatal(err)
	}
	pathway := map[string]any{"pathway": "dispensa", "grounds": "Referência definida pela empresa fictícia", "revision": 0}
	call("POST", "/pathway", pathway, one, 204)
	input := map[string]any{"id": plan, "pathwayRevision": 1}
	call("POST", "/plan", input, one, 409)
	source := map[string]any{"id": aep, "title": "Original fictício", "pathwayRevision": 1, "file": map[string]string{"name": "original.txt", "data": "QXRh"}}
	call("POST", "/aep", source, one, 204)
	call("POST", "/aep", source, one, 204)
	if call("GET", "/"+aep+"/original", nil, two, 200) != "Ata" {
		t.Fatal("original divergiu no download")
	}
	call("POST", "/plan", input, one, 204)
	call("POST", "/plan", input, one, 204)
	pdf := call("GET", "/"+plan+"/pdf", nil, two, 200)
	if !strings.HasPrefix(pdf, "%PDF-") {
		t.Fatal("extrato inválido")
	}
	pathway["revision"] = 1
	pathway["pathway"] = "pgr"
	pathway["grounds"] = ""
	call("POST", "/pathway", pathway, one, 204)
	input["id"] = second
	input["pathwayRevision"] = 2
	call("POST", "/plan", input, one, 409)
	var release string
	if err := db.QueryRow(t.Context(), `INSERT INTO rumo.cycle_releases(organization_id,cycle_id,kind,released_by) VALUES($1,$2,'risk_matrix',$3) RETURNING id`, org, cycle, account).Scan(&release); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO rumo.cycle_documents(organization_id,cycle_id,id,kind,version,title,pathway_revision,release_id,projection,author_id)
        VALUES($1,$2,$3,'inventory',1,'Inventário de teste',2,$4,'{}',$5)`, org, cycle, inventory, release, account); err != nil {
		t.Fatal(err)
	}
	call("POST", "/plan", input, one, 204)
	if !strings.HasPrefix(call("GET", "/"+second+"/pdf", nil, one, 200), "%PDF-") {
		t.Fatal("extrato PGR inválido")
	}
	if _, err := db.Exec(t.Context(), `UPDATE rumo.cycle_releases SET revoked_at=clock_timestamp() WHERE id=$1`, release); err != nil {
		t.Fatal(err)
	}
	call("GET", "/"+second+"/pdf", nil, two, 404)
	catalog := call("GET", "", nil, one, 200)
	if strings.Contains(catalog, inventory) || strings.Contains(catalog, second) || !strings.Contains(catalog, plan) {
		t.Fatal("catálogo divergente após revogação")
	}
	if call("GET", "/"+plan+"/pdf", nil, two, 200) != pdf {
		t.Fatal("o extrato anteriormente emitido mudou")
	}
}
