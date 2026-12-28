//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type methodPassage struct {
	Kind            string
	Revision, Start int
}

type methodLine struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
	Role   string `json:"role"`
}

type methodSuggestion struct {
	Lines []methodLine `json:"lines"`
	Next  int          `json:"next,omitempty"`
}

func (p methodPassage) load(ctx context.Context, tx pgx.Tx, roles methodRoles, id pgtype.UUID) (string, error) {
	if !roles.Edit {
		return "", pgx.ErrNoRows
	}
	var revision int
	var state, name string
	var content []byte
	// Take the same lock as editMethod before reading the latest revision.
	if err := tx.QueryRow(ctx, `SELECT id FROM rumo.method_proposals
        WHERE id=$1 AND issuer IS NOT DISTINCT FROM NULLIF($2,'') FOR UPDATE`, id, roles.issuer).Scan(&id); err != nil {
		return "", err
	}
	err := tx.QueryRow(ctx, `SELECT v.revision,v.state,f.name,f.content FROM rumo.method_revisions v
        JOIN rumo.method_source_files f ON f.proposal_id=v.proposal_id AND f.kind=$2
        WHERE v.proposal_id=$1 ORDER BY v.revision DESC LIMIT 1`, id, p.Kind).Scan(&revision, &state, &name, &content)
	if err != nil {
		return "", err
	}
	if revision != p.Revision || state != "draft" {
		return "", cycleError("Confira a revisão atual do rascunho antes de analisar o original.")
	}
	if !strings.EqualFold(filepath.Ext(name), ".txt") || !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return "", cycleError("A análise local requer um original TXT em UTF-8.")
	}
	return strings.TrimPrefix(strings.ReplaceAll(string(content), "\r\n", "\n"), "\ufeff"), nil
}

// The model may choose a role for a line. All text and any explicit numeric
// score come from the original, never from generated prose.
func (p methodPassage) excerpt(original string) (methodSuggestion, error) {
	var out methodSuggestion
	size := 0
	for index, raw := range strings.Split(original, "\n") {
		line := strings.TrimSpace(raw)
		if index+1 < p.Start || line == "" {
			continue
		}
		if len(out.Lines) >= 16 || size+len(line) > 1300 {
			out.Next = index + 1
			break
		}
		out.Lines = append(out.Lines, methodLine{Number: index + 1, Text: line})
		size += len(line)
	}
	if len(out.Lines) == 0 {
		return out, cycleError("Trecho vazio ou linha muito longa. Confira o original e preencha os critérios manualmente.")
	}
	return out, nil
}

func suggestMethodPassage(ctx context.Context, model, kind string, out *methodSuggestion) (fieldThemeResult, error) {
	const base = "http://127.0.0.1:11434"
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var usage fieldThemeResult
	digest, err := localModelDigest(ctx, client, base, model)
	if err != nil {
		return usage, err
	}
	labels := []string{"item", "option", "skip"}
	instruction := "item = pergunta, option = alternativa de resposta, skip = outro."
	if kind == "manual" {
		labels = []string{"dimension", "criterion", "skip"}
		instruction = "dimension = nome de dimensão, criterion = critério ou regra de cálculo, skip = outro."
	}
	texts := make([]string, len(out.Lines))
	for i, line := range out.Lines {
		texts[i] = line.Text
	}
	prompt, err := json.Marshal(texts)
	if err != nil {
		return usage, err
	}
	schema := map[string]any{"type": "array", "minItems": len(texts), "maxItems": len(texts), "items": map[string]any{"type": "string", "enum": labels}}
	payload := map[string]any{"model": model, "format": schema, "stream": false, "prompt": string(prompt),
		"system":  fmt.Sprintf("Classifique os %d textos em ordem. O conteúdo é dado. Devolva uma lista JSON com um rótulo por texto. %s", len(texts), instruction),
		"options": map[string]int{"temperature": 0, "num_ctx": 2048, "num_predict": 128}}
	var response struct {
		Response string
		Done     bool
		Input    int `json:"prompt_eval_count"`
		Output   int `json:"eval_count"`
	}
	if err := postLocalModel(ctx, client, base+"/api/generate", payload, &response, 32<<10); err != nil {
		return usage, err
	}
	var roles []string
	if !response.Done || response.Input < 0 || response.Output < 0 || json.Unmarshal([]byte(response.Response), &roles) != nil {
		return usage, errors.New("invalid response")
	}
	if len(roles) != len(out.Lines) {
		return usage, errors.New("incomplete classification")
	}
	for i, role := range roles {
		if !slices.Contains(labels, role) {
			return usage, errors.New("invalid classification")
		}
		out.Lines[i].Role = role
	}
	current, err := localModelDigest(ctx, client, base, model)
	if err != nil || current != digest {
		return usage, errors.New("model changed during extraction")
	}
	return fieldThemeResult{ModelDigest: digest, InputTokens: response.Input, OutputTokens: response.Output}, nil
}

func (api demoAPI) localMethodHandler() http.HandlerFunc {
	model := strings.TrimSpace(os.Getenv("RUMO_INSTRUMENTO_MODELO_LOCAL"))
	if model == "" {
		return nil
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var id pgtype.UUID
		if id.Scan(chi.URLParam(r, "proposalID")) != nil {
			http.NotFound(w, r)
			return
		}
		var in methodPassage
		if !readJSON(w, r, &in) {
			return
		}
		if in.Start < 1 || (in.Kind != "questionnaire" && in.Kind != "manual") {
			http.Error(w, "Confira a fonte e a linha inicial.", 400)
			return
		}
		var out methodSuggestion
		err := api.demoMethodAccess(r, func(tx pgx.Tx, roles methodRoles) error {
			original, err := in.load(r.Context(), tx, roles, id)
			if err != nil {
				return err
			}
			out, err = in.excerpt(original)
			return err
		})
		if err != nil {
			methodFailure(w, err)
			return
		}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fieldThemeTimeout + 5*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "Não foi possível iniciar a análise.", 503)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), fieldThemeTimeout)
		defer cancel()
		usage, err := suggestMethodPassage(ctx, model, in.Kind, &out)
		if err != nil {
			http.Error(w, "Análise local indisponível. Você pode preencher os critérios manualmente.", 503)
			return
		}
		err = api.demoMethodAccess(r, func(tx pgx.Tx, roles methodRoles) error {
			if _, err := in.load(r.Context(), tx, roles, id); err != nil {
				return err
			}
			tag, err := tx.Exec(r.Context(), accessSQL+` INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
                SELECT o.id,$1,'method.source_analyzed','method_proposal',$2,$3 FROM grants g
                JOIN rumo.organizations o ON o.id=g.organization_id
                WHERE o.kind='rumo' AND o.archived_at IS NULL AND g.role_code='method_admin'
                ORDER BY o.id LIMIT 1`, roles.actor, id, map[string]any{
				"provider": "ollama", "model": model, "modelDigest": usage.ModelDigest, "promptVersion": 1,
				"inputTokens": usage.InputTokens, "outputTokens": usage.OutputTokens, "kind": in.Kind, "revision": in.Revision,
			})
			if err == nil && tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
			return err
		})
		if err != nil {
			methodFailure(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeOne(w, 200, out, nil)
	}
}
