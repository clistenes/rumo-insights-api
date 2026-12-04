//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
	"time"
)

func exerciseIndividualNotices(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, contract, today string, finance *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	subject := loginRandom()
	var contact, account, person string
	if err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Administração de avisos') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id,person_id),
        g AS (INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'client_admin' FROM a)
        SELECT gen_random_uuid(),id,person_id FROM a`, org, issuer, subject).Scan(&contact, &account, &person); err != nil {
		t.Fatal(err)
	}
	owner := signIn(subject, true, 303)
	root := "/auth/organizations/" + org
	email := contact + "@example.test"
	call("POST", root+"/people", owner, map[string]string{"id": contact, "name": "Plantão de avisos", "email": email}, 201)
	prefs := root + "/notifications"
	rule := map[string]any{"revision": 0, "cadence": "event", "internal": false, "email": true, "recipients": []string{contact}}
	call("POST", prefs+"/contract", owner, rule, 409)
	rule["internal"] = true
	call("POST", prefs+"/contract", finance, rule, 404)
	call("POST", prefs+"/contract", owner, rule, 204)
	call("GET", prefs, owner, nil, 200)
	event := map[string]any{"contract": contract, "revision": 0, "state": "arrears", "effective": today, "reason": "Atraso fictício para conferir o aviso"}
	call("POST", root+"/contract-access", finance, event, 204)
	var list []struct{ ID, Message string }
	if err := json.Unmarshal([]byte(call("GET", "/auth/me/notifications/inbox", owner, nil, 200)), &list); err != nil || len(list) != 1 || !strings.Contains(list[0].Message, "atraso") {
		t.Fatal("aviso contratual ausente", err)
	}
	if !strings.Contains(call("GET", prefs+"/inbox", owner, nil, 200), list[0].ID) {
		t.Fatal("avisos pessoal e da empresa divergentes")
	}
	var routed string
	if err := db.QueryRow(ctx, `SELECT issuer FROM rumo.notice_events WHERE id=$1`, list[0].ID).Scan(&routed); err != nil || routed != issuer {
		t.Fatal("aviso associado ao emissor incorreto")
	}
	tlsProvider := newLocalProvider(t)
	mail, received := testEnrollmentMail(t, tlsProvider)
	pool, err := individualPool(ctx, db, issuer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	worker := noticeWorker{db: pool, issuer: issuer, send: mail.send}
	drain := func() []string {
		var body []string
		for range 40 {
			work, err := worker.deliverNotices(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !work {
				return body
			}
			select {
			case msg := <-received:
				if strings.Contains(msg, email) {
					body = append(body, msg)
				}
			default:
			}
		}
		t.Fatal("fila de aceite não esvaziou")
		return nil
	}
	if sent := drain(); len(sent) != 1 || !strings.Contains(sent[0], "atraso") {
		t.Fatal("o contato sem conta não recebeu o aviso pelo SMTP com TLS")
	}
	if sent := drain(); len(sent) != 0 {
		t.Fatal("entrega repetida")
	}
	event["revision"] = 1
	event["state"] = "active"
	call("POST", root+"/contract-access", finance, event, 204)
	rule["revision"] = 1
	rule["email"] = false
	call("POST", prefs+"/contract", owner, rule, 204)
	if sent := drain(); len(sent) != 0 {
		t.Fatal("entrega posterior à retirada da preferência")
	}
	var cancelled, hasAccount bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.notice_deliveries WHERE organization_id=$1 AND person_id=$2 AND channel='email' AND cancelled_at IS NOT NULL),EXISTS(SELECT FROM rumo.accounts WHERE person_id=$2)`, org, contact).Scan(&cancelled, &hasAccount); err != nil || !cancelled || hasAccount {
		t.Fatal("cancelamento ou independência da conta incorreto")
	}
	select {
	case <-received:
		t.Fatal("mensagem inesperada")
	case <-time.After(10 * time.Millisecond):
	}
}
