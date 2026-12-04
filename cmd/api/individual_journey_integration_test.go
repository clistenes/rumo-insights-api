//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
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

func exerciseJourney(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org string, one, two *http.Cookie) {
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
		t.Run("decisao_preventiva", func(t *testing.T) {
			plan := "/auth/organizations/" + org + "/plans/" + cycle + "/prevention"
			var v preventionView
			if err := json.Unmarshal(check("GET", plan, "", one, 200).Body.Bytes(), &v); err != nil || len(v.Library) != 104 {
				t.Fatal("catálogo preventivo incompleto")
			}
			var measure string
			if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()::text`).Scan(&measure); err != nil {
				t.Fatal(err)
			}
			input := measureDecision{Recommendation: v.Library[0].ID, Decision: "adapt", Title: "Passagem de turno assistida", Justification: "Adequação ao setor fictício"}
			input.ID.Scan(measure)
			var preliminary pgtype.UUID
			preliminary.Scan(id)
			input.Preliminary = &preliminary
			send := func(c *http.Cookie, want int) {
				t.Helper()
				b, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				check("POST", plan+"/decisions", string(b), c, want)
			}
			send(one, 204)
			send(one, 204)
			input.Title = "Outra medida incompatível"
			send(two, 409)
			input.Revision = 1
			input.Decision = "defer"
			input.Justification = "Aguardando definição da escala"
			send(two, 204)
			if err := json.Unmarshal(check("GET", plan, "", one, 200).Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			var measures []struct {
				ID, Location, Title string
				Recommendation      recommendation
				History             []struct {
					Revision      int
					Title, Author string
				}
			}
			if err := json.Unmarshal(v.Measures, &measures); err != nil || len(measures) != 1 {
				t.Fatal("medida ausente")
			}
			m := measures[0]
			if m.Location != "Setor de teste" || m.Recommendation != v.Library[0] || m.Title != v.Library[0].Title || len(m.History) != 2 || m.History[1].Title != "Passagem de turno assistida" || m.History[1].Author == "" {
				t.Fatal("origem, recomendação ou primeira decisão alteradas")
			}
		})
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
	t.Run("rascunho_em_dois_dispositivos", func(t *testing.T) {
		draftPath := "/drafts/1.4"
		readDraft := func(cookie *http.Cookie) journeyDraft {
			t.Helper()
			var d journeyDraft
			if err := json.Unmarshal(request("GET", draftPath, "", cookie, 200).Body.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
			return d
		}
		fields := `"fields":{"activity":"1.4","revision":0,"status":"completed","note":"Rascunho sem data de conclusão"}`
		save := `{"action":"save","revision":0,` + fields + `}`
		request("POST", draftPath, save, one, 200)
		request("POST", draftPath, save, one, 200)
		if d := readDraft(two); d.Revision != 1 || d.Fields == nil || d.Fields.Status != "completed" {
			t.Fatal("rascunho não recuperado")
		}
		request("POST", draftPath, strings.Replace(save, "Rascunho sem data", "Outra versão", 1), two, 409)
		request("POST", draftPath, `{"action":"publish","revision":1,`+fields+`}`, two, 400)
		publish := `{"action":"publish","revision":1,"fields":{"activity":"1.4","revision":0,"status":"underway","note":"Dados conferidos"}}`
		request("POST", draftPath, publish, two, 200)
		request("POST", draftPath, publish, two, 200)
		if d := readDraft(one); d.Revision != 2 || d.Fields != nil {
			t.Fatal("rascunho não encerrado no registro oficial")
		}
		var n int
		if err := db.QueryRow(t.Context(), `SELECT count(*) FROM rumo.journey_updates WHERE cycle_id=$1 AND activity='1.4'`, cycle).Scan(&n); err != nil || n != 1 {
			t.Fatal("publicação ausente ou duplicada")
		}
	})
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
	t.Run("adaptacao_por_ciclo", func(t *testing.T) {
		var task string
		if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()`).Scan(&task); err != nil {
			t.Fatal(err)
		}
		change := journeyStructureChange{Stage: "Preparar e planejar", Activity: task, Action: "save", Name: "Visitar a unidade", Guide: "Registrar a visita.", Evidence: "Ata", Revision: 0}
		send := func(c *http.Cookie, want int) {
			t.Helper()
			b, err := json.Marshal(change)
			if err != nil {
				t.Fatal(err)
			}
			request("POST", "/structure", string(b), c, want)
		}
		send(one, 204)
		send(two, 409)
		change.Revision = 1
		change.Action = "up"
		change.Activity = "1.2"
		send(two, 204)
		var result struct {
			Total, StructureRevision int
			Next                     struct{ ID string }
			Stages                   []adaptiveStage
			Activities               []adaptiveTask
		}
		if err := json.Unmarshal(request("GET", "", "", one, 200).Body.Bytes(), &result); err != nil || result.Total != 41 || result.StructureRevision != 2 || result.Next.ID != "1.2" || len(result.Stages) != 8 || result.Stages[0].Outcome == "" {
			t.Fatal("adaptação não conciliou etapas, total e próxima atividade")
		}
		var present bool
		for _, a := range result.Activities {
			if a.ID == task && a.Complementary && a.Guide == change.Guide {
				present = true
			}
		}
		if !present {
			t.Fatal("atividade complementar ausente")
		}
		desk := strings.TrimSuffix(path, "/journey")
		overview := individualRequest(router, "GET", desk, front, "", two)
		var panel struct {
			Journey struct {
				Total int
				Next  struct{ ID string }
			}
		}
		if err := json.Unmarshal(overview.Body.Bytes(), &panel); err != nil || overview.Code != 200 || panel.Journey.Total != 41 || panel.Journey.Next.ID != "1.2" {
			t.Fatal("painel divergente da jornada adaptada")
		}
		change.Revision = 2
		change.Action = "save"
		change.Activity = "1.1"
		send(one, 400)
	})
	t.Run("atualizacoes_entre_acessos", func(t *testing.T) {
		type visit struct {
			Receive bool
			Updates []struct{ Event, At, Author string }
		}
		readVisit := func(c *http.Cookie) visit {
			t.Helper()
			var v visit
			if err := json.Unmarshal(request("POST", "/visit", "", c, 200).Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		responses := make(chan *httptest.ResponseRecorder, 2)
		for i := 0; i < 2; i++ {
			go func() { responses <- individualRequest(router, "POST", path+"/visit", front, "", one) }()
		}
		a, b := <-responses, <-responses
		if a.Code != 200 || b.Code != 200 || a.Body.String() != b.Body.String() {
			t.Fatalf("primeira visita simultânea: %d %d", a.Code, b.Code)
		}
		initial := readVisit(one)
		if len(initial.Updates) != 3 || initial.Updates[0].Author == "" || initial.Updates[0].At == "" || initial.Receive {
			t.Fatal("atualizações sem autoria, data ou limite")
		}
		request("POST", "/preference", `{"receive":true}`, one, 204)
		request("POST", "/structure", `{"stage":"Preparar e planejar","activity":"1.2","revision":2,"action":"down"}`, one, 204)
		newer := readVisit(two)
		if !newer.Receive || len(newer.Updates) != 1 || newer.Updates[0].Event != "journey.structure_updated" {
			t.Fatal("o segundo dispositivo não respeitou o último acesso da conta")
		}
		same := readVisit(one)
		if len(same.Updates) != 3 || same.Updates[0] != initial.Updates[0] || !same.Receive {
			t.Fatal("a consulta de outra sessão alterou os avisos desta visita")
		}
	})

	t.Run("resumos_do_programa", func(t *testing.T) {
		var first, second string
		if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid(),gen_random_uuid()`).Scan(&first, &second); err != nil {
			t.Fatal(err)
		}
		request("POST", "/coordinator", `{"coordinator":"Coordenação A","revision":0}`, one, 204)
		issue := func(id string, c *http.Cookie) programSummary {
			t.Helper()
			var d programSummary
			if err := json.Unmarshal(request("POST", "/summaries", `{"id":"`+id+`"}`, c, 200).Body.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
			return d
		}
		d := issue(first, one)
		if d.Total != 41 || len(d.Activities) != 41 || d.Coordinator != "Coordenação A" {
			t.Fatal("resumo divergente da Jornada")
		}
		pdf := func(id string) string {
			t.Helper()
			w := individualRequest(router, "GET", strings.TrimSuffix(path, "/journey")+"/summary/"+id, front, "", two)
			if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF-") {
				t.Fatal("resumo PDF ausente")
			}
			return w.Body.String()
		}
		saved := pdf(first)
		t.Run("entrega_do_resumo_e_designacao", func(t *testing.T) {
			exerciseIndividualJourneyMail(t, db, router, issuer, front, org, cycle, first, saved, one)
		})
		request("POST", "/coordinator", `{"coordinator":"Atribuição antiga","revision":0}`, two, 409)
		request("POST", "/coordinator", `{"coordinator":"Coordenação B","revision":1}`, two, 204)
		if issue(first, two).Coordinator != "Coordenação A" || issue(second, two).Coordinator != "Coordenação B" || pdf(first) != saved || pdf(second) == saved {
			t.Fatal("repetição ou reemissão modificou o original")
		}
		var versions []struct{ ID, Author string }
		if err := json.Unmarshal(request("GET", "/summaries", "", two, 200).Body.Bytes(), &versions); err != nil || len(versions) != 2 || versions[1].ID != first || versions[1].Author == "" {
			t.Fatal("histórico de emissões divergente")
		}
		if !strings.Contains(request("GET", "/summaries/"+first, "", one, 200).Body.String(), "Coordenação A") {
			t.Fatal("prévia histórica divergente do original")
		}
	})

}

func exerciseTeamJourney(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org, cycle string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	subject := loginRandom()
	var member string
	if err := db.QueryRow(t.Context(), `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Integrante da Jornada') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'journey_member' FROM a RETURNING account_id`, org, issuer, subject).Scan(&member); err != nil {
		t.Fatal(err)
	}
	session := signIn(subject, false, 303)
	client := "/auth/organizations/" + org
	list := client + "/journeys"
	journey := list + "/" + cycle
	settings := client + "/dashboard/" + cycle + "/journey/permissions"
	call := func(method, path, body string, cookie *http.Cookie, want int) string {
		t.Helper()
		w := individualRequest(router, method, path, front, body, cookie)
		if w.Code != want {
			t.Fatalf("%s %s: %d, esperava %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	call("POST", strings.TrimSuffix(settings, "/permissions")+"/structure", `{"action":"up","stage":"Preparar e planejar","activity":"1.2"}`, session, 404)
	if _, err := db.Exec(t.Context(), `INSERT INTO rumo.cycle_events(organization_id,cycle_id,event_type) VALUES($1,$2,'preliminary.recorded'),($1,$2,'journey.activity_updated')`, org, cycle); err != nil {
		t.Fatal(err)
	}
	v := call("POST", journey+"/visit", "", session, 200)
	if strings.Contains(v, "preliminary.recorded") || !strings.Contains(v, "journey.activity_updated") {
		t.Fatal("avisos do integrante fora do escopo")
	}
	post := func(mode string, rev int, ids []string) {
		t.Helper()
		payload, err := json.Marshal(map[string]any{"mode": mode, "revision": rev, "accounts": ids, "activity": "1.1"})
		if err != nil {
			t.Fatal(err)
		}
		call("POST", settings, string(payload), owner, 204)
	}
	if !strings.Contains(call("GET", list, "", session, 200), cycle) {
		t.Fatal("o ciclo não aparece para o integrante")
	}
	if !strings.Contains(call("GET", settings, "", owner, 200), member) {
		t.Fatal("integrante ausente na administração")
	}
	call("GET", settings, "", session, 404)
	call("GET", client+"/dashboard/"+cycle+"/preliminary", "", session, 404)
	payload := `{"activity":"1.1","status":"underway","revision":0}`
	call("POST", journey+"/activities", payload, session, 404)
	read := func(want bool) {
		t.Helper()
		var j struct {
			Summary    any
			Activities []struct {
				ID       string
				Editable bool
			}
		}
		if err := json.Unmarshal([]byte(call("GET", journey, "", session, 200)), &j); err != nil || j.Summary != nil || len(j.Activities) != 1 || j.Activities[0].Editable != want {
			t.Fatal("projeção indevida para o integrante", err)
		}
	}
	read(false)
	var fileID string
	if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()::text`).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	original := journey + "/evidence/" + fileID
	attachment := `{"activity":"1.1","id":"` + fileID + `","file":{"name":"ata-teste.txt","data":"QXRhIGZpY3RpY2lh"}}`
	call("POST", journey+"/evidence", attachment, session, 404)
	post("assigned", 0, []string{member})
	read(true)
	call("POST", journey+"/evidence", attachment, session, 204)
	call("POST", journey+"/evidence", attachment, session, 204)
	if call("GET", original, "", session, 200) != "Ata ficticia" {
		t.Fatal("conteúdo do original divergente")
	}
	if !strings.Contains(call("GET", journey+"/evidence", "", session, 200), fileID) {
		t.Fatal("faltou o vínculo da evidência")
	}
	call("POST", journey+"/activities", payload, session, 204)
	draft := `{"action":"save","revision":0,"fields":{"activity":"1.1","revision":1,"status":"underway","note":"Anotação individual"}}`
	call("POST", journey+"/drafts/1.1", draft, session, 200)
	if strings.Contains(call("GET", client+"/dashboard/"+cycle+"/journey/drafts/1.1", "", owner, 200), "Anotação individual") {
		t.Fatal("administração leu o rascunho de outra pessoa")
	}
	post("assigned", 1, []string{})
	call("GET", journey+"/drafts/1.1", "", session, 404)
	call("GET", original, "", session, 404)
	if strings.Contains(call("GET", journey+"/evidence", "", session, 200), fileID) {
		t.Fatal("lista manteve evidência após retirada")
	}
	if call("GET", client+"/dashboard/"+cycle+"/journey/evidence/"+fileID, "", owner, 200) != "Ata ficticia" {
		t.Fatal("original ausente para a administração")
	}
	read(false)
	payload = `{"activity":"1.1","status":"underway","revision":1,"note":"Acompanhamento"}`
	call("POST", journey+"/activities", payload, session, 404)
	post("all", 2, []string{})
	read(true)
	call("POST", journey+"/activities", payload, session, 204)
	var author string
	if err := db.QueryRow(t.Context(), `SELECT author_id FROM rumo.journey_updates WHERE cycle_id=$1 AND activity='1.1' AND revision=2`, cycle).Scan(&author); err != nil || author != member {
		t.Fatal("autoria do integrante incorreta")
	}
	post("admin", 3, []string{})
	read(false)
	call("POST", journey+"/activities", payload, session, 404)
	if _, err := db.Exec(t.Context(), `UPDATE rumo.access_grants SET revoked_at=now() WHERE organization_id=$1 AND account_id=$2`, org, member); err != nil {
		t.Fatal(err)
	}
	call("GET", list, "", session, 401)
}
