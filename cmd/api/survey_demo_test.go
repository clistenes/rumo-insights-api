//go:build rumo_demo

package main

import (
	"fmt"
	"testing"
)

func TestScoringEligibilityUsesDisplayedPosition(t *testing.T) {
	def := surveyDefinition{Scales: map[string][]surveyOption{
		"five":    {{4}, {3}, {2}, {1}, {0}},
		"reverse": {{0}, {1}, {2}, {3}, {4}},
		"four":    {{3}, {2}, {1}, {0}},
	}}
	for i := range 40 {
		def.Items = append(def.Items, surveyItem{ID: fmt.Sprint(i + 1), Scale: "five"})
	}
	def.Items[1].Scale = "reverse"
	def.Items[12].Scale = "four"
	for _, tc := range []struct {
		name                         string
		position                     int
		useLast, changeOne, eligible bool
	}{
		{"sempre primeira", 0, false, false, false},
		{"sempre intermediária", 2, false, false, false},
		{"sempre última em escalas diferentes", 0, true, false, false},
		{"39 de 40", 0, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers := map[string]*int{}
			for i, item := range def.Items {
				pos := tc.position
				if tc.useLast {
					pos = len(def.Scales[item.Scale]) - 1
				}
				if tc.changeOne && i == 1 {
					pos++
				}
				answers[item.ID] = &pos
			}
			eligible, err := def.scoringEligible(surveySubmission{Answers: answers})
			if err != nil || eligible != tc.eligible {
				t.Fatalf("elegível = %v, erro = %v", eligible, err)
			}
			answers[def.Items[0].ID] = nil
			if _, err := def.scoringEligible(surveySubmission{Answers: answers}); err == nil {
				t.Fatal("posição ausente aceita")
			}
		})
	}
}
