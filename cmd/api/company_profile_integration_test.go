//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseCompanyProfile(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer string, commercial, outsider *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	var org string
	if err := db.QueryRow(ctx, `INSERT INTO rumo.organizations(kind,name) VALUES('client','Cadastro inicial') RETURNING id`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	owner := func() *http.Cookie {
		subject := loginRandom()
		if _, err := db.Exec(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Gestão') RETURNING id),
               a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
               INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'client_admin' FROM a`, org, issuer, subject); err != nil {
			t.Fatal(err)
		}
		return signIn(subject, true, 303)
	}
	a, b := owner(), owner()
	root := "/auth/organizations/" + org
	path := root + "/profile"
	call("GET", path, commercial, nil, 404)
	call("GET", path, outsider, nil, 404)
	if !strings.Contains(call("GET", path, a, nil, 200), "Cadastro inicial") {
		t.Fatal("razão social inicial ausente")
	}
	change := companyUpdate{Operation: "draft", Record: companyRecord{Name: "Privado", Document: "ab", Matrix: 4}}
	call("POST", path, a, change, 200)
	if !strings.Contains(call("GET", path, a, nil, 200), "Privado") || strings.Contains(call("GET", path, b, nil, 200), "Privado") {
		t.Fatal("rascunho sem isolamento")
	}
	change.Operation = "save"
	change.DraftRevision = 1
	call("POST", path, a, change, 400)
	workers := int32(37)
	change.Record = companyRecord{Name: "Empresa Norte", Document: "ab345678000190", CNAE: "1234567", Matrix: 5, Workers: &workers,
		RiskGrade: "1", RiskBasis: "Referência de teste", ReportsOwner: "Responsável interno", Size: "epp", CIPA: true}
	call("POST", path, commercial, change, 404)
	call("POST", path, outsider, change, 404)
	result := call("POST", path, a, change, 200)
	if strings.Contains(result, "Privado") || !strings.Contains(result, "AB.345.678/0001-90") {
		t.Fatal("não publicou a ficha ou manteve o rascunho")
	}
	call("POST", path, a, change, 409)
	if !strings.Contains(call("GET", path, b, nil, 200), "Empresa Norte") {
		t.Fatal("versão publicada indisponível")
	}
	for _, q := range []string{"ab345678000190", "AB.345.678/0001-90", "6780001"} {
		found := call("GET", "/auth/directory?q="+q, commercial, nil, 200)
		if !strings.Contains(found, org) || !strings.Contains(found, "Empresa Norte") || strings.Contains(found, "Responsável interno") {
			t.Fatal("diretório divergente")
		}
	}
	var prep struct{ CompanyDefaults struct{ Matrix, Workers int } }
	if err := json.Unmarshal([]byte(call("GET", root+"/cycles/preparation", a, nil, 200)), &prep); err != nil || prep.CompanyDefaults.Matrix != 5 || prep.CompanyDefaults.Workers != 37 {
		t.Fatal("valores iniciais do ciclo divergentes", err)
	}
	change.Revision = 1
	change.DraftRevision = 2
	change.Record.TradeName = "Nome fantasia"
	call("POST", path, a, change, 200)
	var valid bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.audit_events WHERE organization_id=$1 AND action='company.profile_updated'
        AND details->'previous'->>'tradeName'='' AND details->'current'->>'tradeName'='Nome fantasia')`, org).Scan(&valid); err != nil || !valid {
		t.Fatal("histórico incompleto", err)
	}
	change.Operation = "draft"
	change.Revision = 2
	change.DraftRevision = 3
	change.Record.TradeName = "Descartar"
	call("POST", path, a, change, 200)
	change.Operation = "discard"
	change.DraftRevision = 4
	if strings.Contains(call("POST", path, a, change, 200), "Descartar") {
		t.Fatal("rascunho não descartado")
	}
}
