//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseDocuments(t *testing.T, db *pgxpool.Pool, router http.Handler, cfg loginConfig, provider *localProvider, org, cycle, account string, one, two *http.Cookie) {
	front := cfg.Frontend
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
	var measure, execution, evidence string
	if err := db.QueryRow(t.Context(), `SELECT l.measure_id,l.execution_id,gen_random_uuid() FROM rumo.prevention_cycle_executions l
        JOIN rumo.current_executions u USING(organization_id,measure_id,execution_id) WHERE l.cycle_id=$1 AND u.proof_name IS NOT NULL LIMIT 1`, cycle).Scan(&measure, &execution, &evidence); err != nil {
		t.Fatal(err)
	}
	// Change the live proof after issuing the plan. The document must resolve the saved execution revision.
	row := map[string]any{"id": execution, "measure": measure, "status": "completed", "due": "2027-03-01", "started": "2026-12-02", "finished": "2026-12-03", "revision": 2,
		"accounts": []string{account}, "proof": map[string]string{"name": "posterior.txt", "data": "T3V0cmE="}}
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if w := individualRequest(router, "POST", "/auth/organizations/"+org+"/plans/"+cycle+"/executions", front, string(data), one); w.Code != 204 {
		t.Fatalf("alteração posterior da execução: %d %s", w.Code, w.Body)
	}
	proof := map[string]string{"id": evidence, "plan": second, "measure": measure, "execution": execution}
	call("POST", "/evidence", proof, one, 204)
	call("POST", "/evidence", proof, one, 204)
	if call("GET", "/"+evidence+"/original", nil, two, 200) != "Ata" {
		t.Fatal("documento recuperou a revisão posterior da execução")
	}
	selected := map[string]any{"revision": 0, "items": []map[string]any{{"id": aep, "download": false}, {"id": second, "download": true}, {"id": evidence, "download": true}}}
	call("POST", "/selection", selected, one, 204)
	call("POST", "/selection", selected, two, 409)
	call("GET", "/selection/archive?revision=2", nil, two, 409)
	view := call("GET", "/selection", nil, two, 200)
	if !strings.Contains(view, aep) || !strings.Contains(view, evidence) {
		t.Fatal("a seleção salva não mostra todos os itens")
	}
	bundle := []byte(call("GET", "/selection/archive?revision=1", nil, two, 200))
	z, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	original := false
	for _, f := range z.File {
		if strings.Contains(f.Name, aep) {
			t.Fatal("o ZIP incluiu o arquivo liberado somente para apresentação")
		}
		if strings.Contains(f.Name, evidence) {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(r)
			r.Close()
			if err != nil || string(b) != "Ata" {
				t.Fatal("bytes do original no ZIP divergentes")
			}
			original = true
		}
	}
	if !original || len(z.File) != 3 {
		t.Fatal("o ZIP deveria conter dois originais e o manifesto")
	}
	exerciseDocumentGuest(t, db, cfg, provider, router, path, one, aep, evidence, plan)
	if _, err := db.Exec(t.Context(), `UPDATE rumo.cycle_releases SET revoked_at=clock_timestamp() WHERE id=$1`, release); err != nil {
		t.Fatal(err)
	}
	call("GET", "/"+second+"/pdf", nil, two, 404)
	call("GET", "/"+evidence+"/original", nil, two, 404)
	call("GET", "/selection/archive?revision=2", nil, two, 409)
	if preview := call("GET", "/selection", nil, one, 200); strings.Contains(preview, evidence) || strings.Contains(preview, second) || !strings.Contains(preview, aep) {
		t.Fatal("a apresentação manteve documento revogado")
	}
	catalog := call("GET", "", nil, one, 200)
	if strings.Contains(catalog, inventory) || strings.Contains(catalog, second) || !strings.Contains(catalog, plan) {
		t.Fatal("catálogo divergente após revogação")
	}
	if call("GET", "/"+plan+"/pdf", nil, two, 200) != pdf {
		t.Fatal("o extrato anteriormente emitido mudou")
	}
}
