//go:build rumo_demo

package main

import (
	"context"
	"errors"
	"math"
	"net/http"
)

// Only these fixed, collective descriptions are shared across requests.
// The representation of a field note lives for the duration of its request.
var fieldThemeDescriptions = [...]struct{ label, description string }{
	{"Autonomia", "Liberdade para determinar como executar o trabalho."},
	{"Ambiente físico e ergonomia", "Posto, equipamentos, postura ou condições físicas do local."},
	{"Comunicação e mudanças", "Circulação de informações e preparo para mudanças organizacionais."},
	{"Demandas e ritmo de trabalho", "Relação entre volume de tarefas, velocidade e tempo disponível."},
	{"Exigências emocionais", "Carga emocional das situações vividas no trabalho."},
	{"Jornada e vida pessoal", "Efeito da distribuição dos horários na vida fora do trabalho."},
	{"Justiça no trabalho", "Equidade e coerência dos critérios e do tratamento."},
	{"Liderança e apoio", "Orientação e suporte de quem supervisiona o trabalho."},
	{"Papéis e responsabilidades", "Clareza de atribuições e quem responde por cada atividade."},
	{"Reconhecimento e remuneração", "Valorização das contribuições, pagamento e benefícios."},
	{"Relações entre colegas", "Convivência, conflitos e cooperação entre pares."},
	{"Respeito e segurança nas relações", "Ameaças, humilhações ou agressões mencionadas."},
	{"Trabalho remoto ou isolado", "Condições de trabalhar a distância ou sem contato com outras pessoas."},
	{"", "Nota sem um assunto coletivo classificável nessas categorias."},
}

type fieldReferenceCache struct {
	lock    chan struct{}
	digest  string
	vectors [][]float64
}

func fieldEmbeddings(ctx context.Context, client *http.Client, base, model string, texts []string) ([][]float64, int, error) {
	var out struct {
		Embeddings [][]float64
		Tokens     int `json:"prompt_eval_count"`
	}
	input := map[string]any{"model": model, "input": texts, "truncate": false, "options": map[string]int{"num_ctx": 2048}}
	err := postLocalModel(ctx, client, base+"/api/embed", input, &out, 4<<20)
	if err != nil {
		return nil, 0, err
	}
	if len(out.Embeddings) == 0 || len(out.Embeddings) != len(texts) || out.Tokens < 0 {
		return nil, 0, errors.New("invalid number of fieldwork embeddings")
	}
	dimension := len(out.Embeddings[0])
	for _, v := range out.Embeddings {
		if dimension == 0 || dimension > 8192 || len(v) != dimension {
			return nil, 0, errors.New("invalid fieldwork embedding dimension")
		}
		var squared float64
		for _, x := range v {
			squared += x * x
		}
		if squared == 0 || math.IsInf(squared, 0) || math.IsNaN(squared) {
			return nil, 0, errors.New("invalid fieldwork embedding norm")
		}
		length := math.Sqrt(squared)
		for i := range v {
			v[i] /= length
		}
	}
	return out.Embeddings, out.Tokens, nil
}

func (c *fieldReferenceCache) references(ctx context.Context, client *http.Client, base, model, digest string) ([][]float64, error) {
	select {
	case c.lock <- struct{}{}:
		defer func() { <-c.lock }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if c.digest == digest {
		// Another request may have held the lock while loading the references.
		current, err := localModelDigest(ctx, client, base, model)
		if err != nil || current != digest {
			return nil, errors.New("local model changed before classifying the note")
		}
		return c.vectors, nil
	}
	texts := make([]string, len(fieldThemeDescriptions))
	for i, row := range fieldThemeDescriptions {
		label := row.label
		if label == "" {
			label = "Sem tema"
		}
		texts[i] = label + ". " + row.description
	}
	vectors, _, err := fieldEmbeddings(ctx, client, base, model, texts)
	if err != nil {
		return nil, err
	}
	current, err := localModelDigest(ctx, client, base, model)
	if err != nil || current != digest {
		return nil, errors.New("local model changed while preparing theme descriptions")
	}
	c.digest, c.vectors = digest, vectors
	return vectors, nil
}

func (c *fieldReferenceCache) classify(ctx context.Context, client *http.Client, base, model, digest, note string) (fieldThemeResult, error) {
	refs, err := c.references(ctx, client, base, model, digest)
	if err != nil {
		return fieldThemeResult{}, err
	}
	const instruction = "Instruct: Identify the central collective working condition expressed in this Portuguese field note.\nQuery: "
	vectors, tokens, err := fieldEmbeddings(ctx, client, base, model, []string{instruction + note})
	if err != nil {
		return fieldThemeResult{}, err
	}
	query := vectors[0]
	if len(query) != len(refs[0]) {
		return fieldThemeResult{}, errors.New("fieldwork and reference embeddings have different dimensions")
	}
	theme, best := "", math.Inf(-1)
	for i, ref := range refs {
		var similarity float64
		for j, x := range ref {
			similarity += x * query[j]
		}
		if similarity > best {
			theme, best = fieldThemeDescriptions[i].label, similarity
		} else if similarity == best {
			theme = ""
		}
	}
	return fieldThemeResult{Theme: theme, InputTokens: tokens}, nil
}
