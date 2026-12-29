package main

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type privateListeningModel struct {
	base, model, digest            string
	monthly, inputRate, outputRate int
	client                         *http.Client
}

// OIDC has its own opt-in. No fallback to demo variables, DNS, proxies, cloud
// models or redirects. The operator pins a local model and its cost schedule.
func privateListeningConfig() *privateListeningModel {
	get := func(key string) string { return strings.TrimSpace(os.Getenv("RUMO_ESCUTA_PRIVADA_" + key)) }
	u, err := url.Parse(get("URL"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil
	}
	host, err := netip.ParseAddr(u.Hostname())
	if err != nil || host.Zone() != "" || !(host.IsLoopback() || host.IsPrivate()) {
		return nil
	}
	p := &privateListeningModel{base: u.Scheme + "://" + u.Host, model: get("MODELO"), digest: strings.ToLower(get("SHA256"))}
	digest, err := hex.DecodeString(p.digest)
	if err != nil || len(digest) != 32 || !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,119}$`).MatchString(p.model) || strings.Contains(strings.ToLower(p.model), "cloud") {
		return nil
	}
	for key, target := range map[string]*int{"OPERACOES_MES": &p.monthly, "ENTRADA_CENTAVOS_MILHAO": &p.inputRate, "SAIDA_CENTAVOS_MILHAO": &p.outputRate} {
		value, err := strconv.Atoi(get(key))
		if err != nil || value < 0 || value > 100000000 {
			return nil
		}
		*target = value
	}
	if p.monthly == 0 {
		return nil
	}
	p.client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return p
}

// Never interpolate a note, theme, participant code, original word, count or
// customer label. Emit only fixed collective categories in canonical order.
func privateListeningGroups(texts draftTexts, people int, single bool) map[string]map[string]bool {
	groups := map[string]map[string]bool{}
	for note, ids := range texts {
		for category := range topics(map[string]string{"": note}) {
			if listeningQuestions[category] == "" {
				continue
			}
			if groups[category] == nil {
				groups[category] = map[string]bool{}
			}
			for _, id := range ids {
				groups[category][id] = true
			}
		}
	}
	for label, ids := range groups {
		if !single && (len(ids) < minBase || len(ids) > people || !safeCell(people-len(ids))) {
			delete(groups, label)
		}
	}
	return groups
}

func (p *privateListeningModel) classify(ctx context.Context, groups map[string]map[string]bool) (fieldThemeResult, error) {
	labels := make([]string, 0, len(groups))
	for label := range groups {
		if listeningQuestions[label] != "" {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	bad := errors.New("private listening model unavailable")
	if len(labels) == 0 {
		return fieldThemeResult{}, bad
	}
	ctx, cancel := context.WithTimeout(ctx, 24*time.Second)
	defer cancel()
	if d, err := localModelDigest(ctx, p.client, p.base, p.model); err != nil || d != p.digest {
		return fieldThemeResult{}, bad
	}
	usage, err := generateFieldTheme(ctx, p.client, p.base, p.model, strings.Join(labels, ", "))
	if err != nil || usage.InputTokens > 2048 || usage.OutputTokens > 48 {
		return fieldThemeResult{}, bad
	}
	if d, err := localModelDigest(ctx, p.client, p.base, p.model); err != nil || d != p.digest || (usage.Theme != "" && groups[usage.Theme] == nil) {
		return usage, bad
	}
	return usage, nil
}
