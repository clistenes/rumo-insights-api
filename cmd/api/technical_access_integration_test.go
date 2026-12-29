//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseTechnicalAccess(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, org, cyclePath, foreign string, client, admin, finance *http.Cookie) {
	t.Helper()
	route := "/auth/organizations/" + org + "/technical-access"
	call("GET", route, finance, nil, 404)
	call("GET", "/auth/organizations/"+foreign+"/technical-access", admin, nil, 404)
	var list struct{ Cycles []struct{ ID string } }
	if err := json.Unmarshal([]byte(call("GET", route, client, nil, 200)), &list); err != nil || len(list.Cycles) == 0 {
		t.Fatal("ciclos indisponíveis", err)
	}
	cycle := strings.TrimPrefix(cyclePath, "/auth/organizations/"+org+"/cycles/")
	if len(cycle) != 36 {
		t.Fatalf("ciclo inválido %s", cyclePath)
	}
	for index, scope := range []string{"plano", "evidencias", "fiscal", "plano", "plano"} {
		var id string
		if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		create := map[string]any{"operation": "request", "id": id, "reason": "Conferência acompanhada", "scope": scope}
		approve := map[string]any{"operation": "approve", "id": id, "days": 30, "cycle": cycle}
		call("POST", route, client, create, 404)
		call("POST", route, admin, create, 204)
		call("POST", route, admin, approve, 404)
		call("GET", route+"/"+id, admin, nil, 404)
		call("POST", route, client, map[string]any{"operation": "approve", "id": id, "days": 31, "cycle": cycle}, 409)
		call("POST", route, client, map[string]any{"operation": "approve", "id": id, "days": 7, "cycle": foreign}, 404)
		if index == 3 {
			call("POST", route, client, map[string]string{"operation": "reject", "id": id}, 204)
			call("GET", route+"/"+id, admin, nil, 404)
			continue
		}
		call("POST", route, client, approve, 204)
		call("POST", route, client, approve, 409)
		call("GET", route+"/"+id, finance, nil, 404)
		call("GET", route+"/"+id, admin, nil, 200)
		if index == 4 {
			if _, err := db.Exec(t.Context(), `UPDATE rumo.technical_access_requests SET requested_at=now()-interval '32 days', decided_at=now()-interval '31 days', expires_at=now()-interval '1 day' WHERE id=$1`, id); err != nil {
				t.Fatal(err)
			}
			call("GET", route+"/"+id, admin, nil, 404)
			if !strings.Contains(call("GET", route, client, nil, 200), "expired") {
				t.Fatal("expiração não informada")
			}
			continue
		}
		call("POST", route, client, map[string]string{"operation": "revoke", "id": id}, 204)
		call("GET", route+"/"+id, admin, nil, 404)
	}
}
