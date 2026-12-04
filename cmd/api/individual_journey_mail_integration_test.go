//go:build rumo_oidc_test

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseIndividualJourneyMail(t *testing.T, db *pgxpool.Pool, router http.Handler, issuer, front, org, cycle, summary, original string, owner *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	email := loginRandom() + "@example.test"
	var person, request, designation, cancel string
	if err := db.QueryRow(ctx, `INSERT INTO rumo.people(organization_id,name,email) VALUES($1,'Comitê da Jornada',$2)
        RETURNING id,gen_random_uuid(),gen_random_uuid(),gen_random_uuid()`, org, email).Scan(&person, &request, &designation, &cancel); err != nil {
		t.Fatal(err)
	}
	root := "/auth/organizations/" + org + "/dashboard/" + cycle + "/journey"
	call := func(method, endpoint string, body any, want int) string {
		t.Helper()
		data, _ := json.Marshal(body)
		w := individualRequest(router, method, root+endpoint, front, string(data), owner)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d, esperava %d: %s", method, endpoint, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	mailer, received := testEnrollmentMail(t, newLocalProvider(t))
	pool, err := individualPool(ctx, db, issuer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	worker := journeyMailWorker{db: pool, issuer: issuer, frontend: front, send: mailer.sendJourney}
	deliver := func(want bool) {
		t.Helper()
		if worked, err := worker.deliver(ctx); err != nil || worked != want {
			t.Fatalf("entrega %v: %v", worked, err)
		}
	}
	payload := map[string]any{"id": request, "summary": summary, "recipients": []string{person}, "reviewed": false}
	call("POST", "/mail", payload, 400)
	payload["reviewed"] = true
	call("POST", "/mail", payload, 202)
	call("POST", "/mail", payload, 202)
	// An independent installation shares the database but cannot claim this delivery.
	other := worker
	other.issuer = issuer + "/foreign"
	if found, err := other.deliver(ctx); err != nil || found {
		t.Fatal("fila de outra instalação", err)
	}
	t.Run("empresa_em_atualizacao", func(t *testing.T) {
		writer, err := db.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Rollback(t.Context())
		if _, err := writer.Exec(t.Context(), `SELECT id FROM rumo.organizations WHERE id=$1 FOR UPDATE`, org); err != nil {
			t.Fatal(err)
		}
		limit, cancelWait := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancelWait()
		if found, err := worker.deliver(limit); found || err != nil {
			t.Fatal("entrega durante atualização da empresa", found, err)
		}
		select {
		case <-received:
			t.Fatal("SMTP recebeu o resumo antes da reserva da empresa")
		default:
		}
	})
	deliver(true)
	var raw string
	select {
	case raw = <-received:
	default:
		t.Fatal("resumo não chegou por SMTP com TLS")
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || media != "multipart/mixed" || msg.Header.Get("To") != email {
		t.Fatal("envelope do resumo inválido")
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	if _, err = parts.NextPart(); err != nil {
		t.Fatal(err)
	}
	attachment, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, attachment))
	if err != nil || attachment.FileName() != "resumo-do-programa.pdf" || string(bytes) != original {
		t.Fatal("anexo diferente do original conferido")
	}
	deliver(false)
	// Exercise a current assignment to the institutional contact without creating an account.
	var journey struct {
		Next       struct{ ID string }
		Activities []struct {
			ID      string
			History []struct{ Revision int }
		}
	}
	if err = json.Unmarshal([]byte(call("GET", "", nil, 200)), &journey); err != nil || journey.Next.ID == "" {
		t.Fatal("atividade pendente ausente", err)
	}
	task := journey.Next.ID
	var revision int
	for _, a := range journey.Activities {
		if a.ID == task && len(a.History) > 0 {
			revision = a.History[0].Revision
		}
	}
	call("POST", "/activities", map[string]any{"activity": task, "revision": revision, "status": "underway", "responsible": email, "due": "2027-02-17", "note": "Designação de teste"}, 204)
	if !strings.Contains(call("GET", "/mail?activity="+task, nil, 200), person) {
		t.Fatal("destinatário da designação ausente")
	}
	queued := map[string]any{"id": designation, "activity": task, "revision": revision + 1, "recipients": []string{person}}
	call("POST", "/mail", queued, 202)
	deliver(true)
	select {
	case raw = <-received:
	default:
		t.Fatal("designação não recebida")
	}
	if !strings.Contains(raw, front+"/#empresa/"+org+"/jornada/"+cycle+"/"+task) || !strings.Contains(raw, "17/02/2027") {
		t.Fatal("link ou prazo da designação incorreto")
	}
	queued["id"] = cancel
	call("POST", "/mail", queued, 202)
	if _, err = db.Exec(ctx, `UPDATE rumo.people SET email=NULL WHERE id=$1`, person); err != nil {
		t.Fatal(err)
	}
	deliver(true)
	if !strings.Contains(call("GET", "/mail?activity="+task, nil, 200), "cancelled") {
		t.Fatal("mudança do contato não cancelou o envio")
	}
	select {
	case <-received:
		t.Fatal("entrega após mudança de e-mail")
	default:
	}
}
