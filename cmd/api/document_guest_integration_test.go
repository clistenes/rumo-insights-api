//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseDocumentGuest(t *testing.T, db *pgxpool.Pool, cfg loginConfig, provider *localProvider, admin http.Handler, path string, owner *http.Cookie, readOnly, download, unselected string) {
	t.Helper()
	mailer, messages := testEnrollmentMail(t, provider)
	cfg.Mail = mailer
	service := individualLogin{db: db, config: cfg}
	guest := chi.NewRouter()
	guest.Use(service.origins)
	guest.Route("/auth/guests", service.documentGuestRoutes)
	var id, other, expired string
	if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`).Scan(&id, &other, &expired); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"id": id, "email": "visita@example.test", "revision": 1, "expires": time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	request := func(h http.Handler, method, route string, c *http.Cookie, form any, want int) *httptest.ResponseRecorder {
		t.Helper()
		var payload string
		if form != nil {
			b, err := json.Marshal(form)
			if err != nil {
				t.Fatal(err)
			}
			payload = string(b)
		}
		w := individualRequest(h, method, route, cfg.Frontend, payload, c)
		if w.Code != want {
			t.Fatalf("%s %s: %d, esperava %d: %s", method, route, w.Code, want, w.Body)
		}
		return w
	}
	inbox := func() string {
		t.Helper()
		select {
		case msg := <-messages:
			return msg
		case <-time.After(2 * time.Second):
			t.Fatal("mensagem documental ausente")
		}
		return ""
	}
	deliver := func() {
		t.Helper()
		worked, err := service.sendPendingDocumentInvitation(t.Context())
		if err != nil || !worked {
			t.Fatalf("envio documental: %v", err)
		}
	}
	desk := path + "/invitations"
	request(admin, "POST", desk, owner, input, 204)
	request(admin, "POST", desk, owner, input, 204)
	deliver()
	if msg := inbox(); !strings.Contains(msg, "To: visita@example.test") || !strings.Contains(msg, cfg.Frontend+"/documentos/#convite="+id) {
		t.Fatal("endereço do convite divergente")
	}
	if worked, err := service.sendPendingDocumentInvitation(t.Context()); err != nil || worked {
		t.Fatalf("fila repetida: %v", err)
	}
	visit := "/auth/guests/" + id
	preflight := request(guest, http.MethodOptions, visit+"/verify", nil, nil, http.StatusNoContent)
	if preflight.Header().Get("Access-Control-Allow-Origin") != cfg.Frontend || preflight.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("a origem da interface não recebeu a confirmação para enviar o código")
	}
	authorize := func() *http.Cookie {
		t.Helper()
		first := request(guest, "POST", visit+"/code", nil, nil, 204)
		deadline := func(w *httptest.ResponseRecorder, name string) time.Time {
			t.Helper()
			value, err := time.Parse(time.RFC3339Nano, w.Header().Get(name))
			if err != nil || !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), name) {
				t.Fatalf("prazo ausente para o navegador: %s", name)
			}
			return value
		}
		inviteEnd := input["expires"].(time.Time)
		codeEnd := deadline(first, "Rumo-Access-Expires")
		resend := deadline(first, "Rumo-Resend-At")
		expected := resend.Add(9 * time.Minute)
		if inviteEnd.Before(expected) {
			expected = inviteEnd
		}
		if !deadline(first, "Rumo-Invite-Expires").Equal(inviteEnd) || !codeEnd.Equal(expected) {
			t.Fatal("validade do código divergente")
		}
		re := regexp.MustCompile(`uso único é ([A-Z2-7]+)\.`)
		match := re.FindStringSubmatch(inbox())
		if len(match) != 2 {
			t.Fatal("código ausente")
		}
		repeated := request(guest, "POST", visit+"/code", nil, nil, 204)
		if !deadline(repeated, "Rumo-Resend-At").Equal(resend) || !deadline(repeated, "Rumo-Access-Expires").Equal(codeEnd) {
			t.Fatal("pedido repetido prorrogou o prazo do código")
		}
		request(guest, "POST", visit+"/verify", nil, map[string]string{"code": "INCORRETO"}, 403)
		form := map[string]string{"code": match[1]}
		w := request(guest, "POST", visit+"/verify", nil, form, 204)
		request(guest, "POST", visit+"/verify", nil, form, 403)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != guestCookie || !cookies[0].HttpOnly || !cookies[0].Secure || w.Body.Len() != 0 {
			t.Fatal("sessão do visitante inválida")
		}
		var stored time.Time
		if err := db.QueryRow(t.Context(), "SELECT expires_at FROM rumo.document_guest_sessions WHERE token_hash=$1", tokenHash(cookies[0].Value)).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if !deadline(w, "Rumo-Access-Expires").Equal(stored) || !deadline(w, "Rumo-Invite-Expires").Equal(inviteEnd) {
			t.Fatal("validade da consulta divergente do banco")
		}
		used := request(guest, "POST", visit+"/code", nil, nil, 204)
		if used.Header().Get("Rumo-Access-Expires") != "" || !deadline(used, "Rumo-Resend-At").Equal(resend) {
			t.Fatal("o código consumido continuou disponível durante a espera pelo reenvio")
		}
		return cookies[0]
	}
	request(guest, "GET", visit+"/documents", owner, nil, 404)
	visitor := authorize()
	docs := request(guest, "GET", visit+"/documents", visitor, nil, 200).Body.String()
	if !strings.Contains(docs, download) || !strings.Contains(docs, readOnly) || strings.Contains(docs, unselected) {
		t.Fatal("prévia do visitante divergente")
	}
	request(guest, "GET", visit+"/documents/"+readOnly+"/original", visitor, nil, 404)
	request(guest, "GET", visit+"/documents/"+unselected+"/pdf", visitor, nil, 404)
	if request(guest, "GET", visit+"/documents/"+download+"/original", visitor, nil, 200).Body.String() != "Ata" {
		t.Fatal("original divergente")
	}
	request(guest, "GET", "/auth/guests/"+other+"/documents", visitor, nil, 404)
	stale := request(guest, "POST", "/auth/guests/"+other+"/logout", visitor, nil, 204)
	if len(stale.Result().Cookies()) != 0 {
		t.Fatal("a saída de outro convite apagou a sessão atual")
	}
	request(guest, "GET", visit+"/documents", visitor, nil, 200)
	end := request(guest, "POST", visit+"/logout", visitor, nil, 204)
	if cookies := end.Result().Cookies(); len(cookies) != 1 || cookies[0].Name != guestCookie || cookies[0].MaxAge >= 0 {
		t.Fatal("a saída não retirou o cookie da consulta")
	}
	request(guest, "GET", visit+"/documents", visitor, nil, 404)
	if _, err := db.Exec(t.Context(), `UPDATE rumo.document_invitations SET code_sent_at=clock_timestamp()-interval '2 minutes' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	visitor = authorize()
	request(admin, "POST", desk+"/"+id+"/revoke", owner, nil, 204)
	request(guest, "GET", visit+"/documents", visitor, nil, 404)
	input["id"] = other
	request(admin, "POST", desk, owner, input, 204)
	visit = "/auth/guests/" + other
	deliver()
	_ = inbox()
	visitor = authorize()
	input["id"] = expired
	input["expires"] = time.Now().UTC().Add(3 * time.Minute).Truncate(time.Second)
	request(admin, "POST", desk, owner, input, 204)
	visit = "/auth/guests/" + expired
	deliver()
	_ = inbox()
	expiringSession := authorize()
	if _, err := db.Exec(t.Context(), `UPDATE rumo.document_invitations SET created_at=clock_timestamp()-interval '2 hours',expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, expired); err != nil {
		t.Fatal(err)
	}
	request(guest, "GET", visit+"/documents", expiringSession, nil, 404)
	var queued string
	if err := db.QueryRow(t.Context(), `SELECT gen_random_uuid()`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	input["id"] = queued
	request(admin, "POST", desk, owner, input, 204)
	current := request(admin, "GET", path+"/selection", owner, nil, 200)
	var v selectionView
	if err := json.Unmarshal(current.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	items := []map[string]any{}
	for _, d := range v.Documents {
		items = append(items, map[string]any{"id": d.ID, "download": d.Download})
	}
	request(admin, "POST", path+"/selection", owner, map[string]any{"revision": v.Revision, "items": items}, 204)
	request(guest, "GET", "/auth/guests/"+other+"/documents", visitor, nil, 404)
	deliver()
	request(guest, "POST", "/auth/guests/"+other+"/code", nil, nil, 404)
	history := request(admin, "GET", desk, owner, nil, 200).Body.String()
	if !strings.Contains(history, "cancelled") || !strings.Contains(history, "superseded") || !strings.Contains(history, "expired") || !strings.Contains(history, "revoked") {
		t.Fatal("histórico documental divergente")
	}
}
