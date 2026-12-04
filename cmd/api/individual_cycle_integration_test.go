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
	var id, sector, other, unit, job, left, right string
	if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&sector, &id, &other, &unit, &job, &left, &right); err != nil {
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
	root := "/auth/organizations/" + org
	structure := root + "/structure"
	call("GET", structure, nil, nil, 401)
	for _, element := range []map[string]any{
		{"id": unit, "kind": "unit", "name": "Unidade de preparação"},
		{"id": job, "kind": "job", "name": "Função de preparação"},
		{"id": sector, "kind": "sector", "name": "Setor inicial", "unit": unit, "eligible": 9},
		{"id": left, "kind": "group", "name": "Grupo de preparação A", "conditions": "Atividades da manhã", "sectors": []string{sector}},
		{"id": right, "kind": "group", "name": "Grupo de preparação B", "conditions": "Atividades da tarde", "sectors": []string{sector}},
	} {
		call("POST", structure, element, one, 204)
		call("POST", structure, element, two, 204)
	}
	renamed := map[string]any{"id": sector, "kind": "sector", "name": "Setor de preparação", "unit": unit, "eligible": 9, "revision": 1}
	call("POST", structure, renamed, two, 204)
	renamed["name"] = "Alteração antiga"
	call("POST", structure, renamed, one, 409)
	if history := call("GET", structure+"/"+sector, nil, one, 200); !strings.Contains(history, "Setor inicial") || !strings.Contains(history, "Setor de preparação") {
		t.Fatal("mudança de nome não preservada")
	}
	var catalog struct{ Overlaps []struct{ Sectors []string } }
	if err := json.Unmarshal([]byte(call("GET", structure, nil, one, 200)), &catalog); err != nil || len(catalog.Overlaps) != 1 || len(catalog.Overlaps[0].Sectors) != 1 || catalog.Overlaps[0].Sectors[0] != sector {
		t.Fatal("sobreposição de grupos divergente")
	}
	call("POST", structure, map[string]any{"id": unit, "kind": "unit", "name": "Unidade de preparação", "revision": 1, "archived": true}, one, 409)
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
	base := root + "/cycles/" + id
	scope := map[string]any{"kind": "groups", "ids": []string{left, right}, "sectors": []map[string]any{{"id": sector, "eligible": 9}}, "eligible": 9, "revision": 1}
	call("POST", base+"/scope", scope, one, 204)
	if current := call("GET", base+"/commands", nil, two, 200); !strings.Contains(current, left) || !strings.Contains(current, right) {
		t.Fatal("grupos não recuperados na preparação")
	}
	if err := db.QueryRow(t.Context(), `SELECT count(*) FROM rumo.cycle_sectors WHERE cycle_id=$1`, id).Scan(&n); err != nil || n != 1 {
		t.Fatal("setor contado mais de uma vez")
	}
	scope["revision"] = 2
	scope["ids"] = []string{other}
	call("POST", base+"/scope", scope, one, 409)
	dash := root + "/dashboard/" + id
	call("POST", dash+"/journey/start", nil, two, 204)
	if !strings.Contains(call("GET", dash+"/journey", nil, one, 200), "Levantamento") && !strings.Contains(call("GET", dash+"/journey", nil, one, 200), "levantamento") {
		t.Fatal("jornada ausente na preparação")
	}
	return id
}
