//go:build !rumo_demo

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestDemoRoutesExcluded(t *testing.T) {
	router := chi.NewRouter()
	mountDemo(context.Background(), router, nil, "")
	for _, path := range []string{"/v1/organizations", "/v1/survey", "/v1/survey/submissions"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if path == "/v1/survey/submissions" {
				req.Method = http.MethodPost
			}
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			if resp.Code != http.StatusNotFound {
				t.Fatalf("rota de demonstração habilitada: HTTP %d", resp.Code)
			}
		})
	}
}
