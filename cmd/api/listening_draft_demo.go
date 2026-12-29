//go:build rumo_demo

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

func (m localFieldModel) listeningDraft(ctx context.Context, basis string, people int, texts draftTexts) (string, fieldThemeResult, error) {
	var usage fieldThemeResult
	groups := map[string]map[string]bool{}
	for _, text := range slices.Sorted(maps.Keys(texts)) {
		result, err := m.suggest(ctx, text)
		if err != nil {
			return "", usage, err
		}
		if usage.ModelDigest != "" && usage.ModelDigest != result.ModelDigest {
			return "", usage, errors.New("model changed between notes")
		}
		usage.ModelDigest = result.ModelDigest
		usage.InputTokens += result.InputTokens
		usage.OutputTokens += result.OutputTokens
		if result.Theme == "" {
			continue
		}
		if groups[result.Theme] == nil {
			groups[result.Theme] = map[string]bool{}
		}
		for _, id := range texts[text] {
			groups[result.Theme][id] = true
		}
	}
	return composeListeningDraft(basis, people, groups), usage, nil
}

func (api demoAPI) localDraftHandler(provider localFieldModel) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in listeningDraftRequest
		if !readJSON(w, r, &in) {
			return
		}
		ctx := r.Context()
		var texts draftTexts
		var people int
		err := api.assessmentAccessFor(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
			var err error
			people, err = in.check(ctx, tx, ac)
			if err != nil {
				return err
			}
			texts, err = in.texts(ctx, tx, ac)
			return err
		})
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		if len(texts) == 0 {
			http.Error(w, "Não há registros suficientes para preparar o rascunho.", 409)
			return
		}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fieldThemeTimeout + 5*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "Não foi possível iniciar a análise.", 503)
			return
		}
		inference, cancel := context.WithTimeout(ctx, fieldThemeTimeout)
		defer cancel()
		draft, usage, err := provider.listeningDraft(inference, in.Basis, people, texts)
		if err != nil {
			http.Error(w, "A análise local não foi concluída. Você pode redigir a síntese manualmente.", 503)
			return
		}
		err = api.assessmentAccessFor(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
			if _, err := in.check(ctx, tx, ac); err != nil {
				return err
			}
			return provider.recordUsage(ctx, tx, ac, "listening.draft_requested", usage)
		})
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeOne(w, 200, map[string]string{"synthesis": draft}, nil)
	}
}
