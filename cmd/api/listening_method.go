package main

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Neutral labels describe topics only. A mention may be praise, a complaint,
// a negation or a suggestion. Context belongs to the human review.
var listeningTerms = map[string][]string{
	"Demandas e ritmo de trabalho":      {"sobrecarga", "subcarga", "demandas", "ritmo", "prazo", "prazos", "volume", "ociosidade"},
	"Exigências emocionais":             {"emocional", "emocionais", "desgaste", "atendimento"},
	"Autonomia":                         {"autonomia", "decidir", "microgerenciamento"},
	"Comunicação e mudanças":            {"comunicacao", "comunicacoes", "aviso", "avisos", "mudanca", "mudancas"},
	"Papéis e responsabilidades":        {"funcao", "funcoes", "responsabilidades", "atribuicoes"},
	"Reconhecimento e remuneração":      {"reconhecimento", "salario", "salarios", "beneficio", "beneficios", "elogio"},
	"Liderança e apoio":                 {"chefia", "chefe", "lideranca", "supervisor", "gerente", "apoio"},
	"Justiça no trabalho":               {"justica", "injustica", "favorecimento", "privilegio"},
	"Jornada e vida pessoal":            {"folga", "folgas", "escala", "escalas", "ferias", "jornada", "fim de semana"},
	"Relações entre colegas":            {"colega", "colegas", "convivencia", "equipe"},
	"Trabalho remoto ou isolado":        {"remoto", "isolamento", "home office"},
	"Ambiente físico e ergonomia":       {"calor", "frio", "barulho", "ruido", "ergonomia", "cadeira", "ventilacao"},
	"Respeito e segurança nas relações": {"assedio", "ameaca", "ameacas", "violencia", "agressao", "humilhacao"},
}

func listeningWords(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}

type listeningBase struct {
	completed, writers int
	mentions           map[string]int
}

func (b *listeningBase) add(themes map[string]bool) {
	b.completed++
	if len(themes) == 0 {
		return
	}
	b.writers++
	if b.mentions == nil {
		b.mentions = map[string]int{}
	}
	for t := range themes {
		b.mentions[t]++
	}
}

func topics(open map[string]string) map[string]bool {
	found := map[string]bool{}
	for _, s := range open {
		if strings.TrimSpace(s) == "" {
			continue
		}
		words := listeningWords(s)
		matched := false
		for name, terms := range listeningTerms {
			for _, term := range terms {
				if strings.Contains(words, " "+term+" ") {
					found[name] = true
					matched = true
					break
				}
			}
		}
		if !matched {
			found["Outros assuntos"] = true
		}
	}
	return found
}

type listeningTheme struct {
	CanDraft          bool     `json:"canDraft,omitempty"`
	Basis             string   `json:"basis"`
	FieldVersion      int      `json:"fieldVersion,omitempty"`
	NeedsReview       bool     `json:"needsReview,omitempty"`
	FieldParticipants int      `json:"fieldParticipants,omitempty"`
	Theme             string   `json:"theme"`
	Sector            string   `json:"sector"`
	Scope             string   `json:"scope"`
	People            int      `json:"people,omitempty"`
	Writers           int      `json:"writers,omitempty"`
	Completed         int      `json:"completed,omitempty"`
	Revision          int      `json:"revision"`
	Synthesis         string   `json:"synthesis,omitempty"`
	Sources           []string `json:"sources,omitempty"`
	Released          bool     `json:"released"`
}

func safeCell(n int) bool { return n == 0 || n >= minBase }

// Three disjoint cells support the displayed numerator and its two denominators.
// Check the same cells in the remainder after subtracting all visible sectors.
func cells(b listeningBase, t string) [3]int {
	n := b.mentions[t]
	return [3]int{n, b.writers - n, b.completed - b.writers}
}

func safeCells(c [3]int) bool { return safeCell(c[0]) && safeCell(c[1]) && safeCell(c[2]) }

func listeningThemes(company listeningBase, sectors map[string]*listeningBase, scopes []scoredScope) []listeningTheme {
	if len(scopes) == 0 {
		return nil
	}
	// The same denominators appear on different themes. Choose a consistent
	// partition first so combining cards cannot expose a small writer group.
	var visible []scoredScope
	writers, blank := company.writers, company.completed-company.writers
	for _, s := range scopes[1:] {
		b := sectors[s.ID]
		if b != nil && b.writers >= minBase && safeCell(b.completed-b.writers) {
			visible = append(visible, s)
			writers -= b.writers
			blank -= b.completed - b.writers
		}
	}
	if !safeCell(writers) || !safeCell(blank) {
		visible = nil
	}
	var out []listeningTheme
	for t := range company.mentions {
		remaining := cells(company, t)
		if !safeCells(remaining) {
			continue
		}
		row := func(s scoredScope, b listeningBase) listeningTheme {
			return listeningTheme{Basis: "survey", Theme: t, Sector: s.ID, Scope: s.Name, People: b.mentions[t], Writers: b.writers, Completed: b.completed}
		}
		out = append(out, row(scopes[0], company))
		var eligible []listeningTheme
		for _, s := range visible {
			b := sectors[s.ID]
			if b == nil {
				continue
			}
			c := cells(*b, t)
			if c[0] < minBase || !safeCells(c) {
				continue
			}
			for i, n := range c {
				remaining[i] -= n
			}
			eligible = append(eligible, row(s, *b))
		}
		if safeCells(remaining) {
			out = append(out, eligible...)
		}
	}
	slices.SortFunc(out, func(a, b listeningTheme) int {
		if c := strings.Compare(a.Sector, b.Sector); c != 0 {
			return c
		}
		return strings.Compare(a.Theme, b.Theme)
	})
	return out
}
