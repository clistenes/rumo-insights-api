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

func exerciseIndividualAssessment(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org, cycle, protected, follow string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	subject := loginRandom()
	var reviewerID string
	if err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Revisão técnica fictícia') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'cycle_reviewer' FROM a RETURNING account_id`, org, issuer, subject).Scan(&reviewerID); err != nil {
		t.Fatal(err)
	}
	signIn(subject, false, 401)
	reviewer := signIn(subject, true, 303)
	root := "/auth/organizations/" + org
	path := root + "/cycles/" + cycle + "/assessment"
	call := func(method, url string, session *http.Cookie, body any, want int) string {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		w := individualRequest(router, method, url, front, string(data), session)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d esperava %d: %s", method, url, w.Code, want, w.Body)
		}
		if strings.Contains(w.Body.String(), "Texto reservado fictício") {
			t.Fatal("texto aberto na apuração agregada")
		}
		return w.Body.String()
	}
	view := func(session *http.Cookie) assessmentView {
		t.Helper()
		var v assessmentView
		if err := json.Unmarshal([]byte(call("GET", path, session, nil, 200)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	release := func(session *http.Cookie, kind string, on bool, want int) {
		t.Helper()
		call("POST", path+"/release", session, map[string]any{"kind": kind, "release": on}, want)
	}
	call("GET", path, nil, nil, 401)
	if !strings.Contains(call("GET", root+"/assessments", reviewer, nil, 200), cycle) {
		t.Fatal("ciclo oficial ausente da lista do revisor")
	}
	var small assessmentView
	smallPath := root + "/cycles/" + protected + "/assessment"
	if err := json.Unmarshal([]byte(call("GET", smallPath, reviewer, nil, 200)), &small); err != nil || small.Participation != nil || len(small.Actions)+len(small.Scopes) != 0 {
		t.Fatal("base pequena revelou quantitativos ou tipo de relato")
	}
	call("POST", smallPath+"/release", reviewer, map[string]any{"kind": "survey_results", "release": true}, 409)
	var dashboard struct{ HasReport bool }
	if err := json.Unmarshal([]byte(call("GET", root+"/dashboard/"+cycle, owner, nil, 200)), &dashboard); err != nil || !dashboard.HasReport {
		t.Fatal("o aviso geral não chegou ao painel antes da liberação da matriz")
	}
	initial := view(owner)
	if len(initial.Scopes) != 0 || initial.Participation != nil || len(initial.Actions) != 4 || initial.Version != nativeMethodVersion {
		t.Fatalf("liberação inicial indevida ou encaminhamentos ausentes: escopos=%d ações=%d versão=%q", len(initial.Scopes), len(initial.Actions), initial.Version)
	}
	technical := view(reviewer)
	if technical.Participation == nil || technical.Participation.Valid != 6 || technical.Participation.Excluded != 1 || len(technical.Scopes) == 0 || len(technical.Scopes[0].Risks) == 0 {
		t.Fatal("apuração técnica divergente")
	}
	rh, rhID := inviteCycleMonitor(t, db, call, issuer, root, cycle, protected, owner, signIn)
	monitor := root + "/participation/" + cycle
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), false, 0)
	release(owner, "survey_results", true, 404)
	release(reviewer, "survey_results", true, 204)
	release(reviewer, "survey_results", true, 204)
	partial := view(owner)
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), true, 0)
	if !partial.Release["survey_results"] || partial.Release["risk_matrix"] || len(partial.Scopes[0].Risks) != 0 || len(partial.Scopes[0].Indicators) == 0 {
		t.Fatal("produtos não foram liberados separadamente")
	}
	release(reviewer, "risk_matrix", true, 204)
	matrixLink := func(want bool) {
		t.Helper()
		var overview struct{ MatrixReleased, MatrixLinkAvailable bool }
		if err := json.Unmarshal([]byte(call("GET", root+"/dashboard/"+cycle, owner, nil, 200)), &overview); err != nil ||
			(overview.MatrixReleased && overview.MatrixLinkAvailable) != want {
			t.Fatal("atalho do painel divergente da liberação técnica", err)
		}
	}
	matrixLink(true)
	risk := technical.Scopes[0].Risks[0]
	review := map[string]any{"sector": "", "hazard": risk.Name, "level": risk.Level, "source": "Observação direta", "justification": "Conferência de teste", "evidence": "Visita fictícia", "revision": 0}
	call("POST", path+"/reviews", reviewer, review, 204)
	call("POST", path+"/reviews", reviewer, review, 409)
	if view(owner).Release["risk_matrix"] || !view(owner).Release["survey_results"] {
		t.Fatal("revisão não retirou somente a matriz")
	}
	matrixLink(false)
	fields := map[string]string{"source": "Visita", "circumstances": "Troca de turno", "activities": "Recepção", "groups": "Equipe fictícia", "harm": "Descrição fictícia", "controls": "Escala da equipe", "evidence": "Registro da visita"}
	entry := map[string]any{"sector": "", "hazard": risk.Name, "revision": 0, "fields": fields}
	call("POST", path+"/inventory", reviewer, entry, 204)
	release(reviewer, "risk_matrix", true, 204)
	published := view(owner)
	if len(published.Inventory) != 1 || len(published.Reviews) != 1 || len(published.MatrixLegend) == 0 {
		t.Fatal("inventário e revisão publicados ausentes")
	}
	html := call("GET", path+"/export/tecnico", owner, nil, 200)
	if !strings.Contains(html, "Troca de turno") || strings.Contains(html, "· demonstração") {
		t.Fatal("extrato técnico divergente")
	}
	call("POST", path+"/reprocess", reviewer, nil, 204)
	act := initial.Actions[0]
	actionPath := path + "/actions/" + act.ID
	completion := map[string]any{"responsible": "Equipe fictícia", "measure": "Acompanhar a medida", "revision": act.Revision, "complete": true,
		"evidence": map[string]any{"name": "aceite.txt", "data": []byte("Evidência do teste")}}
	call("POST", actionPath, reviewer, completion, 404)
	call("POST", actionPath, owner, completion, 204)
	if call("GET", actionPath+"/evidence", owner, nil, 200) != "Evidência do teste" {
		t.Fatal("anexo divergente")
	}
	docs := root + "/dashboard/" + cycle + "/documents"
	call("POST", docs+"/pathway", owner, map[string]any{"pathway": "pgr", "revision": 0}, 204)
	var aep, annex string
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid(),gen_random_uuid()`).Scan(&aep, &annex); err != nil {
		t.Fatal(err)
	}
	create := map[string]any{"id": annex, "pathwayRevision": 1}
	call("POST", docs+"/inventory", owner, create, 409)
	call("POST", docs+"/aep", owner, map[string]any{"id": aep, "pathwayRevision": 1, "title": "AEP de teste", "file": map[string]any{"name": "aep.txt", "data": []byte("Enquadramento fictício")}}, 204)
	call("POST", docs+"/inventory", reviewer, create, 404)
	call("POST", docs+"/inventory", owner, create, 204)
	call("POST", docs+"/inventory", owner, create, 204)
	for format, part := range map[string]string{"docx": "word/document.xml", "xlsx": "xl/worksheets/sheet1.xml"} {
		raw := call("GET", docs+"/"+annex+"/"+format, owner, nil, 200)
		z, err := zip.NewReader(strings.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open(part)
		if err != nil {
			t.Fatal(err)
		}
		xml, err := io.ReadAll(f)
		f.Close()
		if err != nil || !strings.Contains(string(xml), "Troca de turno") {
			t.Fatalf("anexo %s sem a caracterização", format)
		}
	}
	t.Run("gestao_continua", func(t *testing.T) {
		exerciseIndividualMonitoring(t, db, call, issuer, root, org, cycle, follow, protected, owner, reviewer, signIn)
	})

	var derived []string
	t.Run("relatorios_e_devolutiva", func(t *testing.T) {
		derived = exerciseIndividualReports(t, db, call, issuer, org, strings.TrimSuffix(path, "/assessment"), docs, reviewer, owner, signIn, act.ID)
	})
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), true, 2)
	pdf := func(id string) string { return monitor + "/reports/" + id + "/pdf" }
	call("GET", pdf(annex), rh, nil, 404)
	call("GET", pdf(aep), rh, nil, 404)
	if len(derived) != 3 {
		t.Fatal("faltaram os dois relatórios e a devolutiva no teste de RH")
	}
	call("GET", pdf(derived[2]), rh, nil, 404) // Worker feedback is not a signed report.
	for _, id := range derived[:2] {
		if call("GET", pdf(id), rh, nil, 200) != call("GET", docs+"/"+id+"/pdf", owner, nil, 200) {
			t.Fatal("PDF do RH divergiu do original assinado")
		}
		call("GET", root+"/participation/"+protected+"/reports/"+id+"/pdf", rh, nil, 404)
		call("GET", docs+"/"+id+"/pdf", rh, nil, 404)
	}
	pubPath := strings.TrimSuffix(path, "/assessment") + "/reports/publication"
	call("POST", pubPath, reviewer, map[string]any{"document": derived[0], "revision": 1, "publish": false}, 204)
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), true, 1)
	call("GET", pdf(derived[0]), rh, nil, 404)
	call("POST", pubPath, reviewer, map[string]any{"document": derived[0], "revision": 2, "publish": true}, 204)
	call("POST", monitor+"/monitors", owner, map[string]any{"accountId": rhID, "revoke": true}, 204)
	call("GET", monitor, rh, nil, 404)
	call("GET", pdf(derived[0]), rh, nil, 404)
	call("POST", monitor+"/monitors", owner, map[string]any{"accountId": rhID}, 204)
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), true, 2)
	var historical string
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&historical); err != nil {
		t.Fatal(err)
	}
	verifyWithdrawn := exerciseIndividualPortability(t, router, call, front, root, cycle, derived[0], historical, owner, reviewer)

	release(reviewer, "risk_matrix", false, 204)
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), true, 0)
	call("GET", pdf(derived[0]), rh, nil, 404)
	verifyWithdrawn()
	for _, id := range derived {
		call("GET", docs+"/"+id+"/pdf", owner, nil, 404)
	}
	call("GET", docs+"/"+annex+"/docx", owner, nil, 404)
	if strings.Contains(call("GET", docs, owner, nil, 200), annex) {
		t.Fatal("pasta ofereceu inventário retirado")
	}
	release(reviewer, "survey_results", false, 204)
	checkMonitorView(t, call("GET", monitor, rh, nil, 200), false, 0)
	if withhold := view(owner); len(withhold.Scopes) > 0 || withhold.Participation != nil || len(withhold.Inventory) > 0 {
		t.Fatal("retirada manteve produção técnica acessível")
	}
	if strings.Contains(call("GET", path+"/export/tecnico", owner, nil, 200), "Troca de turno") {
		t.Fatal("extrato expôs matriz retirada")
	}
	t.Run("carteira_e_acesso_entre_empresas", func(t *testing.T) {
		exerciseIndividualPartner(t, db, call, issuer, org, cycle, path, owner, signIn, risk.Name, fields)
	})
	t.Run("escuta_privada", func(t *testing.T) { exercisePrivateListening(t, db, issuer, front, cycle, path, reviewer, owner) })
	t.Run("escuta_reservada", func(t *testing.T) { exerciseIndividualListening(t, call, path, reviewer, owner) })
	if _, err := db.Exec(ctx, `UPDATE rumo.access_grants SET revoked_at=now() WHERE account_id=$1`, reviewerID); err != nil {
		t.Fatal(err)
	}
	call("GET", path, reviewer, nil, 401)
}
