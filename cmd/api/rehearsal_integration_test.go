//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkClearedRehearsal(t *testing.T, db *pgxpool.Pool, parent string) {
	t.Helper()
	var remains bool
	if err := db.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM rumo.cycles c WHERE c.test_for_cycle_id=$1 AND
        (EXISTS(SELECT FROM rumo_survey.submissions WHERE cycle_id=c.id) OR EXISTS(SELECT FROM rumo.rehearsal_assessments WHERE cycle_id=c.id)))`,
		parent).Scan(&remains); err != nil || remains {
		t.Fatal("envios ou resultados do ensaio anterior preservados", err)
	}
}

func exerciseRehearsal(t *testing.T, db *pgxpool.Pool, router http.Handler, front, desk string, owner *http.Cookie, first cycleResult, restart func() cycleResult, submit func(string), blocked func(string)) string {
	t.Helper()
	root := strings.TrimSuffix(desk, "/commands")
	parent := root[strings.LastIndex(root, "/")+1:]
	path := root + "/tests/" + first.ID
	req := func(method, url, body string, want int) string {
		t.Helper()
		w := individualRequest(router, method, url, front, body, owner)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d, esperava %d, %s", method, url, w.Code, want, w.Body)
		}
		if strings.Contains(url, "/export/") && want == 200 && !strings.Contains(w.Header().Get("Content-Disposition"), "TESTE-") {
			t.Fatal("exportação sem marca TESTE")
		}
		return w.Body.String()
	}
	const confirm = `{"confirmed":true}`
	req("GET", path, "", 404)
	req("GET", path+"/export/tecnico/pdf", "", 404)
	req("POST", path+"/close", "{}", 400)
	req("POST", root+"/tests/"+parent+"/close", confirm, 404)
	req("POST", path+"/close", confirm, 204)
	blocked(first.Token)
	var small rehearsalResult
	if err := json.Unmarshal([]byte(req("GET", path, "", 200)), &small); err != nil || small.View.Participation != nil || small.View.Notice != companyAlert || len(small.View.Scopes)+len(small.View.Actions) != 0 {
		t.Fatal("recorte protegido exibiu dados no ensaio", err)
	}
	second := restart()
	checkClearedRehearsal(t, db, parent)
	req("GET", path, "", 404)
	req("POST", path+"/close", confirm, 404)
	path = root + "/tests/" + second.ID
	submit(second.Token)
	req("POST", path+"/close", confirm, 204)
	req("POST", path+"/close", confirm, 204)
	blocked(second.Token)
	if w := individualRequest(router, "GET", path, front, "", nil); w.Code != 401 {
		t.Fatal("apuração acessível sem autenticação")
	}
	var r rehearsalResult
	if err := json.Unmarshal([]byte(req("GET", path, "", 200)), &r); err != nil {
		t.Fatal(err)
	}
	v := r.View
	if r.Label != "TESTE" || r.Test != second.ID || v.Version != nativeMethodVersion || v.Participation == nil ||
		v.Participation.Valid != 5 || v.Participation.Excluded != 1 || len(v.Actions) != 4 || len(v.Scopes) == 0 ||
		len(v.Scopes[0].Risks) != 13 || len(v.MatrixLegend) < 4 || len(v.Scopes[0].Indicators) == 0 {
		t.Fatalf("apuração de teste incorreta: %+v", r)
	}
	for _, kind := range []string{"tecnico", "executivo"} {
		route := path + "/export/" + kind + "/"
		if !strings.HasPrefix(req("GET", route+"pdf", "", 200), "%PDF-") {
			t.Fatal("PDF de teste ausente")
		}
		body := req("GET", route+"docx", "", 200)
		z, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		xml, err := io.ReadAll(f)
		f.Close()
		if err != nil || !strings.Contains(string(xml), "TESTE") || !strings.Contains(string(xml), second.ID) || strings.Contains(string(xml), "Assinatura registrada") {
			t.Fatal("relatório de teste inválido", err)
		}
	}
	req("GET", strings.TrimSuffix(root, parent)+second.ID+"/assessment", "", 404)
	var leaked bool
	if err := db.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM rumo.cycle_assessments WHERE cycle_id=$1)
        OR EXISTS(SELECT FROM rumo.report_actions WHERE cycle_id=$1) OR EXISTS(SELECT FROM rumo.cycle_documents WHERE cycle_id=$1)
        OR EXISTS(SELECT FROM rumo.capacity_entries WHERE cycle_id=$1) OR EXISTS(SELECT FROM rumo.cycle_releases WHERE cycle_id=$1)`, second.ID).Scan(&leaked); err != nil || leaked {
		t.Fatal("ensaio interferiu em registros oficiais", err)
	}
	return path
}
