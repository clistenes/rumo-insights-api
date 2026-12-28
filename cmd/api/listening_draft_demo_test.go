//go:build rumo_demo

package main

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestListeningDraftPrivacy(t *testing.T) {
	group := func(n int) map[string]bool {
		members := map[string]bool{}
		for i := range n {
			members[strconv.Itoa(i)] = true
		}
		return members
	}
	for _, test := range []struct {
		people, mentions int
		show             bool
	}{
		{4, 4, false}, {5, 4, false}, {5, 5, true}, {6, 5, false}, {9, 5, false}, {10, 5, true}, {10, 10, true},
	} {
		draft := composeListeningDraft("survey", test.people, map[string]map[string]bool{"Autonomia": group(test.mentions), "Nome privado": group(test.people)})
		if (draft != "") != test.show || strings.Contains(draft, "Nome privado") {
			t.Fatalf("base %d, menções %d, rascunho %q", test.people, test.mentions, draft)
		}
	}
	groups := map[string]map[string]bool{}
	for label := range listeningTerms {
		if listeningQuestions[label] == "" {
			t.Fatal("tema sem questão", label)
		}
		groups[label] = group(5)
	}
	draft := composeListeningDraft("fieldwork", 5, groups)
	if !strings.Contains(draft, "registros de campo") || utf8.RuneCountInString(draft) > 2000 {
		t.Fatal("rascunho de campo incompatível com o editor")
	}
}

func TestListeningIdentifiers(t *testing.T) {
	const ordinary = "Organização do trabalho no turno das 8h."
	if minimizeListeningText(ordinary) != ordinary {
		t.Fatal("o texto coletivo foi alterado")
	}
	for _, value := range []string{
		"pessoa@dominio.test", "https://exemplo.test/perfil", "@pessoa", "123.456.789-00", "(85) 99999-8888",
		"Matrícula: ID-23", "Nome: Pessoa Fictícia", "34df5d87-902f-45b1-a257-6a95acb4e321",
	} {
		got := minimizeListeningText(value + ". Há autonomia no turno das 8h.")
		if strings.Contains(got, "pessoa@") || strings.Contains(got, value) || !strings.HasSuffix(got, "Há autonomia no turno das 8h.") {
			t.Errorf("minimização divergente para %q: %q", value, got)
		}
	}
}
