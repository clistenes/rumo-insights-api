package main

import (
	"errors"
	"github.com/jackc/pgx/v5/pgtype"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type sectorPopulation struct {
	ID       pgtype.UUID `json:"id"`
	Eligible int32       `json:"eligible"`
}

func validPopulation(sectors []sectorPopulation, eligible int32) bool {
	var total int64
	seen := map[pgtype.UUID]bool{}
	for _, sector := range sectors {
		if !sector.ID.Valid || seen[sector.ID] || sector.Eligible < 1 {
			return false
		}
		seen[sector.ID] = true
		total += int64(sector.Eligible)
	}
	return len(sectors) == 0 || total == int64(eligible)
}

type cyclePreparation struct {
	Name                string
	Purpose             string
	Eligible            int32
	Deadline            time.Time
	MatrixSize          int
	ClosingMessage      string
	Sectors             []sectorPopulation
	AdditionalQuestions []string
}

func (in *cyclePreparation) prepare() ([]openQuestion, error) {
	in.Name, in.Purpose, in.ClosingMessage = strings.TrimSpace(in.Name), strings.TrimSpace(in.Purpose), strings.TrimSpace(in.ClosingMessage)
	if strings.ContainsRune(in.Name+in.Purpose+in.ClosingMessage, 0) || in.Name == "" || utf8.RuneCountInString(in.Name) > 200 || in.Purpose == "" || utf8.RuneCountInString(in.Purpose) > 1000 ||
		in.Eligible < 1 || !in.Deadline.After(time.Now()) || (in.MatrixSize != 4 && in.MatrixSize != 5) || utf8.RuneCountInString(in.ClosingMessage) > 2000 {
		return nil, errors.New("Revise o nome, a finalidade, a população, a matriz, a mensagem e o prazo futuro do ciclo.")
	}
	if !validPopulation(in.Sectors, in.Eligible) {
		return nil, errors.New("Informe a população de cada setor e confira o total de elegíveis.")
	}
	if in.Sectors == nil {
		in.Sectors = []sectorPopulation{}
	}
	return cycleQuestions(in.AdditionalQuestions)
}
func cycleQuestions(labels []string) ([]openQuestion, error) {
	questions := make([]openQuestion, 0, len(labels))
	for i, text := range labels {
		text = strings.TrimSpace(text)
		if text == "" || utf8.RuneCountInString(text) > 500 || strings.ContainsRune(text, 0) {
			return nil, errors.New("Revise o texto das perguntas complementares (até 500 caracteres cada).")
		}
		questions = append(questions, openQuestion{ID: "extra-" + strconv.Itoa(i+1), Text: text})
	}
	return questions, nil
}
