//go:build rumo_oidc_test

package main

import (
	"crypto/rand"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualListening(t *testing.T, call func(string, string, *http.Cookie, any, int) string, base string, reviewer, owner *http.Cookie) {
	path := base + "/listening"
	field := path + "/fieldwork"
	call("POST", field+"/suggest", reviewer, map[string]string{"note": "Nota fictícia."}, http.StatusMethodNotAllowed)
	themes := func(session *http.Cookie) []listeningTheme {
		t.Helper()
		var result []listeningTheme
		if err := json.Unmarshal([]byte(call("GET", path, session, nil, 200)), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	var survey listeningTheme
	for _, row := range themes(reviewer) {
		if row.Basis == "survey" && row.Sector == "" && row.Theme == "Demandas e ritmo de trabalho" {
			survey = row
		}
	}
	if survey.People != 7 || len(themes(owner)) != 0 {
		t.Fatal("escuta quantitativa ou liberação inicial divergente")
	}
	apply := func(row listeningTheme, action string, rev int, session *http.Cookie, want int) {
		t.Helper()
		call("POST", path, session, map[string]any{"basis": row.Basis, "theme": row.Theme, "sector": row.Sector, "fieldVersion": row.FieldVersion, "revision": rev, "action": action, "synthesis": "Síntese coletiva revisada"}, want)
	}
	apply(survey, "review", 0, owner, 404)
	apply(survey, "review", 0, reviewer, 204)
	apply(survey, "release", 1, reviewer, 204)
	if len(themes(owner)) != 1 {
		t.Fatal("síntese revisada ausente")
	}
	apply(survey, "withhold", 1, reviewer, 204)
	newID := func() string {
		var id pgtype.UUID
		if _, err := rand.Read(id.Bytes[:]); err != nil {
			t.Fatal(err)
		}
		id.Bytes[6] = 0x40 | id.Bytes[6]&15
		id.Bytes[8] = 0x80 | id.Bytes[8]&63
		id.Valid = true
		return id.String()
	}
	people := make([]string, 5)
	for i := range people {
		people[i] = newID()
	}
	note := map[string]any{"id": newID(), "sector": "", "theme": "Organização do turno", "source": "Grupo de discussão", "note": "Registro privado de campo", "participants": people}
	call("POST", field, owner, note, 404)
	call("POST", field, reviewer, note, 204)
	call("POST", field, reviewer, note, 204)
	call("GET", field, owner, nil, 404)
	if !strings.Contains(call("GET", field, reviewer, nil, 200), people[0]) {
		t.Fatal("caderno da revisão incompleto")
	}
	var group listeningTheme
	for _, row := range themes(reviewer) {
		if row.Basis == "fieldwork" && row.Sector == "" {
			group = row
		}
	}
	if group.People != 5 || group.FieldParticipants != 5 || group.FieldVersion != 1 {
		t.Fatal("grupo de campo repetido ou somado à pesquisa")
	}
	apply(group, "review", 0, reviewer, 204)
	apply(group, "release", 1, reviewer, 204)
	visible := call("GET", path, owner, nil, 200)
	if !strings.Contains(visible, "Síntese coletiva revisada") || strings.Contains(visible, people[0]) || strings.Contains(visible, "Registro privado de campo") || strings.Contains(visible, "fieldParticipants") {
		t.Fatal("síntese da cliente contém material reservado ou contagens de campo")
	}
	note["id"] = newID()
	note["participants"] = []string{}
	note["source"] = "Análise documental"
	call("POST", field, reviewer, note, 204)
	if len(themes(owner)) != 0 {
		t.Fatal("fonte nova manteve síntese antiga publicada")
	}
}
