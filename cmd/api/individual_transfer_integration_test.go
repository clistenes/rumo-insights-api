//go:build rumo_oidc_test

package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualTransfer(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, assignment, path string, owner, previousManager, previousConsultant *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	ctx := t.Context()
	subject := loginRandom()
	var destination, id string
	if err := db.QueryRow(ctx, `WITH o AS (INSERT INTO rumo.organizations(kind,name) VALUES('partner','Destino fictício da transferência') RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) SELECT id,'Responsável pela carteira fictícia' FROM o RETURNING id,organization_id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$1,$2 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(organization_id,account_id,role_code) SELECT p.organization_id,a.id,'partner_admin' FROM p,a RETURNING organization_id,gen_random_uuid()`, issuer, subject).Scan(&destination, &id); err != nil {
		t.Fatal(err)
	}
	signer := signIn(subject, true, 303)
	create := "/auth/organizations/" + org + "/transfers"
	table := "/auth/portfolio/transfers"
	original := table + "/" + id + "/authorization"
	decision := table + "/" + id + "/decision"
	in := map[string]any{"id": id, "destination": destination, "whiteLabel": true, "previous": []string{assignment}, "basis": "Autorização fictícia da empresa", "file": map[string]any{"name": "origem.txt", "data": []byte("Autorização do aceite")}}
	call("POST", create, previousManager, in, 404)
	call("POST", create, owner, in, 204)
	call("POST", create, owner, in, 204)
	call("GET", original, previousManager, nil, 404)
	if strings.Contains(call("GET", table, previousManager, nil, 200), id) || !strings.Contains(call("GET", table, signer, nil, 200), id) {
		t.Fatal("pedido entregue à carteira errada")
	}
	if call("GET", original, signer, nil, 200) != "Autorização do aceite" {
		t.Fatal("original da transferência divergente")
	}
	grant := `INSERT INTO rumo.access_grants(organization_id,account_id,role_code) SELECT $2,t.requested_by,'partner_admin' FROM rumo.portfolio_transfers t WHERE t.id=$1 RETURNING id`
	var secondRole string
	if err := db.QueryRow(ctx, grant, id, destination).Scan(&secondRole); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"decision": "completed", "reason": "Autorização fictícia conferida"}
	call("POST", decision, owner, result, 409)
	if _, err := db.Exec(ctx, `UPDATE rumo.access_grants SET revoked_at=now() WHERE id=$1`, secondRole); err != nil {
		t.Fatal(err)
	}
	call("GET", path, previousConsultant, nil, 200)
	call("POST", decision, signer, result, 204)
	call("POST", decision, signer, result, 204)
	call("GET", path, previousConsultant, nil, 404)
	call("GET", original, signer, nil, 404)
	if !strings.Contains(call("GET", create, owner, nil, 200), "completed") || !strings.Contains(call("GET", "/auth/partner/portfolio", signer, nil, 200), org) {
		t.Fatal("histórico ou carteira do destino divergente")
	}
	if strings.Contains(call("GET", "/auth/partner/clients", previousManager, nil, 200), org) {
		t.Fatal("a carteira anterior ainda lista a cliente")
	}
	call("GET", path, owner, nil, 200)
}
