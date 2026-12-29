//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseComparisonReports(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, pair string, view pairedComparison, owner, effect, other *http.Cookie) string {
	t.Helper()
	path := pair + "/reports"
	call("GET", path, other, nil, 404)
	var download string
	for i, model := range []string{"executive", "detailed"} {
		var id string
		if err := db.QueryRow(t.Context(), "SELECT gen_random_uuid()").Scan(&id); err != nil {
			t.Fatal(err)
		}
		edit := comparisonEdit{Title: "Comparativo de teste", Model: model, Analysis: "Análise coletiva revisada", Next: "Acompanhar a medida", Selection: []int{0}}
		body := map[string]any{"id": id, "revision": view.History[0].Revision, "basis": "base antiga", "edit": edit}
		call("POST", path, owner, body, 409)
		body["basis"] = view.Basis
		edit.Selection[0] = len(view.Metrics)
		call("POST", path, owner, body, 409)
		edit.Selection[0] = 0
		call("POST", path, owner, body, 204)
		call("POST", path, owner, body, 204)
		var history []struct {
			ID      string
			Version int
			Edit    comparisonEdit
		}
		if err := json.Unmarshal([]byte(call("GET", path, effect, nil, 200)), &history); err != nil || len(history) != i+1 || history[0].Version != i+1 || history[0].Edit.Model != model {
			t.Fatal("histórico comparativo divergente", err, history)
		}
		download = path + "/" + id + "/pdf"
		if raw := call("GET", download, effect, nil, 200); !strings.HasPrefix(raw, "%PDF-") {
			t.Fatal("PDF inválido")
		}
		call("GET", download, other, nil, 404)
		for _, ext := range []string{"docx", "pptx"} {
			raw := call("GET", path+"/"+id+"/"+ext, owner, nil, 200)
			z, err := zip.NewReader(bytes.NewReader([]byte(raw)), int64(len(raw)))
			if err != nil {
				t.Fatal(err)
			}
			var contents strings.Builder
			for _, entry := range z.File {
				if entry.Name != "word/document.xml" && !strings.HasPrefix(entry.Name, "ppt/slides/slide") {
					continue
				}
				f, err := entry.Open()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = io.Copy(&contents, f); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			xml := contents.String()
			if !strings.Contains(xml, edit.Analysis) || !strings.Contains(xml, "p.p.") || !strings.Contains(xml, view.Metrics[0].Name) || strings.Contains(xml, "Contexto e comparabilidade") != (model == "detailed") {
				t.Fatal("comparativo incompatível", ext, model)
			}
		}
	}
	return download
}
