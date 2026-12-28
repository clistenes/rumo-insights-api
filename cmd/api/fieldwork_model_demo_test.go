//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFieldThemeProvider(t *testing.T) {
	const note = "As pessoas escolhem como organizar o próprio trabalho."
	for _, test := range []struct {
		name, answer string
		done, valid  bool
	}{
		{"tema do catálogo", `{"theme":"Autonomia"}`, true, true},
		{"sem tema aplicável", `{"theme":""}`, true, true},
		{"texto livre", `{"theme":"Um rótulo novo"}`, true, false},
		{"campo ausente", `{}`, true, false},
		{"campo extra", `{"theme":"Autonomia","pessoa":"Fictícia"}`, true, false},
		{"resposta parcial", `{"theme":"Autonomia"}`, false, false},
		{"resposta longa", strings.Repeat("x", 33000), true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/tags" {
					json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "modelo-ficticio:latest", "digest": strings.Repeat("a", 64)}}})
					return
				}
				var in struct {
					Model, Prompt, System string
					Stream                bool
					Format                json.RawMessage
				}
				if r.Method != "POST" || r.URL.Path != "/api/generate" || json.NewDecoder(r.Body).Decode(&in) != nil ||
					in.Model != "modelo-ficticio" || in.Prompt != note || in.Stream || !strings.Contains(in.System, "contexto") ||
					!strings.Contains(string(in.Format), "Autonomia") {
					t.Error("pedido do modelo divergente")
				}
				json.NewEncoder(w).Encode(map[string]any{"response": test.answer, "done": test.done, "prompt_eval_count": 208, "eval_count": 9})
			}))
			defer server.Close()
			result, err := (localFieldModel{base: server.URL, model: "modelo-ficticio"}).suggest(t.Context(), note)
			if (err == nil) != test.valid {
				t.Fatalf("resultado inesperado: %v", err)
			}
			if test.valid && (result.ModelDigest != strings.Repeat("a", 64) || result.InputTokens != 208 || result.OutputTokens != 9 || test.answer != `{"theme":"`+result.Theme+`"}`) {
				t.Fatalf("resposta inesperada: %+v", result)
			}
		})
	}
}

func TestFieldReferenceConcurrentRequests(t *testing.T) {
	var batches atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "modelo", "digest": strings.Repeat("a", 64)}}})
			return
		}
		var in struct{ Input []string }
		if r.URL.Path != "/api/embed" || json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Input) != len(fieldThemeDescriptions) {
			http.Error(w, "pedido inválido", http.StatusBadRequest)
			return
		}
		if batches.Add(1) == 1 {
			close(started)
		}
		<-gate
		vectors := make([][]float64, len(in.Input))
		for i := range vectors {
			vectors[i] = []float64{1}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
	}))
	defer server.Close()
	cache := fieldReferenceCache{lock: make(chan struct{}, 1)}
	load := func(ctx context.Context) error {
		_, err := cache.references(ctx, server.Client(), server.URL, "modelo", strings.Repeat("a", 64))
		return err
	}
	results := make(chan error, 2)
	go func() { results <- load(t.Context()) }()
	select {
	case <-started:
	case err := <-results:
		t.Fatalf("a preparação terminou antes de consultar as referências: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	waitErr := load(ctx)
	go func() { results <- load(t.Context()) }()
	close(gate)
	if waitErr != context.Canceled {
		t.Fatalf("cancelamento durante a espera: %v", waitErr)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if batches.Load() != 1 {
		t.Fatalf("lotes de referência consultados: %d", batches.Load())
	}
}

func TestFieldThemeLocalVersion(t *testing.T) {
	for _, tc := range []struct {
		name           string
		remote, change bool
		wantRequests   int32
	}{
		{"modelo remoto", true, false, 0},
		{"modelo substituído durante a consulta", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/tags" {
					item := map[string]string{"name": "modelo:1", "digest": strings.Repeat("a", 64)}
					if tc.remote {
						item["remote_host"] = "https://service.invalid"
					}
					if tc.change && sent.Load() > 0 {
						item["digest"] = strings.Repeat("b", 64)
					}
					json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{item}})
					return
				}
				sent.Add(1)
				json.NewEncoder(w).Encode(map[string]any{"done": true, "response": `{"theme":"Autonomia"}`})
			}))
			defer server.Close()
			if _, err := (localFieldModel{base: server.URL, model: "modelo:1"}).suggest(t.Context(), "Nota fictícia."); err == nil || sent.Load() != tc.wantRequests {
				t.Fatalf("versão inválida aceitou a consulta ou enviou a nota indevidamente: %d envios, erro %v", sent.Load(), err)
			}
		})
	}
}

func TestFieldThemeEmbeddings(t *testing.T) {
	labels := map[string]bool{}
	for _, row := range fieldThemeDescriptions {
		if labels[row.label] || row.description == "" {
			t.Fatalf("descrição inválida para %q", row.label)
		}
		labels[row.label] = true
	}
	for label := range listeningTerms {
		if !labels[label] {
			t.Fatalf("faltou o tema %q", label)
		}
	}
	if len(labels) != len(listeningTerms)+1 || !labels[""] {
		t.Fatal("catálogo de temas divergente")
	}
	digest := strings.Repeat("a", 64)
	batches, notes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "modelo", "digest": digest}}})
		case "/api/embed":
			var in struct {
				Model    string
				Input    []string
				Truncate *bool
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Truncate == nil || *in.Truncate || in.Model != "modelo" {
				t.Error("pedido vetorial inválido")
				http.Error(w, "", 400)
				return
			}
			var vectors [][]float64
			if len(in.Input) == len(fieldThemeDescriptions) {
				batches++
				for i, text := range in.Input {
					if !strings.Contains(text, fieldThemeDescriptions[i].description) {
						t.Error("referência inesperada")
					}
					v := make([]float64, len(in.Input))
					v[i] = 3
					vectors = append(vectors, v)
				}
			} else if len(in.Input) == 1 {
				notes++
				v := make([]float64, len(fieldThemeDescriptions))
				switch {
				case strings.HasSuffix(in.Input[0], "Query: Autonomia."):
					v[0] = 2
				case strings.HasSuffix(in.Input[0], "Query: Outro."):
					v[len(v)-1] = 1
				case strings.HasSuffix(in.Input[0], "Query: Empate."):
					v[0], v[1] = 1, 1
				case strings.HasSuffix(in.Input[0], "Query: Incompleto."):
					v = []float64{1}
				case strings.HasSuffix(in.Input[0], "Query: Nulo."):
				default:
					t.Error("nota inesperada")
				}
				vectors = append(vectors, v)
			} else {
				t.Error("lote desconhecido")
			}
			json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors, "prompt_eval_count": 12})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := localFieldModel{base: server.URL, model: "modelo", references: &fieldReferenceCache{lock: make(chan struct{}, 1)}}
	for _, tc := range []struct {
		note, expected string
		valid          bool
	}{
		{"Autonomia.", "Autonomia", true}, {"Outro.", "", true}, {"Empate.", "", true}, {"Incompleto.", "", false}, {"Nulo.", "", false},
	} {
		result, err := provider.suggest(t.Context(), tc.note)
		if (err == nil) != tc.valid || result.Theme != tc.expected {
			t.Fatalf("nota %s, resultado %v, erro %v", tc.note, result, err)
		}
		if tc.valid && (result.InputTokens != 12 || result.OutputTokens != 0 || result.ModelDigest != digest) {
			t.Fatal("uso divergente")
		}
	}
	digest = strings.Repeat("b", 64)
	if _, err := provider.suggest(t.Context(), "Autonomia."); err != nil {
		t.Fatal(err)
	}
	if batches != 2 || notes != 6 {
		t.Fatalf("lotes de referência %d, notas %d", batches, notes)
	}
}
