package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type listeningDraftRequest struct {
	Basis, Theme           string
	Revision, FieldVersion int
}

func (in listeningDraftRequest) check(ctx context.Context, tx pgx.Tx, ac assessmentAccess) (int, error) {
	if !ac.reviewer {
		return 0, pgx.ErrNoRows
	}
	rows, err := loadListening(ctx, tx, ac)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if row.Basis != in.Basis || row.Theme != in.Theme || row.Sector != "" {
			continue
		}
		if row.FieldVersion != in.FieldVersion || row.Revision != in.Revision {
			return 0, cycleError("As fontes ou a síntese mudaram. Confira a versão atual antes de gerar outro rascunho.")
		}
		return row.People, nil
	}
	return 0, pgx.ErrNoRows
}

// The map exists only during this request. Only text goes to the classifier.
// Identical text is classified once, even across forms, and the same writer
// counts once per proposed topic across all their answers or field notes.
type draftTexts map[string][]string

func (in listeningDraftRequest) texts(ctx context.Context, tx pgx.Tx, ac assessmentAccess) (draftTexts, error) {
	texts := draftTexts{}
	if in.Basis == "fieldwork" {
		rows, err := tx.Query(ctx, `SELECT n.context_note,array_agg(p.participant_code::text)
            FROM rumo.listening_fieldwork n JOIN rumo.listening_fieldwork_participants p ON p.fieldwork_id=n.id
            WHERE n.organization_id=$1 AND n.cycle_id=$2 AND lower(n.theme)=lower($3)
            GROUP BY n.id,n.context_note`, ac.org, ac.cycle, in.Theme)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var note string
			var codes []string
			if err := rows.Scan(&note, &codes); err != nil {
				return nil, err
			}
			texts[note] = append(texts[note], codes...)
		}
		return texts, rows.Err()
	}
	rows, err := tx.Query(ctx, `SELECT optional_answers->'open' FROM rumo_survey.submissions
        WHERE organization_id=$1 AND cycle_id=$2`, ac.org, ac.cycle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for i := 0; rows.Next(); i++ {
		var open map[string]string
		if err := rows.Scan(&open); err != nil {
			return nil, err
		}
		for key, answer := range open {
			if topics(map[string]string{key: answer})[in.Theme] {
				text := strings.TrimSpace(answer)
				texts[text] = append(texts[text], fmt.Sprint(i))
			}
		}
	}
	return texts, rows.Err()
}

var listeningQuestions = map[string]string{
	"Autonomia":                         "Em quais situações a equipe consegue decidir como organizar o trabalho?",
	"Ambiente físico e ergonomia":       "Quais condições do posto facilitam ou dificultam as tarefas?",
	"Comunicação e mudanças":            "Como as mudanças são comunicadas antes de entrar em vigor?",
	"Demandas e ritmo de trabalho":      "Em que momentos o volume de tarefas e o tempo disponível se distanciam?",
	"Exigências emocionais":             "Que situações exigem mais esforço emocional e que apoio está disponível?",
	"Jornada e vida pessoal":            "Como os horários afetam a rotina fora do trabalho?",
	"Justiça no trabalho":               "Como a equipe entende os critérios usados nas decisões?",
	"Liderança e apoio":                 "Em quais situações a equipe consegue orientação da supervisão?",
	"Papéis e responsabilidades":        "Em quais etapas é preciso esclarecer quem responde pela tarefa?",
	"Reconhecimento e remuneração":      "Como as contribuições da equipe são reconhecidas?",
	"Relações entre colegas":            "O que facilita ou dificulta a cooperação entre colegas?",
	"Respeito e segurança nas relações": "Que condições ajudam a manter relações respeitosas e seguras?",
	"Trabalho remoto ou isolado":        "Como a equipe mantém contato e recebe apoio quando trabalha a distância ou em isolamento?",
}

func composeListeningDraft(basis string, people int, groups map[string]map[string]bool) string {
	var labels []string
	for label, members := range groups {
		if len(members) >= minBase && len(members) <= people && safeCell(people-len(members)) && listeningQuestions[label] != "" {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	if len(labels) == 0 {
		return ""
	}
	source := "Nas respostas abertas"
	if basis == "fieldwork" {
		source = "Nos registros de campo com participantes"
	}
	var questions []string
	for _, label := range labels {
		questions = append(questions, listeningQuestions[label])
	}
	draft := source + ", a análise inicial identificou referências a " + strings.Join(labels, ", ") + ". " + strings.Join(questions, " ")
	return draft
}
