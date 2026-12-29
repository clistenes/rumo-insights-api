//go:build rumo_oidc_test

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exercisePlanOpinions(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, root, cycle string, client, reviewer *http.Cookie) {
	t.Helper()
	var measure, h1, h2, direct string
	if err := db.QueryRow(t.Context(), "SELECT gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid()").Scan(&measure, &h1, &h2, &direct); err != nil {
		t.Fatal(err)
	}
	technical := root + "/cycles/" + cycle + "/plan-opinions"
	project := root + "/plans/" + cycle
	company := project + "/opinions"
	for _, id := range []string{h1, h2} {
		call("POST", root+"/dashboard/"+cycle+"/preliminary", client, map[string]string{
			"id": id, "location": "Linhas de atendimento", "observation": "Interrupção " + id, "source": "Visita", "response": "Preparar roteiro"}, 204)
	}
	call("GET", technical, client, nil, 404)
	call("GET", company, reviewer, nil, 404)
	step := map[string]any{"stage": "recommend", "id": measure, "revision": 0, "title": "Escala técnica", "rationale": "Recomendação original"}
	call("POST", technical, reviewer, step, 204)
	directSave := map[string]any{"id": measure, "decision": "create", "title": "Atalho sem parecer"}
	call("POST", project+"/prevention/decisions", client, directSave, 409)
	step = map[string]any{"stage": "submit", "id": measure, "revision": 1, "title": "Escala da empresa", "rationale": "Alteração do horário", "hazards": []string{h1, direct}}
	call("POST", company, client, step, 404)
	step["hazards"] = []string{h1, h2}
	call("POST", company, client, step, 204)
	call("POST", company, client, step, 409)
	step = map[string]any{"stage": "approve", "id": measure, "revision": 2, "rationale": "Antecipada"}
	call("POST", technical, reviewer, step, 404)
	call("POST", company, client, step, 409)
	step["stage"], step["rationale"] = "oppose", "Parecer divergente"
	call("POST", company, client, step, 404)
	call("POST", technical, reviewer, step, 204)
	if strings.Contains(call("GET", project, client, nil, 200), measure) {
		t.Fatal("proposta pendente entrou no plano")
	}
	step["stage"], step["revision"], step["rationale"] = "approve", 3, "Aprovação fundamentada pela empresa"
	call("POST", company, client, step, 204)
	call("POST", company, client, step, 409)
	directSave["revision"] = 1
	call("POST", project+"/prevention/decisions", client, directSave, 409)
	var data []struct {
		ID      string
		History []struct {
			Stage, Title, Rationale string
			DecisionRevision        int
		}
	}
	if err := json.Unmarshal([]byte(call("GET", technical, reviewer, nil, 200)), &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range data {
		if m.ID == measure {
			found = true
			if len(m.History) != 4 || m.History[0].DecisionRevision != 1 || m.History[1].Rationale != "Parecer divergente" || m.History[3].Title != "Escala técnica" {
				t.Fatal("pareceres ou versão ausentes")
			}
		}
	}
	if !found {
		t.Fatal("parecer não voltou na consulta")
	}
	var view struct {
		Measures []struct {
			ID, Title string
			Hazards   []struct{ ID string }
		}
	}
	if err := json.Unmarshal([]byte(call("GET", project+"/prevention", client, nil, 200)), &view); err != nil {
		t.Fatal(err)
	}
	found = false
	for _, m := range view.Measures {
		if m.ID == measure {
			found = true
			if len(m.Hazards) != 2 || m.Title != "Escala da empresa" {
				t.Fatal("parecer alterou o texto aprovado ou perdeu vínculos")
			}
		}
	}
	if !found {
		t.Fatal("medida aprovada não chegou ao plano")
	}
	step = map[string]any{"stage": "submit", "id": measure, "revision": 4, "title": "Nova redação", "rationale": "Revisão posterior", "hazards": []string{h1, h2}}
	call("POST", company, client, step, 204)
	step = map[string]any{"stage": "support", "id": measure, "revision": 5, "rationale": "Novo parecer"}
	call("POST", technical, reviewer, step, 204)
	step["stage"], step["revision"], step["rationale"] = "reject", 6, "Manter o original"
	call("POST", company, client, step, 204)
	if !strings.Contains(call("GET", project, client, nil, 200), "Escala da empresa") {
		t.Fatal("recusa eliminou aprovação anterior")
	}
	// Gestão própria também comporta vários perigos, sem duplicar a medida.
	local := map[string]any{"id": direct, "decision": "create", "title": "Ajuste interno", "hazards": []string{h1, h2}}
	call("POST", project+"/prevention/decisions", client, local, 204)
	call("POST", project+"/prevention/decisions", client, local, 204)
	var links int
	if err := db.QueryRow(t.Context(), "SELECT count(*) FROM rumo.prevention_hazard_links WHERE cycle_id=$1 AND measure_id=$2", cycle, direct).Scan(&links); err != nil || links != 2 {
		t.Fatal("vínculos de gestão própria divergentes", links, err)
	}
}
