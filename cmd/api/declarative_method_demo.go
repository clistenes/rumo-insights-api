//go:build rumo_demo

package main

import (
	"fmt"
	"math"
	"strings"
)

type methodOption struct {
	Label string   `json:"label"`
	Score *float64 `json:"score"`
}
type methodItem struct {
	ID        string         `json:"id"`
	Text      string         `json:"text"`
	Reference string         `json:"reference"`
	Options   []methodOption `json:"options"`
}
type methodBand struct {
	Through *float64 `json:"through"`
	Label   string   `json:"label"`
}
type methodDimension struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Items          []string     `json:"items"`
	Operation      string       `json:"operation"`
	Decimals       *int         `json:"decimals"`
	Interpretation string       `json:"interpretation"`
	Bands          []methodBand `json:"bands,omitempty"`
	Reference      string       `json:"reference"`
}
type methodScore struct {
	Score *float64 `json:"score"`
	Band  string   `json:"band,omitempty"`
}
type methodExample struct {
	Reference string                 `json:"reference"`
	Answers   map[string]int         `json:"answers"`
	Expected  map[string]methodScore `json:"expected"`
}
type declarativeMethod struct {
	Items      []methodItem      `json:"items"`
	Dimensions []methodDimension `json:"dimensions"`
	Examples   []methodExample   `json:"examples"`
}

func (d methodDimension) interpretationValid() bool {
	if d.Interpretation == "score_only" {
		return len(d.Bands) == 0
	}
	if d.Interpretation != "bands" || len(d.Bands) == 0 {
		return false
	}
	high := math.Inf(-1)
	labels := map[string]bool{}
	for i, b := range d.Bands {
		if strings.TrimSpace(b.Label) == "" || labels[b.Label] {
			return false
		}
		labels[b.Label] = true
		if i == len(d.Bands)-1 {
			return b.Through == nil
		}
		if b.Through == nil || *b.Through <= high {
			return false
		}
		high = *b.Through
	}
	return false
}
func (def declarativeMethod) issues(rights string, manual bool) []string {
	issues := []string{}
	if !manual {
		issues = append(issues, "Anexe o manual técnico de referência.")
	}
	if strings.TrimSpace(rights) == "" {
		issues = append(issues, "Registre os direitos de uso e sua referência.")
	}
	if len(def.Items) == 0 {
		issues = append(issues, "Informe os itens e as opções documentadas.")
	}
	options := map[string][]methodOption{}
	for _, i := range def.Items {
		_, duplicate := options[i.ID]
		if strings.TrimSpace(i.ID) == "" || duplicate || strings.TrimSpace(i.Text) == "" || strings.TrimSpace(i.Reference) == "" || len(i.Options) < 2 {
			issues = append(issues, "Confira o identificador, o texto, a fonte e as opções de cada item.")
			break
		}
		options[i.ID] = i.Options
		labels := map[string]bool{}
		for _, o := range i.Options {
			if strings.TrimSpace(o.Label) == "" || labels[o.Label] || o.Score == nil {
				issues = append(issues, "O item "+i.ID+" tem opção ou valor de pontuação incompleto.")
				break
			}
			labels[o.Label] = true
		}
	}
	if len(def.Dimensions) == 0 {
		issues = append(issues, "Informe as dimensões e a fórmula documentada de cada uma.")
	}
	dims := map[string]bool{}
	for _, d := range def.Dimensions {
		if strings.TrimSpace(d.ID) == "" || dims[d.ID] || strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Reference) == "" || len(d.Items) == 0 {
			issues = append(issues, "Confira a identificação, a referência e os itens de cada dimensão.")
			break
		}
		dims[d.ID] = true
		if d.Operation != "sum" && d.Operation != "mean" {
			issues = append(issues, "Fórmula ausente ou sem suporte do motor na dimensão "+d.ID+".")
		}
		if d.Decimals == nil || *d.Decimals < 0 || *d.Decimals > 12 || !d.interpretationValid() {
			issues = append(issues, "Confira o arredondamento e a interpretação documentados de "+d.ID+".")
		}
		used := map[string]bool{}
		for _, id := range d.Items {
			if len(options[id]) == 0 || used[id] {
				issues = append(issues, "Vínculo de item inválido em "+d.ID+".")
				break
			}
			used[id] = true
		}
	}
	if len(def.Examples) == 0 {
		issues = append(issues, "Inclua gabaritos de referência para conferir a pontuação.")
	}
	if len(issues) > 0 {
		return issues
	}
	for i, test := range def.Examples {
		if !def.matches(options, test) {
			issues = append(issues, fmt.Sprintf("O gabarito %d está incompleto ou diverge do cálculo documentado.", i+1))
		}
	}
	return issues
}
func (def declarativeMethod) matches(options map[string][]methodOption, test methodExample) bool {
	if strings.TrimSpace(test.Reference) == "" || len(test.Expected) != len(def.Dimensions) || len(test.Answers) != len(options) {
		return false
	}
	for id, opts := range options {
		index, ok := test.Answers[id]
		if !ok || index < 0 || index >= len(opts) {
			return false
		}
	}
	for _, d := range def.Dimensions {
		sum := 0.0
		for _, id := range d.Items {
			sum += *options[id][test.Answers[id]].Score
		}
		if d.Operation == "mean" {
			sum /= float64(len(d.Items))
		}
		factor := math.Pow10(*d.Decimals)
		score := math.Round(sum*factor) / factor
		expected, ok := test.Expected[d.ID]
		if !ok || expected.Score == nil || score != *expected.Score {
			return false
		}
		band := ""
		for _, b := range d.Bands {
			if b.Through == nil || score <= *b.Through {
				band = b.Label
				break
			}
		}
		if band != expected.Band {
			return false
		}
	}
	return true
}
