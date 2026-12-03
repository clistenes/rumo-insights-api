//go:build rumo_demo

package main

import "testing"

func TestClassBoundaries(t *testing.T) {
	for _, tc := range []struct {
		value            float64
		risk, protection string
	}{
		{0, "Favorável", "Desfavorável"}, {33.33, "Favorável", "Desfavorável"},
		{33.34, "Atenção", "Atenção"}, {66.66, "Atenção", "Atenção"},
		{66.67, "Atenção", "Favorável"}, {66.68, "Desfavorável", "Favorável"},
	} {
		if got := scoreClass("risco", tc.value); got != tc.risk {
			t.Errorf("risco %v: %s", tc.value, got)
		}
		if got := scoreClass("protecao", tc.value); got != tc.protection {
			t.Errorf("proteção %v: %s", tc.value, got)
		}
	}
}

func TestMatrixBoundariesAndProducts(t *testing.T) {
	for _, tc := range []struct{ percent, p4, p5 int }{
		{0, 0, 0}, {1, 1, 1}, {9, 1, 1}, {10, 2, 2}, {24, 2, 2}, {25, 3, 3}, {49, 3, 3}, {50, 4, 4}, {74, 4, 4}, {75, 4, 5}, {100, 4, 5},
	} {
		for _, size := range []int{4, 5} {
			for severity := 1; severity <= size; severity++ {
				h := hazardRule{S4: severity, S5: severity}
				r := matrixRisk(h, size, tc.percent, 100)
				want := tc.p4
				if size == 5 {
					want = tc.p5
				}
				if r.Probability != want || r.Severity != severity || r.Prevalence != float64(tc.percent) {
					t.Fatalf("%dx%d, %d%%, S=%d: %+v", size, size, tc.percent, severity, r)
				}
				bands := []string{"Baixo", "Baixo", "Baixo", "Baixo", "Moderado", "Moderado", "Moderado", "", "Alto", "Alto", "", "", "Crítico", "", "", "", "Crítico"}
				if size == 5 {
					bands = []string{"Baixo", "Baixo", "Baixo", "Baixo", "Baixo", "Moderado", "Moderado", "", "Moderado", "Moderado", "Alto", "", "Alto", "", "", "Crítico", "Crítico", "", "", "", "Crítico", "", "", "", "", "Crítico"}
				}
				if r.Level != bands[want*severity] {
					t.Errorf("matriz %d produto %d: %s", size, want*severity, r.Level)
				}
			}
		}
	}
}

// Use explicit denominators and different subdimension prevalences, so taking
// the first dimension or averaging both cannot produce the expected answer.
func TestFourCompositeHazards(t *testing.T) {
	g := newRollup(cycleSector{Name: "Empresa toda"})
	g.valid = 20
	for _, rule := range assessmentMethod.Subdimensions {
		g.totals[rule.ID] = &measureTotal{n: 20}
	}
	pairs := map[string][2]string{
		"Excesso de demandas (sobrecarga)": {"D01", "D02"},
		"Baixo controle e baixa autonomia": {"D04", "D05"},
		"Baixa justiça organizacional":     {"D15", "D16"},
		"Falta de suporte da liderança":    {"D11", "D12"},
	}
	for _, pair := range pairs {
		g.totals[pair[0]].bad = 2
		g.totals[pair[1]].bad = 5
	}
	e := assessmentEngine{company: g, rules: assessmentMethod.Subdimensions, frozen: frozenAssessment{MatrixSize: 4}}
	count := 0
	for _, h := range e.scoreScope(g).Risks {
		if _, ok := pairs[h.Name]; ok {
			count++
			if h.Prevalence != 25 || h.Probability != 3 {
				t.Fatalf("%s: %+v", h.Name, h)
			}
		}
	}
	if count != 4 {
		t.Fatalf("somente %d compostos", count)
	}
}

func TestIncompleteDimensionAndInverse(t *testing.T) {
	itemA, itemB := surveyItem{ID: "1A", Scale: "normal"}, surveyItem{ID: "1B", Scale: "inverse"}
	instrument := surveyDefinition{Scales: map[string][]surveyOption{"normal": {{4}, {3}, {2}, {1}, {0}}, "inverse": {{0}, {1}, {2}, {3}, {4}}}}
	rule := dimensionRule{ID: "D01", Items: []string{"1A", "1B"}, Direction: "risco"}
	e := assessmentEngine{frozen: frozenAssessment{Instrument: instrument}, rules: []dimensionRule{rule},
		company: newRollup(cycleSector{}), items: map[string]surveyItem{"1A": itemA, "1B": itemB}, maxValue: map[string]int{"1A": 4, "1B": 4}}
	zero, one := 0, 1
	for range 5 {
		if err := e.add("", true, map[string]*int{"1A": &one, "1B": &zero}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.add("", true, map[string]*int{"1A": &zero}, nil); err != nil {
		t.Fatal(err)
	}
	data := e.scoreScope(e.company)
	if data.Base != 6 || len(data.Indicators) != 1 {
		t.Fatalf("%+v", data)
	}
	i := data.Indicators[0]
	if i.Base != 5 || *i.MeanSum != 3 || *i.Mean != 37.5 {
		t.Fatalf("%+v", i)
	}
}

func TestSecondarySuppression(t *testing.T) {
	g := newRollup(cycleSector{})
	g.valid = 11
	g.completed = 11
	e := assessmentEngine{company: g, sectors: map[string]*rollup{}}
	for id, n := range map[string]int{"a": 5, "b": 5, "c": 1} {
		s := newRollup(cycleSector{ID: id})
		s.valid = n
		s.completed = n
		e.sectors[id] = s
	}
	visible := e.visibleSectors()
	if len(visible) != 1 || visible[0].valid != 5 {
		t.Fatalf("residual of one disclosed: %+v", visible)
	}
	visible[0].reports["D20"] = map[string]int{"a": 5}
	if counts, reason := companyOrigins(map[string]int{"a": 6}, visible, "D20"); counts != nil || reason != protectedOrigins {
		t.Fatal("small origin residual disclosed")
	}
}
