//go:build rumo_demo

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type localFieldModel struct {
	base, model string
	references  *fieldReferenceCache
}

// Apply the same minimization before generation and embeddings. The original
// remains in its own source. These patterns do not detect arbitrary names.
var listeningIdentifiers = regexp.MustCompile(`(?i)https?://\S+|www\.\S+|[^\s@]+@[^\s@]+|@[\pL\d_.-]+|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}|\+?\(?(?:\d[\s()./-]*){7,}\d|\b(?:matr[ií]cula|cpf|cnpj|rg)\b\s*[:#-]?\s*[a-z0-9./-]*\d[a-z0-9./-]*|\b(?:nome|assinatura)\s*:\s*[^\n,;.]+`)

func minimizeListeningText(text string) string {
	return listeningIdentifiers.ReplaceAllString(text, "[identificador omitido]")
}

func (m localFieldModel) suggest(ctx context.Context, note string) (fieldThemeResult, error) {
	var result fieldThemeResult
	note = minimizeListeningText(note)
	ctx, cancel := context.WithTimeout(ctx, fieldThemeTimeout)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	digest, err := localModelDigest(ctx, client, m.base, m.model)
	if err != nil {
		return result, err
	}
	if m.references == nil {
		result, err = generateFieldTheme(ctx, client, m.base, m.model, note)
	} else {
		result, err = m.references.classify(ctx, client, m.base, m.model, digest, note)
	}
	if err != nil {
		return fieldThemeResult{}, err
	}
	current, err := localModelDigest(ctx, client, m.base, m.model)
	if err != nil || current != digest {
		return fieldThemeResult{}, errors.New("local model version changed during inference")
	}
	result.ModelDigest = digest
	return result, nil
}

func (api demoAPI) localListening() assessmentHTTP {
	routes := assessmentHTTP{authorize: api.assessmentAccessFor, demo: true}
	model := strings.TrimSpace(os.Getenv("RUMO_ESCUTA_MODELO_LOCAL"))
	if model == "" {
		return routes
	}
	provider := localFieldModel{base: "http://127.0.0.1:11434", model: model}
	method := strings.TrimSpace(os.Getenv("RUMO_ESCUTA_METODO_LOCAL"))
	switch method {
	case "", "generate":
	case "embed":
		provider.references = &fieldReferenceCache{lock: make(chan struct{}, 1)}
	default:
		return routes
	}
	routes.suggestFieldTheme = api.localThemeHandler(provider)
	routes.draftListening = api.localDraftHandler(provider)
	return routes
}

func (api demoAPI) localThemeHandler(provider localFieldModel) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Note string }
		if !readJSON(w, r, &in) {
			return
		}
		in.Note = strings.TrimSpace(in.Note)
		if in.Note == "" || utf8.RuneCountInString(in.Note) > 1500 || strings.ContainsRune(in.Note, 0) {
			http.Error(w, "Escreva uma nota de campo de até 1.500 caracteres.", http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		err := api.assessmentAccessFor(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
			if !ac.reviewer {
				return pgx.ErrNoRows
			}
			calc, err := ensureAssessment(ctx, tx, ac.cycle)
			if err == nil && len(calc.Scopes) == 0 {
				return pgx.ErrNoRows
			}
			return err
		})
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		// Release the database transaction and cycle lock during inference.
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fieldThemeTimeout + 5*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "Não foi possível iniciar a sugestão.", http.StatusServiceUnavailable)
			return
		}
		suggestion, err := provider.suggest(ctx, in.Note)
		if err != nil {
			http.Error(w, "A sugestão está indisponível. Você pode preencher o tema manualmente.", http.StatusServiceUnavailable)
			return
		}
		err = api.assessmentAccessFor(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
			if !ac.reviewer {
				return pgx.ErrNoRows
			}
			return provider.recordUsage(ctx, tx, ac, "listening.theme_suggested", suggestion)
		})
		if err != nil {
			assessmentFailure(w, err)
			return
		}
		writeOne(w, http.StatusOK, map[string]string{"theme": suggestion.Theme}, nil)
	}
}

func (m localFieldModel) recordUsage(ctx context.Context, tx pgx.Tx, ac assessmentAccess, action string, suggestion fieldThemeResult) error {
	method := "generate"
	if m.references != nil {
		method = "embed"
	}
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
				SELECT $1,$2,$5,'cycle',$3,$4::jsonb || COALESCE((
				    SELECT jsonb_build_object('contract',contract_id,'contractRevision',revision)
				    FROM rumo.capacity_entries WHERE organization_id=$1 AND cycle_id=$3
				),'{}'::jsonb)
				WHERE rumo.contract_access($1) IN ('active','warning') AND EXISTS(
				    SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code='escuta' AND available
				)`, ac.org, ac.actor, ac.cycle, map[string]any{
		"provider": "ollama", "method": method, "model": m.model, "modelDigest": suggestion.ModelDigest, "promptVersion": fieldThemePromptVersion,
		"inputTokens": suggestion.InputTokens, "outputTokens": suggestion.OutputTokens,
	}, action)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}
