//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
	"time"
)

func exerciseCycleDraft(t *testing.T, db *pgxpool.Pool, router http.Handler, front, org, published string, one, two *http.Cookie) string {
	t.Helper()
	path := "/auth/organizations/" + org + "/cycles/preparation"
	var id, sector, other string
	if err := db.QueryRow(t.Context(), `INSERT INTO rumo.sectors(organization_id,name) VALUES($1,'Setor de preparação') RETURNING id,gen_random_uuid(),gen_random_uuid()`, org).Scan(&sector, &id, &other); err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"id": id, "instrument": published, "name": "Ciclo de preparação autenticada", "purpose": "Levantamento fictício prévio", "eligible": 9, "deadline": time.Now().UTC().Add(72 * time.Hour), "matrixSize": 4,
		"sectors": []map[string]any{{"id": sector, "eligible": 9}}, "additionalQuestions": []string{"Qual etapa podemos melhorar?"}, "closingMessage": "Agradecemos a participação."}
	call := func(verb, route string, payload any, c *http.Cookie, want int) string {
		t.Helper()
		var s string
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			s = string(b)
		}
		w := individualRequest(router, verb, route, front, s, c)
		if w.Code != want {
			t.Fatalf("ciclo %s %s: %d, esperava %d: %s", verb, route, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	call("GET", path, nil, nil, 401)
	var choices struct {
		Instruments []struct{ ID string }
		Sectors     []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(call("GET", path, nil, one, 200)), &choices); err != nil || len(choices.Instruments) != 1 || choices.Instruments[0].ID != published {
		t.Fatal("catálogo de preparação incorreto")
	}
	data["instrument"] = other
	call("POST", path, data, one, 409)
	data["instrument"] = published
	data["sectors"] = []map[string]any{{"id": other, "eligible": 9}}
	call("POST", path, data, one, 409)
	data["sectors"] = []map[string]any{{"id": sector, "eligible": 8}}
	call("POST", path, data, one, 400)
	data["sectors"] = []map[string]any{{"id": sector, "eligible": 9}}
	call("POST", path, data, one, 204)
	call("POST", path, data, two, 204)
	data["purpose"] = "Outra finalidade"
	call("POST", path, data, one, 409)
	var state string
	var n int
	if err := db.QueryRow(t.Context(), `SELECT status,(SELECT count(*) FROM rumo.cycle_events WHERE cycle_id=c.id AND event_type='created')
 FROM rumo.cycles c WHERE c.id=$1 AND c.opened_at IS NULL AND c.scope_snapshot IS NULL AND c.instrument_version_id=$2`, id, published).Scan(&state, &n); err != nil || state != "draft" || n != 1 {
		t.Fatal("rascunho duplicado ou aberto")
	}
	dash := "/auth/organizations/" + org + "/dashboard/" + id
	call("POST", dash+"/journey/start", nil, two, 204)
	if !strings.Contains(call("GET", dash+"/journey", nil, one, 200), "Levantamento") && !strings.Contains(call("GET", dash+"/journey", nil, one, 200), "levantamento") {
		t.Fatal("jornada ausente na preparação")
	}
	return id
}
