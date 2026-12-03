package main

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

type surveyItem struct {
	ID      string   `json:"id"`
	Scale   string   `json:"escala"`
	Origins []string `json:"comp"`
}

type openQuestion struct {
	ID   string `json:"id"`
	Text string `json:"texto"`
}

type surveyOption struct {
	Value int `json:"valor"`
}

type surveyDefinition struct {
	Items      []surveyItem              `json:"itens"`
	Scales     map[string][]surveyOption `json:"escalas"`
	Open       []openQuestion            `json:"abertas"`
	Additional []openQuestion            `json:"adicionais"`
}

type surveySubmission struct {
	Sector  pgtype.UUID         `json:"sectorId"`
	Key     string              `json:"key"`
	Consent bool                `json:"consent"`
	Answers map[string]*int     `json:"answers"`
	Open    map[string]string   `json:"open"`
	Origins map[string][]string `json:"origins"`
}

type answerError string

func (e answerError) Error() string { return string(e) }

// Positions refer to the displayed order, including reversed scale 1B. The
// last option can have a different numerical index across scales.
func (d surveyDefinition) scoringEligible(s surveySubmission) (bool, error) {
	if len(d.Items) == 0 {
		return false, errors.New("cycle has no instrument items")
	}
	if len(s.Answers) != len(d.Items) {
		return false, answerError("Responda a todos os itens fechados.")
	}
	samePosition, allLast := true, true
	firstPosition := -1
	for _, item := range d.Items {
		options := d.Scales[item.Scale]
		position := s.Answers[item.ID]
		if position == nil || *position < 0 || *position >= len(options) {
			return false, answerError("Revise as opções marcadas nos itens fechados.")
		}
		if firstPosition < 0 {
			firstPosition = *position
		}
		samePosition = samePosition && *position == firstPosition
		allLast = allLast && *position == len(options)-1
	}
	for id, origins := range s.Origins {
		idx := slices.IndexFunc(d.Items, func(i surveyItem) bool { return i.ID == id })
		if idx < 0 {
			return false, answerError("Item de origem inválido.")
		}
		item := d.Items[idx]
		if len(item.Origins) == 0 || len(origins) == 0 || len(origins) > len(item.Origins) || d.Scales[item.Scale][*s.Answers[id]].Value == 0 {
			return false, answerError("Revise as origens marcadas.")
		}
		seen := map[string]bool{}
		for _, origin := range origins {
			if !slices.Contains(item.Origins, origin) || seen[origin] {
				return false, answerError("Origem inválida ou repetida.")
			}
			seen[origin] = true
		}
		slices.Sort(origins)
	}
	for id, value := range s.Open {
		match := func(q openQuestion) bool { return q.ID == id }
		if (!slices.ContainsFunc(d.Open, match) && !slices.ContainsFunc(d.Additional, match)) || utf8.RuneCountInString(value) > 2000 || strings.ContainsRune(value, 0) {
			return false, answerError("Revise as perguntas abertas (até 2.000 caracteres por resposta).")
		}
	}
	return !samePosition && !allLast, nil
}
