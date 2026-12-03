//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func individualRequest(router http.Handler, method, path, front, body string, session *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", front)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if session != nil {
		r.AddCookie(session)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func exerciseJourney(t *testing.T, db *pgxpool.Pool, router http.Handler, front, org string, one, two *http.Cookie) {
	t.Helper()
	var cycle string
	if err := db.QueryRow(t.Context(), `INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,matrix_size)
        SELECT $1,id,'Jornada com dois dispositivos',4 FROM rumo.instrument_versions ORDER BY id LIMIT 1 RETURNING id`, org).Scan(&cycle); err != nil {
		t.Fatal(err)
	}
	path := "/auth/organizations/" + org + "/dashboard/" + cycle + "/journey"
	request := func(method, endpoint, body string, c *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := individualRequest(router, method, path+endpoint, front, body, c)
		if w.Code != want {
			t.Fatalf("%s %s: código %d, esperava %d: %s", method, endpoint, w.Code, want, w.Body)
		}
		return w
	}
	read := func() (int, string, []struct {
		Revision             int
		Status, Note, Author string
	}) {
		t.Helper()
		var data struct {
			Total      int
			Next       struct{ ID string }
			Activities []struct {
				ID      string
				History []struct {
					Revision             int
					Status, Note, Author string
				}
			}
		}
		if err := json.Unmarshal(request("GET", "", "", two, 200).Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		if len(data.Activities) == 0 {
			return data.Total, data.Next.ID, nil
		}
		return data.Total, data.Next.ID, data.Activities[0].History
	}
	t.Run("levantamento_antes_da_coleta", func(t *testing.T) {
		endpoint := strings.TrimSuffix(path, "/journey") + "/preliminary"
		var id string
		if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		record := `{"id":"` + id + `","location":"Setor de teste","observation":"Interrupções durante a tarefa","source":"Observação do setor","response":"Reorganizar a sequência"}`
		check := func(method, url, body string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
			t.Helper()
			w := individualRequest(router, method, url, front, body, cookie)
			if w.Code != want {
				t.Fatalf("levantamento: HTTP %d, esperava %d: %s", w.Code, want, w.Body)
			}
			return w
		}
		check("GET", strings.Replace(endpoint, cycle, "10000000-0000-4000-8000-000000000003", 1), "", one, 404)
		check("POST", endpoint, record, nil, 401)
		check("POST", strings.Replace(endpoint, org, "10000000-0000-4000-8000-000000000003", 1), record, one, 404)
		check("POST", endpoint, strings.Replace(record, "Observação do setor", "", 1), one, 400)
		check("POST", endpoint, record, one, 204)
		check("POST", endpoint, record, one, 204)
		check("POST", endpoint, strings.Replace(record, "Setor de teste", "Outro local", 1), one, 409)
		var records []preliminaryRecord
		if err := json.Unmarshal(check("GET", endpoint, "", two, 200).Body.Bytes(), &records); err != nil || len(records) != 1 || records[0].ID != id || records[0].Author == "" {
			t.Fatal("levantamento não recuperado na segunda sessão")
		}
		var count int
		if err := db.QueryRow(t.Context(), `SELECT count(*) FROM rumo.cycle_events WHERE cycle_id=$1 AND event_type='preliminary.recorded'`, cycle).Scan(&count); err != nil || count != 1 {
			t.Fatal("histórico duplicado ou ausente")
		}
	})
	_, next, _ := read()
	if next != "" {
		t.Fatal("Jornada começou antes da confirmação")
	}
	request("POST", "/start", "", nil, 401)
	request("POST", "/start", "", one, 204)
	request("POST", "/start", "", two, 204)
	total, id, _ := read()
	if total != 40 || id == "" {
		t.Fatal("catálogo da Jornada não foi inicializado")
	}
	payload := func(note string) string {
		return `{"activity":"` + id + `","status":"completed","started":"2026-12-01","finished":"2026-12-02","revision":0,"note":"` + note + `"}`
	}
	result := make(chan int, 2)
	go func() {
		result <- individualRequest(router, "POST", path+"/activities", front, payload("Registro A"), one).Code
	}()
	go func() {
		result <- individualRequest(router, "POST", path+"/activities", front, payload("Registro B"), two).Code
	}()
	a, b := <-result, <-result
	if !(a == 204 && b == 409 || a == 409 && b == 204) {
		t.Fatalf("edições simultâneas: %d e %d", a, b)
	}
	_, next, hist := read()
	if next == id || len(hist) != 1 || hist[0].Revision != 1 || hist[0].Author == "" {
		t.Fatal("conclusão divergente do histórico ou da próxima tarefa")
	}
	request("POST", "/activities", payload(hist[0].Note), one, 204)
	reopen := `{"activity":"` + id + `","status":"underway","revision":1,"note":"`
	request("POST", "/activities", reopen+`"}`, two, 409)
	request("POST", "/activities", reopen+`Verificar ata"}`, two, 204)
	_, next, hist = read()
	if next != id || len(hist) != 2 || hist[0].Note != "Verificar ata" || hist[1].Status != "completed" {
		t.Fatal("reabertura alterou a versão anterior")
	}
}
