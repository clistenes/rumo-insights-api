//go:build rumo_oidc_test

package main

import (
	"encoding/csv"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualCommercial(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, cyclePath, docs, signed, feedback string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	var home, company, foreign, contract, existing, today, older, through string
	if err := db.QueryRow(ctx, `INSERT INTO rumo.organizations(kind,name) VALUES('rumo','Operação de teste') RETURNING id,gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&home, &company, &foreign, &contract); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id,(`+commercialDay+`)::text,(`+commercialDay+`-16)::text,(`+commercialDay+`+30)::text FROM rumo.capacity_contracts WHERE organization_id=$1`, org).Scan(&existing, &today, &older, &through); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `WITH o AS (INSERT INTO rumo.organizations(id,kind,name) VALUES($1,'client','Outro emissor fictício') RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) SELECT id,'Titular de outra instalação' FROM o RETURNING id)
        INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,'https://outro.example.test',$2 FROM p`, foreign, foreign); err != nil {
		t.Fatal(err)
	}
	login := func(role string) *http.Cookie {
		subject := loginRandom()
		if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,$3) RETURNING id),
            a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$4 FROM p RETURNING id)
            INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,$3 FROM a`, home, issuer, role, subject); err != nil {
			t.Fatal(err)
		}
		return signIn(subject, true, 303)
	}
	admin, finance := login("rumo_admin"), login("finance")
	t.Run("cadastro_da_cliente", func(t *testing.T) {
		exerciseCompanyProfile(t, db, call, issuer, finance, owner, signIn)
	})
	t.Run("biblioteca", func(t *testing.T) {
		exerciseIndividualLibrary(t, db, call, org, foreign, owner, login("library_curator"), finance)
	})
	t.Run("modulos", func(t *testing.T) { exerciseIndividualMenu(t, db, call, org, foreign, owner, admin, finance) })
	t.Run("identidade_contratada", func(t *testing.T) {
		const brand = "/auth/commercial/method-brand"
		call("GET", brand, finance, nil, 404)
		parties := call("GET", brand, admin, nil, 200)
		if !strings.Contains(parties, org) || strings.Contains(parties, foreign) {
			t.Fatal("partes contratantes fora do escopo")
		}
		term := map[string]any{"reference": "Condição fictícia do método", "starts": today, "ends": through, "showRumo": true, "showPrivate": true, "revision": 0}
		call("POST", brand+"/"+foreign, admin, term, 404)
		call("POST", brand+"/"+org, admin, term, 409)
		term["showPrivate"] = false
		original := call("GET", docs+"/"+signed+"/pdf", owner, nil, 200)
		call("POST", brand+"/"+org, admin, term, 204)
		call("POST", brand+"/"+org, admin, term, 409)
		journey := strings.TrimSuffix(docs, "/documents") + "/journey"
		var row struct{ ShowFarol bool }
		if err := json.Unmarshal([]byte(call("GET", journey, owner, nil, 200)), &row); err != nil || !row.ShowFarol {
			t.Fatal("marca contratada ausente na Jornada")
		}
		term["revision"], term["showRumo"] = 1, false
		call("POST", brand+"/"+org, admin, term, 204)
		if err := json.Unmarshal([]byte(call("GET", journey, owner, nil, 200)), &row); err != nil || row.ShowFarol || original != call("GET", docs+"/"+signed+"/pdf", owner, nil, 200) {
			t.Fatal("retirada da marca ou guarda do original incorreta")
		}
	})
	t.Run("edicoes_do_roteiro", func(t *testing.T) {
		exerciseIndividualEditions(t, db, call, issuer, org, home, today, owner, admin, finance, signIn)
	})
	const directory = "/auth/commercial/organizations"
	registration := map[string]any{"id": company, "kind": "client", "name": "Nova cliente de capacidade"}
	call("POST", directory, finance, registration, 404)
	first := call("POST", directory, admin, registration, 201)
	if call("POST", directory, admin, registration, 201) != first {
		t.Fatal("retentativa de cadastro divergente")
	}
	clients := call("GET", directory, finance, nil, 200)
	if !strings.Contains(clients, company) || !strings.Contains(clients, org) || strings.Contains(clients, foreign) {
		t.Fatal("lista comercial extrapolou a instalação ou omitiu cliente direta")
	}
	call("GET", directory, owner, nil, 404)
	call("GET", "/auth/organizations/"+foreign+"/capacity", finance, nil, 404)
	call("GET", cyclePath+"/assessment", finance, nil, 404)
	var plan struct{ ID string }
	if err := json.Unmarshal([]byte(call("POST", "/auth/commercial/plans", finance, map[string]string{"label": "Plano de teste " + company}, 201)), &plan); err != nil || plan.ID == "" {
		t.Fatal("plano comercial ausente")
	}
	capPath := "/auth/organizations/" + company + "/capacity"
	terms := map[string]any{"id": contract, "plan": plan.ID, "revision": 0, "limit": 10, "registered": 0, "basis": "per_opening", "reference": "Referência do aceite", "starts": today, "ends": through, "overage": "prepurchase", "reason": "Contratação fictícia"}
	call("POST", capPath, owner, terms, 404)
	call("POST", capPath, finance, terms, 204)
	call("POST", capPath, finance, terms, 204)
	terms["revision"] = 1
	terms["limit"] = 18
	call("POST", capPath, finance, terms, 204)
	var caps []struct{ Terms []struct{ Limit int } }
	if err := json.Unmarshal([]byte(call("GET", capPath, finance, nil, 200)), &caps); err != nil || len(caps) != 1 || len(caps[0].Terms) != 2 || caps[0].Terms[0].Limit != 18 {
		t.Fatal("histórico da capacidade divergente")
	}
	t.Run("tutoriais", func(t *testing.T) {
		exerciseIndividualHelp(t, db, call, org, company, foreign, plan.ID, owner, admin, finance)
	})
	t.Run("ficha_da_parceira", func(t *testing.T) {
		var partner, client, article string
		if err := db.QueryRow(ctx, `SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&partner, &client, &article); err != nil {
			t.Fatal(err)
		}
		const partners = "/auth/commercial/help-partners"
		const name = "Consultoria da ficha"
		call("POST", directory, admin, map[string]string{"kind": "partner", "name": name, "id": partner}, 201)
		call("POST", directory, admin, map[string]string{"kind": "client", "name": "Cliente reservada", "id": client}, 201)
		if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Consultor reservado') RETURNING id),
            a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$3,$4 FROM p RETURNING id),
            g AS (INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'partner_consultant' FROM a),
            link AS (INSERT INTO rumo.portfolio_assignments(partner_id,client_id,white_label) VALUES($1,$2,true) RETURNING id)
            INSERT INTO rumo.portfolio_seats(assignment_id,account_id,revision,access_mode,reason) SELECT link.id,a.id,1,'read','Teste da ficha' FROM link,a`,
			partner, client, issuer, loginRandom()); err != nil {
			t.Fatal(err)
		}
		call("POST", "/auth/commercial/method-brand/"+partner, admin, map[string]any{"reference": "Condição da parceira", "starts": today, "ends": through, "showPrivate": true}, 204)
		call("GET", partners, finance, nil, 404)
		call("GET", partners, owner, nil, 404)
		rows := call("GET", partners, admin, nil, 200)
		var cards []struct {
			ID, Name, Kind string
			Portfolio      struct{ Clients, Private int }
			Team           struct{ Consultants, Assigned int }
			Brand          struct {
				Starts, Ends string
				ShowPrivate  bool
			}
			Contracts []json.RawMessage
		}
		if err := json.Unmarshal([]byte(rows), &cards); err != nil || strings.Contains(rows, client) || strings.Contains(rows, "Cliente reservada") || strings.Contains(rows, "Consultor reservado") {
			t.Fatal("a ficha identificou uma cliente ou pessoa da equipe", err)
		}
		found := false
		for _, card := range cards {
			if card.ID == partner {
				found = card.Name == name && card.Kind == "partner" && card.Portfolio.Clients == 1 && card.Portfolio.Private == 1 &&
					card.Team.Consultants == 1 && card.Team.Assigned == 1 && card.Brand.Starts == today && card.Brand.Ends == through &&
					card.Brand.ShowPrivate && card.Contracts != nil && len(card.Contracts) == 0
			}
		}
		if !found || strings.Contains(call("GET", directory, admin, nil, 200), partner) {
			t.Fatal("ficha, seletor de parceiras ou separação de clientes diretas divergente")
		}
		content := helpContent{Title: "Tutorial da parceira", Description: "Exemplo", Transcript: "Comece pela carteira.", Language: "pt-BR", Version: "1"}
		call("POST", "/auth/commercial/help", admin, map[string]any{"id": article, "operation": "save", "category": "operational", "module": "ciclo", "audience": "all", "content": content, "partner": partner}, 204)
		if !strings.Contains(call("GET", "/auth/commercial/help", admin, nil, 200), partner) {
			t.Fatal("o tutorial não preservou a parceira selecionada")
		}
	})
	t.Run("autorizacoes_temporarias", func(t *testing.T) {
		exerciseTechnicalAccess(t, db, call, org, cyclePath, foreign, owner, admin, finance)
	})
	t.Run("avisos_e_destinatarios", func(t *testing.T) {
		exerciseIndividualNotices(t, db, call, issuer, company, contract, today, finance, signIn)
	})

	t.Run("diretorio_e_auditoria", func(t *testing.T) {
		type directoryResult struct {
			Total, Companies, Protected int
			Completed                   *int
			Items                       []struct {
				ID, Name  string
				Completed *int
			}
		}
		var dir directoryResult
		if err := json.Unmarshal([]byte(call("GET", "/auth/directory?size=1&q="+company, finance, nil, 200)), &dir); err != nil || dir.Total != 1 || len(dir.Items) != 1 || dir.Items[0].ID != company || dir.Items[0].Completed != nil || dir.Completed != nil {
			t.Fatal("cadastro financeiro ou contagem de questionários divergentes")
		}
		if foreignList := call("GET", "/auth/directory?q="+foreign, admin, nil, 200); strings.Contains(foreignList, foreign) {
			t.Fatal("cadastro de outra instalação na busca")
		}
		dir = directoryResult{}
		if err := json.Unmarshal([]byte(call("GET", "/auth/directory?q="+org, owner, nil, 200)), &dir); err != nil || dir.Completed == nil || *dir.Completed != 14 {
			t.Fatalf("total oficial da empresa divergente: %v %+v", err, dir)
		}
		scopes := call("GET", "/auth/audit/scopes", finance, nil, 200)
		if !strings.Contains(scopes, company) || strings.Contains(scopes, foreign) {
			t.Fatal("escopos de auditoria divergentes")
		}
		path := "/auth/organizations/" + company + "/audit"
		var timeline struct {
			Total int
			Items []auditRecord
		}
		filter := "?action=capacity.terms_recorded"
		if err := json.Unmarshal([]byte(call("GET", path+filter, finance, nil, 200)), &timeline); err != nil || timeline.Total != 2 || !strings.Contains(string(timeline.Items[0].Previous), "10") || !strings.Contains(string(timeline.Items[0].Current), "18") {
			t.Fatal("revisões do contrato não recuperadas na trilha", err)
		}
		csvFile := call("GET", path+"/export/csv"+filter, finance, nil, 200)
		rows, err := csv.NewReader(strings.NewReader(csvFile)).ReadAll()
		if err != nil || len(rows) != 3 || rows[1][9] != timeline.Items[0].Key || rows[2][9] != timeline.Items[1].Key {
			t.Fatal("CSV e consulta divergem")
		}
		if !strings.HasPrefix(call("GET", path+"/export/pdf"+filter, finance, nil, 200), "%PDF-") {
			t.Fatal("PDF inválido")
		}
		if strings.Contains(call("GET", "/auth/organizations/"+org+"/audit?action=assessment", finance, nil, 200), "cycle-") {
			t.Fatal("auditoria financeira mostrou eventos técnicos")
		}
		call("GET", path, owner, nil, 404)
		call("GET", "/auth/organizations/"+foreign+"/audit/export/csv", admin, nil, 404)
	})

	root := "/auth/organizations/" + org
	var request, foreignRequest string
	if err := db.QueryRow(ctx, `INSERT INTO rumo.cycle_requests(client_id,requested_by,id) SELECT $1,a.id,gen_random_uuid() FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE p.organization_id=$1 RETURNING id,gen_random_uuid()`, foreign).Scan(&foreignRequest, &request); err != nil {
		t.Fatal(err)
	}
	requestPath := root + "/cycle-requests"
	central := "/auth/commercial/cycle-requests"
	body := map[string]any{"id": request}
	call("POST", requestPath, finance, body, 404)
	firstRequest := call("POST", requestPath, owner, body, 202)
	if !strings.Contains(firstRequest, request) || call("POST", requestPath, owner, body, 202) != firstRequest {
		t.Fatal("pedido repetido sem protocolo estável")
	}
	queue := call("GET", central, finance, nil, 200)
	if !strings.Contains(queue, request) || strings.Contains(queue, foreignRequest) {
		t.Fatal("fila comercial incorreta")
	}
	call("POST", central+"/"+foreignRequest+"/receive", finance, nil, 404)
	call("POST", central+"/"+request+"/receive", owner, nil, 404)
	call("POST", central+"/"+request+"/receive", finance, nil, 204)
	call("POST", central+"/"+request+"/receive", finance, nil, 204)
	call("POST", requestPath+"/"+request+"/withdraw", owner, nil, 409)
	if !strings.Contains(call("GET", requestPath, owner, nil, 200), "received") {
		t.Fatal("cliente não recuperou o recebimento")
	}

	t.Run("proposta_e_catalogo", func(t *testing.T) {
		var offer, quote, stale string
		if err := db.QueryRow(ctx, `SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&offer, &quote, &stale); err != nil {
			t.Fatal(err)
		}
		sellers := "/auth/commercial/sellers"
		catalog := sellers + "/" + home + "/offers"
		if !strings.Contains(call("GET", sellers, finance, nil, 200), home) {
			t.Fatal("vendedor ausente")
		}
		call("GET", catalog, owner, nil, 404)
		item := map[string]any{"id": offer, "revision": 0, "label": "Avaliação de teste", "description": "Entrega de avaliação fictícia", "kind": "evaluation", "unit": "evaluation", "plan": plan.ID, "cents": 5000, "starts": today, "ends": through, "available": true}
		call("POST", catalog, finance, item, 204)
		quotes := root + "/quotes"
		if !strings.Contains(call("GET", quotes, finance, nil, 200), offer) || strings.Contains(call("GET", quotes, owner, nil, 200), offer) {
			t.Fatal("catálogo fora do perfil comercial")
		}
		line := map[string]any{"offer": offer, "revision": 1, "quantity": 2, "cents": 5000, "discount": 1000}
		proposal := map[string]any{"id": quote, "seller": home, "reference": "Proposta sintética", "valid": through, "lines": []any{line}}
		call("POST", quotes, owner, proposal, 404)
		first := call("POST", quotes, finance, proposal, 201)
		if call("POST", quotes, finance, proposal, 201) != first || !strings.Contains(first, quote) {
			t.Fatal("proposta duplicada")
		}
		item["revision"] = 1
		item["cents"] = 6500
		call("POST", catalog, finance, item, 204)
		proposal["id"] = stale
		call("POST", quotes, finance, proposal, 409)
		history := call("GET", quotes, owner, nil, 200)
		if !strings.Contains(history, quote) || !strings.Contains(history, `"total": 9000`) && !strings.Contains(history, `"total":9000`) || strings.Contains(history, stale) {
			t.Fatal("preço original da proposta não preservado")
		}
		decision := map[string]string{"state": "accepted"}
		call("POST", quotes+"/"+quote, finance, decision, 404)
		call("POST", quotes+"/"+quote, owner, decision, 204)
		call("POST", quotes+"/"+quote, owner, decision, 204)
		call("POST", quotes+"/"+quote, finance, map[string]string{"state": "withdrawn"}, 409)
		call("GET", "/auth/organizations/"+foreign+"/quotes", finance, nil, 404)
	})

	channel := root + "/channel"
	term := map[string]any{"revision": 0, "enabled": true, "starts": today, "ends": through, "reference": "Contratação fictícia do canal"}
	call("POST", channel+"/terms", owner, term, 404)
	call("POST", channel+"/terms", finance, term, 204)
	cfg := map[string]any{"label": "Canal fictício", "url": "https://canal.example.test/empresa", "service": "company", "revision": 0, "entitlement": 1, "enabled": true}
	call("POST", channel, finance, cfg, 404)
	call("POST", channel, owner, cfg, 204)
	if strings.Contains(call("GET", channel, finance, nil, 200), "canal.example.test") || !strings.Contains(call("GET", cyclePath+"/assessment", owner, nil, 200), "canal.example.test") {
		t.Fatal("canal da cliente fora do escopo esperado")
	}
	logo := root + "/report-logo"
	call("POST", logo, finance, map[string]any{"revision": 0, "image": rumoReportLogo}, 404)
	call("POST", logo, owner, map[string]any{"revision": 0, "image": rumoReportLogo}, 204)
	call("POST", logo, owner, map[string]any{"revision": 0, "remove": true}, 409)
	call("POST", logo, owner, map[string]any{"revision": 1, "remove": true}, 204)
	state := root + "/contract-access"
	event := map[string]any{"contract": existing, "revision": 0, "state": "arrears", "effective": older, "reason": "Atraso fictício de dezesseis dias"}
	call("POST", state, owner, event, 404)
	call("POST", state, finance, event, 204)
	if !strings.Contains(call("GET", state, owner, nil, 200), "signed_only") {
		t.Fatal("acesso residual aos assinados não ativado")
	}
	call("GET", cyclePath+"/assessment", owner, nil, 404)
	call("GET", docs, owner, nil, 404)
	call("GET", requestPath, owner, nil, 404)
	residual := call("GET", root+"/signed-documents", owner, nil, 200)
	if !strings.Contains(residual, signed) || strings.Contains(residual, feedback) {
		t.Fatal("lista residual de assinados incorreta")
	}
	cycle := cyclePath[strings.LastIndex(cyclePath, "/")+1:]
	call("GET", root+"/signed-documents/"+cycle+"/"+signed+"/pdf", owner, nil, 200)
	call("GET", root+"/signed-documents/"+cycle+"/"+feedback+"/pdf", owner, nil, 404)
	event["revision"] = 1
	event["state"] = "active"
	event["effective"] = today
	call("POST", state, finance, event, 204)
	call("GET", cyclePath+"/assessment", owner, nil, 200)
}
