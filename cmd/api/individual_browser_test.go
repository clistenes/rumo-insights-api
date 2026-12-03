//go:build rumo_oidc_test

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	api, backend := server(os.Getenv("RUMO_BROWSER_API_PORT"), router)
	front, frontend := server(os.Getenv("RUMO_BROWSER_FRONT_PORT"), http.FileServer(http.Dir(filepath.Join(directory, "out"))))
	callback := api + "/auth/callback"
	provider := newLocalProviderFor(t, callback, api+"/test-authorize")
	subject := loginRandom()
	pool, err := pgxpool.New(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var org string
	err = pool.QueryRow(t.Context(), `WITH o AS (INSERT INTO rumo.organizations(kind,name) VALUES('client','Empresa do aceite no navegador') RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) SELECT id,'Administração de teste' FROM o RETURNING id,organization_id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$1,$2 FROM p RETURNING id),
        g AS (INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT a.id,p.organization_id,'client_admin' FROM a,p)
        INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,matrix_size) SELECT o.id,v.id,'Ciclo do navegador',4 FROM o
            CROSS JOIN LATERAL(SELECT id FROM rumo.instrument_versions ORDER BY id LIMIT 1)v RETURNING organization_id`, provider.URL, subject).Scan(&org)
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
	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	if err := configureLogin(t.Context(), router, pool, loginConfig{Issuer: provider.URL, ClientID: "rumo-test", Secret: "test-local", API: api, Frontend: front, MFAClasses: []string{"test:two-factors"}}, provider.Client()); err != nil {
		t.Fatal(err)
	}
	backend.StartTLS()
	frontend.StartTLS()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(3 * time.Minute)
	defer deadline.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(directory, "finished")); err == nil {
				return
			}
		case <-deadline.C:
			t.Fatal("o navegador não encerrou o aceite")
		}
	}
}
