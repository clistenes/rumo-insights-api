//go:build rumo_demo

package main

import (
	"strings"
	"testing"
)

func TestMethodPassageKeepsOriginalLineNumbers(t *testing.T) {
	input := "\n\n" + strings.Repeat("Opção = 1\n", 16) + "\nÚltima linha"
	first, err := (methodPassage{Start: 1}).excerpt(input)
	if err != nil || len(first.Lines) != 16 || first.Lines[0].Number != 3 || first.Next != 20 {
		t.Fatalf("primeiro trecho inesperado: %+v (%v)", first, err)
	}
	last, err := (methodPassage{Start: first.Next}).excerpt(input)
	if err != nil || len(last.Lines) != 1 || last.Lines[0].Text != "Última linha" || last.Next != 0 {
		t.Fatalf("trecho final inesperado: %+v (%v)", last, err)
	}
	if _, err := (methodPassage{Start: 1}).excerpt(strings.Repeat("a", 1301)); err == nil {
		t.Fatal("linha longa foi truncada silenciosamente")
	}
}
