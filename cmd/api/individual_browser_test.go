//go:build rumo_oidc_test

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Started by tests/navegador_individual.py with two ports published only on host loopback.
func TestBrowserInstallation(t *testing.T) {
	directory := os.Getenv("RUMO_BROWSER_DIR")
	if directory == "" {
		t.Skip("aceite opcional de navegador")
	}
	configureTestPortabilityKey(t)
	server := func(port string, handler http.Handler) (string, *httptest.Server) {
		t.Helper()
		number, err := strconv.Atoi(port)
		if err != nil || number < 1024 || number > 65535 {
			t.Fatal("porta de teste inválida")
		}
		s := httptest.NewUnstartedServer(handler)
		s.Listener.Close()
		s.Listener, err = net.Listen("tcp", ":"+port)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return "https://127.0.0.1:" + port, s
	}
	router := chi.NewRouter()
	var dropped atomic.Bool
	dropReceipt := os.Getenv("RUMO_BROWSER_DROP_RECEIPT") == "1"
	api, backend := server(os.Getenv("RUMO_BROWSER_API_PORT"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Synthetic rehearsal answers must not consume the single lost receipt
		// intended for the browser's first official submission.
		if dropReceipt && r.Header.Get("X-Rumo-Rehearsal") != "1" && r.Method == http.MethodPost && r.URL.Path == "/survey/submissions" && dropped.CompareAndSwap(false, true) {
			receipt := httptest.NewRecorder()
			router.ServeHTTP(receipt, r)
			if receipt.Code != http.StatusNoContent {
				t.Errorf("primeiro envio do navegador retornou HTTP %d", receipt.Code)
			}
			// Simulate a gateway that loses the upstream receipt after the write.
			w.Header().Set("Access-Control-Allow-Origin", receipt.Header().Get("Access-Control-Allow-Origin"))
			http.Error(w, "A confirmação do envio não chegou. Tente novamente.", http.StatusBadGateway)
			return
		}
		router.ServeHTTP(w, r)
	}))
	front, frontend := server(os.Getenv("RUMO_BROWSER_FRONT_PORT"), http.FileServer(http.Dir(filepath.Join(directory, "out"))))
	callback := api + "/auth/callback"
	provider := newLocalProviderFor(t, callback, api+"/test-authorize")
	subject := loginRandom()
	pool, err := pgxpool.New(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	pkg, err := currentNativePackage()
	if err != nil {
		t.Fatal(err)
	}
	var org, actor, cycle string
	err = pool.QueryRow(t.Context(), `WITH o AS (INSERT INTO rumo.organizations(kind,name) VALUES('client','Empresa do aceite no navegador') RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) SELECT id,'Administração de teste' FROM o RETURNING id,organization_id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$1,$2 FROM p RETURNING id),
        g AS (INSERT INTO rumo.access_grants(account_id,organization_id,role_code)
          SELECT a.id,p.organization_id,role FROM a,p,unnest(ARRAY['client_admin','cycle_reviewer']) role)
        SELECT o.id,a.id,gen_random_uuid() FROM o,a`, provider.URL, subject).Scan(&org, &actor, &cycle)
	if err != nil {
		t.Fatal(err)
	}
	// A separately identified, synthetic edition is confined to this ephemeral test issuer.
	_, err = pool.Exec(t.Context(), `WITH i AS (INSERT INTO rumo.instruments(code,name) VALUES($1,'Instrumento de teste do navegador') RETURNING id),
        v AS (INSERT INTO rumo.instrument_versions(instrument_id,version,definition,published_at) SELECT id,$2,$3::jsonb || jsonb_build_object('packageDigest',$4::text),now() FROM i RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) VALUES($5,'Revisão fictícia do navegador') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$6,$1 FROM p RETURNING id),
        archive AS (INSERT INTO rumo.native_method_packages(digest,archive) VALUES($4,$7) ON CONFLICT DO NOTHING),
        edition AS (INSERT INTO rumo.native_method_editions(id,issuer,package_digest,author_id,rights,manual_name,manual,reviewer_id,reviewed_at,review_note,evidence_name,evidence,published_by,published_at,published_version)
          SELECT gen_random_uuid(),$6,$4,$8,'Instalação de teste','manual.txt',$9,a.id,now(),'Aceite fictício','ensaio.txt',$9,$8,now(),v.id FROM a,v),
        plan AS (INSERT INTO rumo.commercial_plans(label) VALUES($1) RETURNING id),contract AS (INSERT INTO rumo.capacity_contracts(id,organization_id,reference,basis,created_by)
          VALUES(gen_random_uuid(),$5,'Aceite navegador','per_opening',$8) RETURNING id),
        terms AS (INSERT INTO rumo.capacity_terms(contract_id,revision,plan_id,starts_on,ends_on,eligible_limit,registered,overage,reason,author_id)
          SELECT contract.id,1,plan.id,current_date-1,current_date+7,17,17,'prepurchase','Aceite local',$8 FROM plan,contract),
        cycle AS (INSERT INTO rumo.cycles(id,organization_id,instrument_version_id,name,matrix_size,response_deadline_at,eligible_count)
          SELECT $10,$5,v.id,'Ciclo do navegador',4,clock_timestamp()+interval '1 day',17 FROM v RETURNING id),
        sectors AS (INSERT INTO rumo.sectors(organization_id,name)
          SELECT $5,name FROM unnest(ARRAY['Atendimento fictício','Operações fictícias','Arquivo','Compras','Expedição','Projetos','Recepção']) name
          RETURNING id,name)
        INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count)
          SELECT $5,cycle.id,sectors.id,CASE WHEN sectors.name IN ('Atendimento fictício','Operações fictícias') THEN 6 ELSE 1 END FROM cycle,sectors`,
		"browser-"+cycle, nativeMethodVersion, pkg.Questionnaire, pkg.Digest, org, provider.URL, pkg.Archive, actor, []byte("Fictício"), cycle)

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `UPDATE rumo.organizations SET archived_at=now() WHERE id=$1`, org); err != nil {
			t.Error(err)
		}
	})
	router.Get("/test-authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("redirect_uri") != callback || q.Get("client_id") != "rumo-test" || q.Get("code_challenge_method") != "S256" || !validLoginToken(q.Get("nonce")) || !validLoginToken(q.Get("state")) {
			http.Error(w, "solicitação de teste inválida", 400)
			return
		}
		code := loginRandom()
		provider.mu.Lock()
		provider.codes[code] = testGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), subject: subject, strong: true}
		provider.mu.Unlock()
		http.Redirect(w, r, callback+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusSeeOther)
	})
	router.Get("/test-jornada", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, front+"/#empresa/"+org+"/jornada/"+cycle+"/1.4", http.StatusSeeOther)
	})
	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	cfg := loginConfig{Issuer: provider.URL, ClientID: "rumo-test", Secret: "test-local", API: api, Frontend: front, MFAClasses: []string{"test:two-factors"}}
	var messages <-chan string
	var inbox *json.Encoder
	if mailFile := os.Getenv("RUMO_BROWSER_MAILBOX"); mailFile != "" {
		file, err := os.OpenFile(mailFile, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		inbox = json.NewEncoder(file)
		cfg.Mail, messages = testEnrollmentMail(t, provider)
	}
	if err := configureLogin(t.Context(), router, pool, cfg, provider.Client()); err != nil {
		t.Fatal(err)
	}
	backend.StartTLS()
	frontend.StartTLS()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	limit := 10 * time.Minute
	if os.Getenv("RUMO_BROWSER_IDLE_TEST") == "1" {
		limit = 35 * time.Minute
	} else if os.Getenv("RUMO_BROWSER_PORTABILITY_TEST") == "1" {
		// The full keyboard and download flow runs before and after the
		// real 15-minute expiry, including a second browser on the same host.
		limit = 30 * time.Minute
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	for {
		select {
		case message := <-messages:
			if err := inbox.Encode(message); err != nil {
				t.Fatal(err)
			}
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(directory, "finished")); err == nil {
				return
			}
		case <-deadline.C:
			t.Fatal("o navegador não encerrou o aceite")
		}
	}
}
