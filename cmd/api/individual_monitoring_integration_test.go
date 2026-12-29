//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualMonitoring(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, root, org, first, follow, small string, owner, technical *http.Cookie, signIn func(string, bool, int) *http.Cookie) {
	t.Helper()
	ctx := t.Context()
	subject := loginRandom()
	var measure, observation string
	if err := db.QueryRow(ctx, `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Revisão de eficácia fictícia') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'effect_reviewer' FROM a RETURNING gen_random_uuid(),gen_random_uuid()`, org, issuer, subject).Scan(&measure, &observation); err != nil {
		t.Fatal(err)
	}
	signIn(subject, false, 401)
	effect := signIn(subject, true, 303)
	plans := root + "/plans/" + first + "/prevention"
	call("POST", plans+"/decisions", owner, map[string]any{"id": measure, "decision": "create", "title": "Ajustar passagem de turno"}, 204)
	call("POST", root+"/plans/"+follow+"/prevention/link", owner, map[string]any{"id": measure}, 204)
	monitoring := root + "/monitoring"
	target := map[string]any{"cycle": first, "revision": 0, "indicator": "Horas extras", "baseline": "12 h", "target": "6 h", "due": "2027-05-15"}
	action := monitoring + "/" + measure
	call("GET", monitoring, technical, nil, 404)
	call("POST", action+"/target", effect, target, 404)
	call("POST", action+"/target", owner, target, 204)
	target["revision"] = 1
	target["target"] = "5 h"
	call("POST", action+"/target", owner, target, 204)
	obs := map[string]any{"cycle": follow, "observation": observation, "targetRevision": 1, "observed": "2026-12-04", "quantitative": "8 h", "participation": "Discussão com a equipe", "evidence": map[string]any{"name": "medicao.txt", "data": []byte("Registro sintético de 8 h")}}
	call("POST", action+"/observe", owner, obs, 204)
	call("POST", action+"/observe", owner, obs, 204)
	review := map[string]any{"cycle": follow, "observation": observation, "revision": 0, "outcome": "partial", "rationale": "A medição se aproximou da primeira meta."}
	call("POST", action+"/review", owner, review, 404)
	call("POST", action+"/review", effect, review, 204)
	if file := call("GET", action+"/evidence/"+observation, effect, nil, 200); file != "Registro sintético de 8 h" {
		t.Fatal("evidência da observação divergente")
	}
	view := call("GET", monitoring, owner, nil, 200)
	if !strings.Contains(view, observation) || !strings.Contains(view, "partial") {
		t.Fatal("resultado da revisão ausente")
	}
	next := root + "/cycles/" + follow + "/assessment"
	call("POST", next+"/release", technical, map[string]any{"kind": "survey_results", "release": true}, 204)
	compare := root + "/comparisons"
	if list := call("GET", compare, effect, nil, 200); !strings.Contains(list, first) || !strings.Contains(list, follow) {
		t.Fatal("ciclos comparáveis ausentes")
	}
	pair := compare + "/" + first + "/" + follow
	read := func(url string) pairedComparison {
		var v pairedComparison
		if err := json.Unmarshal([]byte(call("GET", url, owner, nil, 200)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if len(read(pair).Metrics) > 0 {
		t.Fatal("comparação antes da revisão")
	}
	approval := map[string]any{"revision": 0, "compatible": true, "rationale": "Mesmo método, população e contexto conferidos."}
	call("POST", pair, owner, approval, 404)
	call("POST", pair, effect, approval, 204)
	if valid := read(pair); len(valid.Metrics) == 0 || len(valid.History) != 1 {
		t.Fatal("comparação liberada sem indicadores")
	}
	download := exerciseComparisonReports(t, db, call, pair, read(pair), owner, effect, technical)
	call("POST", next+"/release", technical, map[string]any{"kind": "survey_results", "release": false}, 204)
	call("GET", download, owner, nil, 404)
	call("GET", pair+"/reports", effect, nil, 404)
	if len(read(pair).Metrics) > 0 {
		t.Fatal("indicadores após retirada da liberação")
	}
	if len(read(compare+"/"+first+"/"+small).Metrics) > 0 {
		t.Fatal("base pequena divulgada")
	}
	reevaluation := root + "/cycles/" + first + "/reevaluation"
	change := map[string]any{"revision": 0, "due": "2027-06-01", "reason": "Solicitação de acompanhamento"}
	call("POST", reevaluation, effect, change, 404)
	call("POST", reevaluation, owner, change, 204)
	change["due"] = "2027-07-01"
	call("POST", reevaluation, technical, change, 409)
	change["revision"] = 1
	call("POST", reevaluation, technical, change, 204)
	if history := call("GET", reevaluation, owner, nil, 200); !strings.Contains(history, "2027-06-01") || !strings.Contains(history, "2027-07-01") {
		t.Fatal("agendamento anterior ausente")
	}
}
