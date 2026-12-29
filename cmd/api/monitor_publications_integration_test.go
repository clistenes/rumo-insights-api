//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run in the real collection fixture. The small cycle, reports and revocations
// use the same releases, publication history and signed bytes as the client.
func inviteCycleMonitor(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, root, cycle, small string, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie) (*http.Cookie, string) {
	t.Helper()
	ctx := t.Context()
	subject := loginRandom()
	email := subject + "@example.test"
	var invitation pgtype.UUID
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&invitation); err != nil {
		t.Fatal(err)
	}
	form := map[string]any{"id": invitation.String(), "name": "RH de um ciclo", "email": email, "role": "client_admin", "monitorCycle": cycle}
	create := func(want int) {
		t.Helper()
		call("POST", root+"/invitations", owner, form, want)
	}
	create(400)
	form["role"] = "client_monitor"
	form["monitorCycle"] = invitation.String()
	create(404)
	form["monitorCycle"] = cycle
	create(201)
	create(201)
	form["monitorCycle"] = small
	create(409)
	accept := func(verified bool) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			return acceptAccountInvitation(ctx, tx, invitation, issuer, subject, email, verified, false)
		})
	}
	if err := accept(false); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("convite de RH sem confirmação de e-mail", err)
	}
	if err := accept(true); err != nil {
		t.Fatal(err)
	}
	var account string
	if err := db.QueryRow(ctx, `SELECT accepted_by FROM rumo.account_invitations WHERE id=$1`, invitation).Scan(&account); err != nil {
		t.Fatal(err)
	}
	rh := signIn(subject, false, 303)
	list := root + "/participation"
	var cycles []struct{ ID string }
	if err := json.Unmarshal([]byte(call("GET", list, rh, nil, 200)), &cycles); err != nil || len(cycles) != 1 || cycles[0].ID != cycle {
		t.Fatal("o aceite não limitou a conta ao ciclo indicado", err)
	}
	call("GET", list+"/"+small, rh, nil, 404)
	call("GET", root+"/cycles/"+cycle+"/assessment", rh, nil, 404)
	call("GET", root+"/dashboard/"+cycle+"/documents", rh, nil, 404)
	call("POST", list+"/"+cycle+"/monitors", rh, map[string]any{"accountId": account}, 404)
	call("POST", list+"/"+small+"/monitors", owner, map[string]any{"accountId": account}, 204)
	var v individualParticipationView
	if err := json.Unmarshal([]byte(call("GET", list+"/"+small, rh, nil, 200)), &v); err != nil || v.Published == nil || !v.Published.Protected || len(v.Published.Scopes)+len(v.Published.Reports) != 0 {
		t.Fatal("RH recebeu resultados com base insuficiente", err)
	}
	return rh, account
}

func checkMonitorView(t *testing.T, raw string, scores bool, reports int) {
	t.Helper()
	var v individualParticipationView
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v.Status != "closed" || v.Closed == nil || v.Published == nil || v.Published.Protected {
		t.Fatal("situação do ciclo encerrado incorreta", err)
	}
	p := v.Published
	if (len(p.Scopes) > 0) != scores || len(p.Reports) != reports || scores && (p.Scopes[0].Base != 6 || len(p.Scopes[0].Indicators) == 0) {
		t.Fatalf("RH recebeu %d recortes e %d relatórios, esperados resultados=%v e relatórios=%d", len(p.Scopes), len(p.Reports), scores, reports)
	}
	for _, private := range []string{`"risks"`, `"actions"`, `"origins"`, `"referrals"`, `"inventory"`, `"reviews"`, `"listening"`, "Troca de turno", "Texto reservado fictício"} {
		if strings.Contains(raw, private) {
			t.Fatal("dados fora do perfil de acompanhamento", private)
		}
	}
}
