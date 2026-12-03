//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func exerciseNativeMethod(t *testing.T, db *pgxpool.Pool, call func(string, string, any, *http.Cookie, int) string, editor, reviewer, client *http.Cookie) string {
	t.Helper()
	var meta struct{ Digest string }
	if err := json.Unmarshal([]byte(call("GET", "/copsoq", nil, reviewer, 200)), &meta); err != nil {
		t.Fatal(err)
	}
	archive := []byte(call("GET", "/copsoq/package", nil, reviewer, 200))
	sum := sha256.Sum256(archive)
	if meta.Digest != hex.EncodeToString(sum[:]) {
		t.Fatal("pacote metodológico divergente")
	}
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = data
	}
	var manifest struct {
		Files map[string]string `json:"sha256"`
	}
	if err = json.Unmarshal(entries["manifesto.json"], &manifest); err != nil || len(manifest.Files) < 5 {
		t.Fatal("manifesto incompleto")
	}
	for name, h := range manifest.Files {
		digest := sha256.Sum256(entries[name])
		if h != hex.EncodeToString(digest[:]) {
			t.Fatal("arquivo divergiu no manifesto")
		}
	}
	var questionnaire surveyDefinition
	if err = json.Unmarshal(entries["instrument_v8112.json"], &questionnaire); err != nil || len(questionnaire.Items) != 40 || len(questionnaire.Scales) != 7 {
		t.Fatal("instrumento ausente do pacote")
	}
	var id string
	if err = db.QueryRow(t.Context(), `SELECT gen_random_uuid()`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	desk := "/copsoq/" + id
	input := map[string]any{"id": id, "digest": meta.Digest, "rights": "Uso restrito à instalação fictícia.", "file": privateAttachment{Name: "manual.txt", Data: []byte("Manual fictício")}}
	call("POST", "/copsoq", input, editor, 204)
	call("POST", "/copsoq", input, editor, 204)
	approval := map[string]any{"digest": meta.Digest, "note": "Conferência fictícia para aceite do fluxo.", "file": privateAttachment{Name: "conferencia.txt", Data: []byte("Gabarito fictício")}}
	call("POST", desk+"/publish", map[string]string{"digest": meta.Digest}, editor, 409)
	call("POST", desk+"/review", approval, editor, 409)
	call("POST", desk+"/review", approval, reviewer, 204)
	call("POST", desk+"/review", approval, reviewer, 204)
	call("POST", desk+"/publish", map[string]string{"digest": "obsoleto"}, editor, 409)
	call("POST", desk+"/publish", map[string]string{"digest": meta.Digest}, editor, 204)
	call("POST", desk+"/publish", map[string]string{"digest": meta.Digest}, editor, 204)
	call("GET", desk+"/files/manual", nil, client, 404)
	if b := call("GET", desk+"/files/package", nil, reviewer, 200); b != string(archive) {
		t.Fatal("pacote revisado divergiu do arquivo guardado")
	}
	if call("GET", desk+"/files/evidence", nil, editor, 200) != "Gabarito fictício" {
		t.Fatal("evidência divergente")
	}
	var published string
	var count int
	if err = db.QueryRow(t.Context(), `SELECT v.id,jsonb_array_length(v.definition->'itens') FROM rumo.native_method_editions e JOIN rumo.instrument_versions v ON e.published_version=v.id
 WHERE e.id=$1 AND v.definition->>'packageDigest'=e.package_digest`, id).Scan(&published, &count); err != nil || count != 40 {
		t.Fatal("publicação do pacote inválida")
	}
	return published
}
