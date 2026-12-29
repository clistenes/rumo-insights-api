//go:build rumo_oidc_test

package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testEnrollmentMail(t *testing.T, p *localProvider) (*enrollmentMailer, <-chan string) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: p.TLS.Certificates, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	messages := make(chan string, 1)
	serve := func(raw net.Conn) {
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(8 * time.Second))
		c := textproto.NewConn(raw)
		_ = c.PrintfLine("220 caixa local de teste")
		for {
			line, err := c.ReadLine()
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "EHLO "), strings.HasPrefix(line, "MAIL FROM:"), strings.HasPrefix(line, "RCPT TO:"):
				_ = c.PrintfLine("250 OK")
			case line == "DATA":
				_ = c.PrintfLine("354 Conteudo")
				data, err := c.ReadDotBytes()
				if err != nil {
					return
				}
				messages <- string(data)
				_ = c.PrintfLine("250 Recebido")
			default:
				return
			}
		}
	}
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(raw)
		}
	}()
	roots := x509.NewCertPool()
	roots.AddCert(p.Certificate())
	return &enrollmentMailer{address: ln.Addr().String(), from: "contas@example.test", mode: "implicit", roots: roots}, messages
}

func exerciseEnrollment(t *testing.T, db *pgxpool.Pool, router http.Handler, cfg loginConfig, provider *localProvider, org string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	addr := loginRandom() + "@example.test"
	subject := loginRandom()
	var id, id2 string
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text,gen_random_uuid()::text`).Scan(&id, &id2); err != nil {
		t.Fatal(err)
	}
	invoke := func(method, path, typ, body string, c *http.Cookie, want int) *http.Response {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", cfg.Frontend)
		if typ != "" {
			req.Header.Set("Content-Type", typ)
		}
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: HTTP %d, aguardava %d", method, strings.Split(path, "?")[0], rec.Code, want)
		}
		res := rec.Result()
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	desk := "/auth/organizations/" + org + "/invitations"
	create := func(ident, role string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"id": ident, "name": "Integrante OIDC de teste", "role": role, "email": addr})
		invoke("POST", desk, "application/json", string(body), owner, want)
	}
	begin := func(ident string, want int) *http.Response {
		return invoke("POST", "/auth/login", "application/x-www-form-urlencoded", url.Values{"invitation": {ident}}.Encode(), nil, want)
	}
	accept := func(start *http.Response, address string, verified, strong bool, want int) *http.Response {
		t.Helper()
		u, err := url.Parse(start.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("scope") != "openid email" {
			t.Fatal("escopo de e-mail ausente")
		}
		code := loginRandom()
		provider.mu.Lock()
		provider.codes[code] = testGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), subject: subject, email: address, verified: verified, strong: strong}
		provider.mu.Unlock()
		return invoke("GET", "/auth/callback?"+url.Values{"state": {q.Get("state")}, "code": {code}}.Encode(), "", "", start.Cookies()[0], want)
	}
	contacts := "/auth/organizations/" + org + "/people"
	person := id2
	contact, _ := json.Marshal(map[string]string{"id": person, "name": "Integrante OIDC de teste", "email": addr})
	invoke("POST", contacts, "application/json", string(contact), owner, 201)
	invoke("POST", contacts, "application/json", string(contact), owner, 201)
	conflict, _ := json.Marshal(map[string]string{"id": id, "name": "Outro nome", "email": addr})
	invoke("POST", contacts, "application/json", string(conflict), owner, 409)
	var hasAccount bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.accounts WHERE person_id=$1)`, person).Scan(&hasAccount); err != nil || hasAccount {
		t.Fatal("cadastro de contato criou acesso")
	}
	contactResponse := invoke("GET", contacts, "", "", owner, 200)
	var entries []struct {
		ID      string
		Account bool
	}
	if err := json.NewDecoder(contactResponse.Body).Decode(&entries); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries {
		if entry.ID == person && !entry.Account {
			found = true
		}
	}
	if !found {
		t.Fatal("contato sem conta não retornado")
	}

	create(id, "commercial", 400)
	create(id, "client_monitor", 201)
	create(id, "client_monitor", 201)
	create(id2, "client_monitor", 409)
	mailer, messages := testEnrollmentMail(t, provider)
	cfg.Mail = mailer
	queue := individualLogin{db: db, config: cfg}
	found, err := queue.sendPendingInvitation(ctx)
	if err != nil || !found {
		t.Fatalf("entrega pendente: %v", err)
	}
	select {
	case body := <-messages:
		if !strings.Contains(body, "To: "+addr) || !strings.Contains(body, cfg.Frontend+"/#convite="+id) {
			t.Fatal("convite ausente na caixa SMTP")
		}
	case <-time.After(time.Second):
		t.Fatal("mensagem não recebida")
	}
	if found, err = queue.sendPendingInvitation(ctx); err != nil || found {
		t.Fatal("envio repetido pela fila")
	}
	accept(begin(id, 303), "outra@example.test", true, false, 401)
	accept(begin(id, 303), addr, false, false, 401)
	started := begin(id, 303)
	invoke("POST", desk+"/"+id+"/revoke", "", "", owner, 204)
	accept(started, addr, true, false, 401)
	begin(id, 401)
	create(id2, "client_admin", 201)
	accept(begin(id2, 303), addr, true, false, 401)
	res := accept(begin(id2, 303), addr, true, true, 303)
	var session *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			session = c
		}
	}
	state := invoke("GET", "/auth/session", "", "", session, 200)
	var profile individualProfile
	if err = json.NewDecoder(state.Body).Decode(&profile); err != nil || profile.Name != "Integrante OIDC de teste" || !strings.Contains(string(profile.Grants), "client_admin") {
		t.Fatal("concessão no aceite incorreta")
	}
	begin(id2, 401)
	history := invoke("GET", desk, "", "", owner, 200)
	data, _ := io.ReadAll(history.Body)
	if !strings.Contains(string(data), `"accepted"`) || !strings.Contains(string(data), `"revoked"`) {
		t.Fatal("histórico dos convites incorreto")
	}
	t.Run("alteracao_e_revogacao_apos_aceite", func(t *testing.T) {
		path := "/auth/organizations/" + org + "/members"
		type member struct {
			Account string
			Grants  []string
		}
		read := func() member {
			var result struct{ Items []member }
			response := invoke("GET", path, "", "", owner, 200)
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			for _, m := range result.Items {
				if m.Account == profile.Account.String() {
					return m
				}
			}
			t.Fatal("a pessoa convidada não aparece na consulta de perfis")
			return member{}
		}
		change := func(m member, actor *http.Cookie, want int, roles ...string) {
			body, _ := json.Marshal(map[string]any{"account": m.Account, "grants": m.Grants, "roles": append([]string{}, roles...), "reason": "Teste de alteração de atribuição"})
			invoke("POST", path, "application/json", string(body), actor, want)
		}
		before := read()
		change(before, session, 409, "journey_member")
		change(before, owner, 400, "rumo_admin")
		change(before, owner, 400, "cycle_reviewer")
		change(before, owner, 204, "journey_member", "plan_member")
		invoke("GET", "/auth/session", "", "", session, 401)
		team := signIn(subject, false, 303)
		invoke("GET", path, "", "", team, 404)
		change(before, owner, 409, "client_admin")
		now := read()
		change(now, team, 404, "client_admin")
		change(now, owner, 204)
		invoke("GET", "/auth/session", "", "", team, 401)
		signIn(subject, true, 401)
		invoke("GET", "/auth/session", "", "", owner, 200)
		var history int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM rumo.audit_events WHERE organization_id=$1 AND resource_id=$2
            AND action='company.roles_changed' AND actor_id IS NOT NULL AND details ? 'previous' AND details ? 'current'`,
			org, before.Account).Scan(&history); err != nil || history != 2 {
			t.Fatal("trilha de acesso incorreta", err, history)
		}
	})
}
