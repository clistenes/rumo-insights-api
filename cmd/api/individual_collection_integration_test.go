//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualCollection(t *testing.T, db *pgxpool.Pool, router http.Handler, front, org, cycle, account string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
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
	configuration := strings.TrimSuffix(desk, "/commands") + "/configure"
	history := strings.TrimSuffix(desk, "/commands") + "/history"
	var current struct{ DraftSettings struct{ Revision int } }
	initial := individualRequest(router, "GET", desk, front, "", owner)
	if err := json.Unmarshal(initial.Body.Bytes(), &current); err != nil || current.DraftSettings.Revision < 1 {
		t.Fatal("revisão do rascunho ausente", err)
	}
	change := map[string]any{"revision": current.DraftSettings.Revision, "additionalQuestions": []string{"Como melhorar o plantão?"}, "closingMessage": "Coleta conferida.", "participationTarget": 75}
	configure := func(want int) {
		t.Helper()
		b, _ := json.Marshal(change)
		w := individualRequest(router, "POST", configuration, front, string(b), owner)
		if w.Code != want {
			t.Fatalf("configuração: %d esperava %d %s", w.Code, want, w.Body)
		}
	}
	configure(204)
	configure(409)
	var sector string
	if err := db.QueryRow(ctx, `SELECT sector_id FROM rumo.cycle_sectors WHERE cycle_id=$1 LIMIT 1`, cycle).Scan(&sector); err != nil {
		t.Fatal(err)
	}
	rehearsal := issue("test")
	demo := manage("POST", rehearsal, 200)
	recoverLink := map[string]any{"action": "recover-invite", "id": rehearsal["id"], "inviteKey": rehearsal["inviteKey"]}
	if restored := manage("POST", recoverLink, 200); restored.Token != demo.Token {
		t.Fatal("recuperação trocou o link de teste")
	}
	manage("POST", map[string]any{"action": "recover-invite", "id": uuid(), "inviteKey": loginRandom()}, 404)
	if restored := manage("POST", map[string]any{"action": "recover-invite", "id": rehearsal["id"], "inviteKey": loginRandom()}, 200); restored.Token != "" {
		t.Fatal("recuperação sem chave da emissão")
	}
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
	var rehearsalPath string
	t.Run("T03_apuracao_isolada", func(t *testing.T) {
		rehearsalPath = exerciseRehearsal(t, db, router, front, desk, owner, demo, func() cycleResult {
			return manage("POST", issue("test"), 200)
		}, func(token string) {
			for range 5 {
				form["key"] = uuid()
				survey(token, "/submissions", form, 204)
			}
			answers["1A"] = 0
			form["key"] = uuid()
			survey(token, "/submissions", form, 204)
			answers["1A"] = 1
		}, func(token string) { survey(token, "", nil, 404) })
		manage("POST", open, 409)
		if w := individualRequest(router, "GET", rehearsalPath, front, "", owner); w.Code != 200 {
			t.Fatal("abertura recusada perdeu a apuração do teste")
		}
	})
	if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.commercial_plans(label) VALUES($1) RETURNING id),
 c AS (INSERT INTO rumo.capacity_contracts(id,organization_id,reference,basis,created_by) VALUES(gen_random_uuid(),$2,'Contrato fictício','per_opening',$3) RETURNING id)
 INSERT INTO rumo.capacity_terms(contract_id,revision,plan_id,starts_on,ends_on,eligible_limit,registered,overage,reason,author_id)
 SELECT c.id,1,p.id,current_date-1,current_date+7,9,9,'prepurchase','Aceite fictício',$3 FROM p,c`, "Teste "+uuid(), org, account); err != nil {
		t.Fatal(err)
	}
	real := manage("POST", open, 200)
	if w := individualRequest(router, "GET", rehearsalPath, front, "", owner); w.Code != 404 {
		t.Fatal("resultado de teste continuou disponível após abertura")
	}
	checkClearedRehearsal(t, db, cycle)
	if real.ID != cycle || manage("POST", open, 200) != real {
		t.Fatal("abertura repetida alterou a identidade do convite")
	}
	survey(demo.Token, "", nil, 404)
	if restored := manage("POST", recoverLink, 200); restored.Token != "" {
		t.Fatal("convite de teste revogado reapareceu")
	}
	if err := json.Unmarshal([]byte(survey(real.Token, "", nil, 200)), &info); err != nil || info.Mode != "official" || len(info.Instrument.Additional) != 1 {
		t.Fatal("questionário oficial não congelado")
	}
	change["revision"] = current.DraftSettings.Revision + 1
	configure(409)
	if info.Instrument.Additional[0].Text != "Como melhorar o plantão?" {
		t.Fatal("pergunta revisada ausente na coleta oficial")
	}
	timeline := individualRequest(router, "GET", history, front, "", owner)
	if timeline.Code != 200 || !strings.Contains(timeline.Body.String(), "configured") || strings.Contains(timeline.Body.String(), "requestHash") || strings.Contains(timeline.Body.String(), real.Token) {
		t.Fatal("histórico de configuração e abertura divergente", timeline.Code)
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
	t.Run("agendamento_persistido", func(t *testing.T) {
		var scheduled, issuer string
		if err := db.QueryRow(ctx, `INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,purpose,eligible_count,response_deadline_at,matrix_size,settings,journey_edition)
            SELECT organization_id,instrument_version_id,'Agendamento de teste',purpose,eligible_count,response_deadline_at,matrix_size,settings,journey_edition FROM rumo.cycles WHERE id=$1 RETURNING id`, cycle).Scan(&scheduled); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count) SELECT organization_id,$2,sector_id,eligible_count FROM rumo.cycle_sectors WHERE cycle_id=$1`, cycle, scheduled); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(ctx, `SELECT identity_issuer FROM rumo.accounts WHERE id=$1`, account).Scan(&issuer); err != nil {
			t.Fatal(err)
		}
		desk = "/auth/organizations/" + org + "/cycles/" + scheduled + "/commands"
		schedule := func() string {
			cmd := issue("schedule")
			cmd["time"] = time.Now().Add(time.Minute).UTC()
			link := manage("POST", cmd, 200)
			survey(link.Token, "", nil, 404)
			return link.Token
		}
		schedulePool, err := individualPool(ctx, db, issuer)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(schedulePool.Close)
		scheduler := cycleSchedule{db: schedulePool, issuer: issuer}
		checkDue := func(wantState string, wantCharges int) {
			t.Helper()
			if _, err := db.Exec(ctx, `UPDATE rumo.cycles SET scheduled_start_at=clock_timestamp()-interval '1 minute' WHERE id=$1`, scheduled); err != nil {
				t.Fatal(err)
			}
			if _, err := scheduler.openNextScheduled(ctx); err != nil {
				t.Fatal(err)
			}
			var state string
			var debited int
			if err := db.QueryRow(ctx, `SELECT status,(SELECT COALESCE(sum(debited),0) FROM rumo.capacity_entries WHERE cycle_id=$1) FROM rumo.cycles WHERE id=$1`, scheduled).Scan(&state, &debited); err != nil || state != wantState || debited != wantCharges {
				t.Fatalf("agendador: estado=%s débito=%d erro=%v", state, debited, err)
			}
		}
		cancelled := schedule()
		manage("POST", issue("cancel-schedule"), 200)
		declined := schedule()
		checkDue("draft", 0)
		survey(declined, "", nil, 404)
		if _, err := db.Exec(ctx, `INSERT INTO rumo.capacity_terms(contract_id,revision,plan_id,starts_on,ends_on,eligible_limit,registered,overage,reason,author_id)
            SELECT t.contract_id,t.revision+1,t.plan_id,t.starts_on,t.ends_on,27,27,t.overage,'Ampliação fictícia',$2 FROM rumo.current_capacity_terms t JOIN rumo.capacity_contracts c ON c.id=t.contract_id WHERE c.organization_id=$1`, org, account); err != nil {
			t.Fatal(err)
		}
		active := schedule()
		checkDue("open", 9)
		survey(cancelled, "", nil, 404)
		survey(declined, "", nil, 404)
		survey(active, "", nil, 200)
		manage("POST", issue("suspend"), 200)
		// Move the entire opening window into the past while respecting database constraints.
		if _, err := db.Exec(ctx, `UPDATE rumo.cycles SET scheduled_start_at=now()-interval '3 hours',opened_at=now()-interval '2 hours',response_deadline_at=now()-interval '1 hour' WHERE id=$1`, scheduled); err != nil {
			t.Fatal(err)
		}
		manage("POST", issue("resume"), 409)
		extend := issue("extend")
		extend["time"] = time.Now().Add(time.Hour).UTC()
		manage("POST", extend, 200)
		manage("POST", issue("resume"), 200)
		survey(active, "", nil, 200)
		// Six valid submissions and one excluded response with all four signals.
		form["open"] = map[string]string{info.Instrument.Open[0].ID: "Texto reservado fictício sobre o ritmo"}
		for i := 0; i < 6; i++ {
			form["key"] = uuid()
			survey(active, "/submissions", form, 204)
		}
		for k := range answers {
			answers[k] = 1
		}
		form["key"] = uuid()

		survey(active, "/submissions", form, 204)
		manage("POST", issue("close"), 200)
		var follow string
		if err := db.QueryRow(ctx, `INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,purpose,eligible_count,response_deadline_at,matrix_size,settings,journey_edition)
            SELECT organization_id,instrument_version_id,'Reavaliação fictícia',purpose,eligible_count,now()+interval '2 days',matrix_size,settings,journey_edition FROM rumo.cycles WHERE id=$1 RETURNING id`, scheduled).Scan(&follow); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count) SELECT organization_id,$2,sector_id,eligible_count FROM rumo.cycle_sectors WHERE cycle_id=$1`, scheduled, follow); err != nil {
			t.Fatal(err)
		}
		desk = "/auth/organizations/" + org + "/cycles/" + follow + "/commands"
		next := manage("POST", issue("open"), 200)
		answers["1A"] = 0
		delete(form, "open")
		for range 6 {
			form["key"] = uuid()
			survey(next.Token, "/submissions", form, 204)
		}
		manage("POST", issue("close"), 200)

		t.Run("revisao_e_liberacoes", func(t *testing.T) {
			exerciseIndividualAssessment(t, db, router, issuer, front, org, scheduled, cycle, follow, owner, signIn)
		})
	})

}
