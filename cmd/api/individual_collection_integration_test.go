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

func exerciseIndividualCollection(t *testing.T, db *pgxpool.Pool, router http.Handler, front, org, cycle, account string, owner *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	uuid := func() string {
		var id string
		if err := db.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	desk := "/auth/organizations/" + org + "/cycles/" + cycle + "/commands"
	issue := func(action string) map[string]any {
		cmd := map[string]any{"action": action, "id": uuid()}
		switch action {
		case "test", "open", "sector-invite", "rotate-invite", "schedule":
			cmd["inviteKey"] = loginRandom()
		case "close", "suspend":
			cmd["confirmed"] = true
		}
		return cmd
	}
	manage := func(method string, cmd map[string]any, want int) cycleResult {
		t.Helper()
		body := ""
		if cmd != nil {
			b, _ := json.Marshal(cmd)
			body = string(b)
		}
		w := individualRequest(router, method, desk, front, body, owner)
		if w.Code != want {
			t.Fatalf("comando %v: HTTP %d esperava %d: %s", cmd["action"], w.Code, want, w.Body)
		}
		var result cycleResult
		if method == "POST" && want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	survey := func(token, path string, body any, want int) string {
		t.Helper()
		verb := "GET"
		data := ""
		if body != nil {
			verb = "POST"
			b, _ := json.Marshal(body)
			data = string(b)
		}
		req := httptest.NewRequest(verb, "/survey"+path, strings.NewReader(data))
		req.Header.Set("Authorization", "Survey "+token)
		req.Header.Set("Origin", front)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("coleta %s: %d esperava %d: %s", verb, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	manage("GET", nil, 200)
	var sector string
	if err := db.QueryRow(ctx, `SELECT sector_id FROM rumo.cycle_sectors WHERE cycle_id=$1 LIMIT 1`, cycle).Scan(&sector); err != nil {
		t.Fatal(err)
	}
	rehearsal := issue("test")
	demo := manage("POST", rehearsal, 200)
	if demo.ID == cycle || !validLoginToken(demo.Token) || manage("POST", rehearsal, 200) != demo {
		t.Fatal("repetição do ensaio alterou ciclo ou convite")
	}
	var info struct {
		Mode       string
		Instrument surveyDefinition
	}
	if err := json.Unmarshal([]byte(survey(demo.Token, "", nil, 200)), &info); err != nil || info.Mode != "test" || len(info.Instrument.Items) != 40 {
		t.Fatal("questionário de teste divergente")
	}
	answers := map[string]int{}
	for _, item := range info.Instrument.Items {
		answers[item.ID] = 0
	}
	answers["1A"] = 1
	form := map[string]any{"sectorId": sector, "key": uuid(), "consent": true, "answers": answers}
	survey(demo.Token, "/submissions", form, 204)
	survey(demo.Token, "/submissions", form, 204)
	open := issue("open")
	manage("POST", open, 409)
	survey(demo.Token, "", nil, 200)
	if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.commercial_plans(label) VALUES($1) RETURNING id),
 c AS (INSERT INTO rumo.capacity_contracts(id,organization_id,reference,basis,created_by) VALUES(gen_random_uuid(),$2,'Contrato fictício','per_opening',$3) RETURNING id)
 INSERT INTO rumo.capacity_terms(contract_id,revision,plan_id,starts_on,ends_on,eligible_limit,registered,overage,reason,author_id)
 SELECT c.id,1,p.id,current_date-1,current_date+7,9,9,'prepurchase','Aceite fictício',$3 FROM p,c`, "Teste "+uuid(), org, account); err != nil {
		t.Fatal(err)
	}
	real := manage("POST", open, 200)
	if real.ID != cycle || manage("POST", open, 200) != real {
		t.Fatal("abertura repetida alterou a identidade do convite")
	}
	survey(demo.Token, "", nil, 404)
	if err := json.Unmarshal([]byte(survey(real.Token, "", nil, 200)), &info); err != nil || info.Mode != "official" || len(info.Instrument.Additional) != 1 {
		t.Fatal("questionário oficial não congelado")
	}
	var completed, charges int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM rumo_survey.submissions WHERE cycle_id=$1),(SELECT sum(debited) FROM rumo.capacity_entries WHERE cycle_id=$1)`, cycle).Scan(&completed, &charges); err != nil || charges != 9 || completed != 0 {
		t.Fatal("o teste contaminou a coleta ou o débito foi duplicado")
	}
	key := uuid()
	form["key"] = key
	survey(real.Token, "/submissions", form, 204)
	survey(real.Token, "/submissions", form, 204)
	answers["1B"] = 1
	survey(real.Token, "/submissions", form, 409)
	answers["1B"] = 0
	suspend := issue("suspend")
	suspend["confirmed"] = false
	manage("POST", suspend, 400)
	suspend["confirmed"] = true
	manage("POST", suspend, 200)
	survey(real.Token, "", nil, 404)
	manage("POST", issue("resume"), 200)
	survey(real.Token, "", nil, 200)
	targeted := issue("sector-invite")
	targeted["sector"] = sector
	link := manage("POST", targeted, 200)
	if !strings.Contains(survey(link.Token, "", nil, 200), sector) {
		t.Fatal("convite setorial sem setor")
	}
	form["sectorId"] = uuid()
	survey(link.Token, "/submissions", form, 400)
	form["sectorId"] = sector
	manage("POST", issue("revoke-invites"), 200)
	survey(link.Token, "", nil, 404)
	survey(real.Token, "", nil, 404)
	if manage("POST", open, 200).Token != "" {
		t.Fatal("o reenvio recuperou link revogado")
	}
	closeCmd := issue("close")
	manage("POST", closeCmd, 200)
	manage("POST", closeCmd, 200)
	var method string
	if err := db.QueryRow(ctx, `SELECT method_version,(SELECT count(*) FROM rumo_survey.submissions WHERE cycle_id=$1) FROM rumo.cycle_assessments WHERE cycle_id=$1`, cycle).Scan(&method, &completed); err != nil || method != nativeMethodVersion || completed != 1 {
		t.Fatal("encerramento perdeu a versão ou contou a retentativa")
	}
}
