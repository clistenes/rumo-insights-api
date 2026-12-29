package main

import (
	"strings"
	"testing"
)

func TestFeedbackNoticeFitsOnSingleSlide(t *testing.T) {
	text := "Setor A · Assédio moral · sob apuração · " + protectedOrigins
	pages := slidePages([]string{"a\nb\nc\nd\ne\nf", text})
	if len(pages) != 2 || strings.Join(pages[1], " ") != text {
		t.Fatalf("aviso dividido: %v", pages)
	}
	if len(slidePages([]string{strings.Repeat("a\n", 15)})) != 3 {
		t.Fatal("texto longo truncado")
	}
}

func TestDocumentActionLabels(t *testing.T) {
	lines := originLines(scoredScope{Name: "Empresa toda", Reports: []referral{{Type: "D22", Protection: protectedOrigins}}})
	if len(lines) != 1 || !strings.Contains(lines[0], "Violência física") || strings.Contains(lines[0], "D22") || !strings.Contains(lines[0], protectedOrigins) {
		t.Fatal(lines)
	}
	if reportDeadline("2027-01-02T01:23:00Z") != "01/01/2027" {
		t.Fatal("prazo fora do fuso do ciclo")
	}
}
