package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
)

const companyAlert = "Empresa toda · relato sob apuração"
const protectedOrigins = "Detalhamento da origem protegido por confidencialidade"

//go:embed method_v8112.json
var methodSource []byte

type dimensionRule struct {
	ID, Name, Domain, Direction string
	Items                       []string
}
type hazardRule struct {
	Name       string
	Dimensions []string
	S4, S5     int
}
type methodRules struct {
	Version                   string
	Dimensions, Subdimensions []dimensionRule
	Hazards                   []hazardRule
	Alternatives              []string
}

var assessmentMethod = func() methodRules {
	var rules methodRules
	if err := json.Unmarshal(methodSource, &rules); err != nil {
		panic(err)
	}
	return rules
}()

type cycleSector struct{ ID, Name string }
type frozenAssessment struct {
	Method     string
	MatrixSize int
	Sectors    []cycleSector
	Instrument surveyDefinition
}

type indicator struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Domain             string   `json:"domain,omitempty"`
	Direction          string   `json:"direction"`
	Base               int      `json:"base"`
	Mean               *float64 `json:"mean,omitempty"`
	MeanSum            *float64 `json:"meanSum,omitempty"`
	Class              string   `json:"class"`
	UnfavorablePercent float64  `json:"unfavorablePercent"`
}

type risk struct {
	Name        string  `json:"name"`
	Probability int     `json:"probability"`
	Severity    int     `json:"severity"`
	Level       string  `json:"level"`
	Prevalence  float64 `json:"prevalence"`
	UnderReview bool    `json:"underReview,omitempty"`
}

type scoredScope struct {
	Reports    []referral  `json:"reports,omitempty"`
	ID         string      `json:"id,omitempty"`
	Name       string      `json:"name"`
	Base       int         `json:"base"`
	Indicators []indicator `json:"indicators,omitempty"`
	Risks      []risk      `json:"risks,omitempty"`
}

type referral struct {
	Type       string         `json:"type"`
	Sector     string         `json:"sector,omitempty"`
	Scope      string         `json:"scope"`
	Origins    map[string]int `json:"origins,omitempty"`
	Protection string         `json:"protection,omitempty"`
}

type assessment struct {
	Notice    string        `json:"notice,omitempty"`
	Scopes    []scoredScope `json:"scopes,omitempty"`
	Referrals []referral    `json:"referrals,omitempty"`
}

type measureTotal struct {
	n, bad           int
	hundredths, sums int64
}
type rollup struct {
	cycleSector
	completed, valid int
	totals           map[string]*measureTotal
	reports          map[string]map[string]int
}

func newRollup(s cycleSector) *rollup {
	return &rollup{cycleSector: s, totals: map[string]*measureTotal{}, reports: map[string]map[string]int{}}
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
func scoreClass(direction string, score float64) string {
	if direction == "exposicao" {
		if score > 0 {
			return "Desfavorável"
		}
		return "Favorável"
	}
	if score <= 33.33 {
		if direction == "risco" {
			return "Favorável"
		}
		return "Desfavorável"
	}
	if score >= 66.67 && direction == "protecao" {
		return "Favorável"
	}
	if score > 66.67 && direction == "risco" {
		return "Desfavorável"
	}
	return "Atenção"
}

type assessmentEngine struct {
	unassigned map[string]bool
	frozen     frozenAssessment
	company    *rollup
	sectors    map[string]*rollup
	rules      []dimensionRule
	items      map[string]surveyItem
	maxValue   map[string]int
}

func newAssessmentEngine(f frozenAssessment) (*assessmentEngine, error) {
	if f.Method != assessmentMethod.Version || (f.MatrixSize != 4 && f.MatrixSize != 5) {
		return nil, errors.New("unsupported frozen assessment method")
	}
	e := &assessmentEngine{unassigned: map[string]bool{}, frozen: f, company: newRollup(cycleSector{Name: "Empresa toda"}), sectors: map[string]*rollup{},
		items: map[string]surveyItem{}, maxValue: map[string]int{}}
	for _, sector := range f.Sectors {
		e.sectors[sector.ID] = newRollup(sector)
	}
	for _, item := range f.Instrument.Items {
		e.items[item.ID] = item
		for _, opt := range f.Instrument.Scales[item.Scale] {
			e.maxValue[item.ID] = max(e.maxValue[item.ID], opt.Value)
		}
	}
	for _, rule := range assessmentMethod.Dimensions {
		if rule.ID != "V11" {
			e.rules = append(e.rules, rule)
		}
	}
	e.rules = append(e.rules, assessmentMethod.Subdimensions...)
	for _, rule := range e.rules {
		for _, id := range rule.Items {
			if e.maxValue[id] <= 0 {
				return nil, errors.New("incomplete frozen instrument")
			}
		}
	}
	return e, nil
}

func (e *assessmentEngine) add(sector string, eligible bool, answers map[string]*int, origins map[string][]string) error {
	groups := []*rollup{e.company}
	if sector != "" {
		group := e.sectors[sector]
		if group == nil {
			return errors.New("submission outside frozen scope")
		}
		groups = append(groups, group)
	}
	values := make(map[string]int, len(answers))
	for id, pos := range answers {
		item, found := e.items[id]
		opts := e.frozen.Instrument.Scales[item.Scale]
		if !found || pos == nil || *pos < 0 || *pos >= len(opts) {
			continue
		}
		values[id] = opts[*pos].Value
	}
	for _, g := range groups {
		g.completed++
		if eligible {
			g.valid++
		}
		for _, id := range []string{"20", "21", "22", "23"} {
			if values[id] <= 0 {
				continue
			}
			typ := "D" + id
			if sector == "" {
				e.unassigned[typ] = true
			}
			if g.reports[typ] == nil {
				g.reports[typ] = map[string]int{}
			}
			seen := map[string]bool{}
			for _, origin := range origins[id] {
				if !seen[origin] && slices.Contains(e.items[id].Origins, origin) {
					g.reports[typ][origin]++
					seen[origin] = true
				}
			}
		}
	}
	if !eligible {
		return nil
	}
	for _, rule := range e.rules {
		sum, count := 0, 0
		for _, id := range rule.Items {
			if value, ok := values[id]; ok {
				sum += value
				count++
			}
		}
		if count != len(rule.Items) {
			continue
		}
		score := round2(float64(sum) * 100 / float64(count*e.maxValue[rule.Items[0]]))
		if rule.Direction == "exposicao" && sum > 0 {
			score = 100
		}
		for _, g := range groups {
			t := g.totals[rule.ID]
			if t == nil {
				t = &measureTotal{}
				g.totals[rule.ID] = t
			}
			t.n++
			t.hundredths += int64(math.Round(score * 100))
			t.sums += int64(sum)
			if scoreClass(rule.Direction, score) == "Desfavorável" {
				t.bad++
			}
		}
	}
	return nil
}

// With several published sectors the residual after subtracting *all* of them
// must also be safe. Withhold one additional sector when needed.
func (e *assessmentEngine) visibleSectors() []*rollup {
	var visible []*rollup
	residual, remaining := e.company.valid, e.company.completed
	for _, s := range e.sectors {
		if s.valid >= minBase {
			visible = append(visible, s)
			residual -= s.valid
			remaining -= s.completed
		}
	}
	sort.Slice(visible, func(i, j int) bool {
		if visible[i].valid != visible[j].valid {
			return visible[i].valid < visible[j].valid
		}
		return visible[i].ID < visible[j].ID
	})
	if remaining > 0 && residual < minBase && len(visible) > 0 {
		visible = visible[1:]
	}
	return visible
}

func matrixRisk(h hazardRule, size int, bad, n int) risk {
	p := 0
	if bad > 0 {
		p = 1
		for _, cut := range []int{10, 25, 50} {
			if bad*100 >= n*cut {
				p++
			}
		}
		if size == 5 && bad*100 >= 75*n {
			p++
		}
	}
	s := h.S4
	if size == 5 {
		s = h.S5
	}
	return risk{Name: h.Name, Probability: p, Severity: s, Level: matrixLevel(size, p, s), Prevalence: round2(100 * float64(bad) / float64(n))}
}

func matrixLegend(size int) [][]string {
	rows := make([][]string, size)
	for prob := range rows {
		rows[prob] = make([]string, size)
		for sev := range rows[prob] {
			rows[prob][sev] = matrixLevel(size, prob+1, sev+1)
		}
	}
	return rows
}

func matrixLevel(size, p, s int) string {
	limits := [3]int{3, 6, 9}
	if size == 5 {
		limits = [3]int{4, 9, 14}
	}
	levels := [4]string{"Baixo", "Moderado", "Alto", "Crítico"}
	idx := 0
	for _, limit := range limits {
		if p*s > limit {
			idx++
		}
	}
	return levels[idx]
}

func (e *assessmentEngine) scoreScope(g *rollup) scoredScope {
	scope := scoredScope{ID: g.ID, Name: g.Name, Base: g.valid}
	allowed := map[string]*measureTotal{}
	for _, rule := range e.rules {
		t := g.totals[rule.ID]
		if t == nil || t.n < minBase {
			continue
		}
		// For historic incomplete dimensions show company-level results only.
		if g != e.company && e.company.totals[rule.ID].n != e.company.valid {
			continue
		}
		allowed[rule.ID] = t
		mean, sum := float64((t.hundredths+int64(t.n)/2)/int64(t.n))/100, round2(float64(t.sums)/float64(t.n))
		value := indicator{ID: rule.ID, Name: rule.Name, Domain: rule.Domain, Direction: rule.Direction, Base: t.n,
			Class: scoreClass(rule.Direction, mean), UnfavorablePercent: round2(100 * float64(t.bad) / float64(t.n))}
		if rule.Direction != "exposicao" {
			value.Mean = &mean
			value.MeanSum = &sum
		} else if t.bad > 0 {
			value.Class = "Desfavorável"
		}
		scope.Indicators = append(scope.Indicators, value)
	}
	for _, h := range assessmentMethod.Hazards {
		var highest *measureTotal
		for _, d := range h.Dimensions {
			t := allowed[d]
			if t == nil {
				highest = nil
				break
			}
			if highest == nil || t.bad*highest.n > highest.bad*t.n {
				highest = t
			}
		}
		if highest == nil {
			continue
		}
		r := matrixRisk(h, e.frozen.MatrixSize, highest.bad, highest.n)
		_, r.UnderReview = g.reports[h.Dimensions[0]]
		scope.Risks = append(scope.Risks, r)
	}
	return scope
}

func originDetail(counts map[string]int) (map[string]int, string) {
	for _, n := range counts {
		if n < minBase {
			return nil, protectedOrigins
		}
	}
	return counts, ""
}

func (e *assessmentEngine) finish() assessment {
	var result assessment
	if len(e.company.reports) > 0 {
		result.Notice = companyAlert
	}
	if e.company.valid < minBase {
		return result
	}
	result.Scopes = append(result.Scopes, e.scoreScope(e.company))
	visible := e.visibleSectors()
	visibleIDs := map[string]bool{}
	for _, s := range visible {
		visibleIDs[s.ID] = true
		result.Scopes = append(result.Scopes, e.scoreScope(s))
	}
	for _, typ := range []string{"D20", "D21", "D22", "D23"} {
		counts, present := e.company.reports[typ]
		if !present {
			continue
		}
		company := referral{Type: typ, Scope: e.company.Name}
		company.Origins, company.Protection = companyOrigins(counts, visible, typ)
		result.Scopes[0].Reports = append(result.Scopes[0].Reports, company)
		fallback := e.unassigned[typ]
		for id, s := range e.sectors {
			if _, has := s.reports[typ]; has && !visibleIDs[id] {
				fallback = true
			}
		}
		if fallback {
			result.Referrals = append(result.Referrals, company)
		}
		for i, s := range visible {
			if sub, ok := s.reports[typ]; ok {
				detail, protection := originDetail(sub)
				item := referral{Type: typ, Sector: s.ID, Scope: s.Name, Origins: detail, Protection: protection}
				result.Scopes[i+1].Reports = append(result.Scopes[i+1].Reports, item)
				result.Referrals = append(result.Referrals, item)
			}
		}
	}
	return result
}

// Totals and individual sector disclosures can be combined. Check the residual
// after subtracting every disclosed sector and withhold the full origin table
// whenever a sector or that residual contains a small positive count.
func companyOrigins(counts map[string]int, visible []*rollup, typ string) (map[string]int, string) {
	origins, protection := originDetail(counts)
	if protection != "" {
		return nil, protection
	}
	rest := map[string]int{}
	for k, v := range counts {
		rest[k] = v
	}
	for _, s := range visible {
		for k, v := range s.reports[typ] {
			if v < minBase {
				return nil, protectedOrigins
			}
			rest[k] -= v
		}
	}
	for _, n := range rest {
		if n > 0 && n < minBase {
			return nil, protectedOrigins
		}
	}
	return origins, ""
}
