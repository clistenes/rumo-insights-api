//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func configureTestPortabilityKey(t *testing.T) (ed25519.PublicKey, string) {
	t.Helper()
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(dir, "individual.seed")
	if err = os.WriteFile(seed, key.Seed(), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUMO_PORTABILITY_SIGNING_KEY_FILE", seed)
	t.Setenv("RUMO_PORTABILITY_TRUST_DIR", dir)
	return pub, dir
}

// Keep the download ticket for a second export after the source matrix is withdrawn.
func exerciseIndividualPortability(t *testing.T, router http.Handler, call func(string, string, *http.Cookie, any, int) string, front, root, cycle, report, archiveCycle string, owner, reviewer *http.Cookie) func() {
	t.Helper()
	pub, dir := configureTestPortabilityKey(t)
	path := root + "/portability"
	call("GET", path, reviewer, nil, 404)
	call("GET", path, nil, nil, 401)
	if !strings.Contains(call("GET", path, owner, nil, 200), cycle) {
		t.Fatal("ciclo publicado fora da seleção")
	}
	if actual := call("GET", path+"/issuer", owner, nil, 200); actual != string(pub) {
		t.Fatal("a chave pública difere da identidade configurada")
	}
	var ticket portabilityTicket
	if err := json.Unmarshal([]byte(call("POST", path, owner, map[string]any{"cycles": []string{cycle}}, 201)), &ticket); err != nil || ticket.Count != 1 {
		t.Fatal("pedido de portabilidade inválido", err)
	}
	archive := path + "/" + ticket.ID.String() + "/archive"
	call("GET", archive, reviewer, nil, 404)
	read := func(raw string) (portableManifest, *zip.Reader) {
		t.Helper()
		z, err := zip.NewReader(strings.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		entry := func(name string) []byte {
			f, err := z.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			b, err := io.ReadAll(f)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		data := entry("manifesto.json")
		if !ed25519.Verify(pub, data, entry("assinatura.ed25519")) || bytes.Contains(data, []byte("Texto reservado fictício")) {
			t.Fatal("manifesto incorreto")
		}
		var m portableManifest
		if err = json.Unmarshal(data, &m); err != nil || len(m.Cycles) != 1 || m.Cycles[0].ID != cycle {
			t.Fatal("identificação da exportação divergente")
		}
		return m, z
	}
	upload := func(target string, raw string, want int) portablePreview {
		t.Helper()
		r := httptest.NewRequest("POST", path+target, strings.NewReader(raw))
		r.Header.Set("Origin", front)
		r.Header.Set("Content-Type", "application/zip")
		r.AddCookie(owner)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("retorno %s: HTTP %d, esperado %d: %s", target, w.Code, want, w.Body)
		}
		var view portablePreview
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return view
	}
	raw := call("GET", archive, owner, nil, 200)
	m, z := read(raw)
	var file portableFile
	for _, f := range m.Cycles[0].Files {
		if f.ID == report && strings.HasSuffix(f.Name, ".pdf") {
			file = f
			break
		}
	}
	if file.ID == "" || m.Cycles[0].Assessment == nil {
		t.Fatal("relatório publicado ou apuração liberada fora da exportação")
	}
	entry, err := z.Open(file.Entry)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(entry)
	entry.Close()
	if err != nil || digest(content) != file.SHA256 {
		t.Fatal("original divergente")
	}
	preview := upload("/preview", raw, 200)
	if len(preview.Cycles) != 1 || preview.Cycles[0].Source != cycle || preview.Cycles[0].Year != m.Cycles[0].Year {
		t.Fatal("a prévia não identificou o ciclo e o ano do manifesto")
	}
	if remaining := time.Until(preview.Expires); remaining < 14*time.Minute || remaining > 16*time.Minute {
		t.Fatalf("prazo da prévia fora da janela de 15 minutos: %v", remaining)
	}
	if preview.Added != 0 || preview.Skipped != 1 {
		t.Fatal("ciclo ativo não reconhecido no retorno")
	}
	upload("/restore/"+preview.ID.String(), raw, 200)
	// A prior installation supplies a separate archive for a historical cycle with a known PDF.
	otherPub, priorKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m.KeyID = digest(otherPub)
	c := &m.Cycles[0]
	c.ID = archiveCycle
	c.Name = "Histórico de instalação anterior"
	c.Assessment = nil
	file.Entry = strings.Replace(file.Entry, cycle, archiveCycle, 1)
	c.Files = []portableFile{file}
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var previous bytes.Buffer
	w := zip.NewWriter(&previous)
	for name, b := range map[string][]byte{"manifesto.json": manifest, "assinatura.ed25519": ed25519.Sign(priorKey, manifest), file.Entry: content} {
		if err = zipEntry(w, name, b); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	upload("/preview", previous.String(), 409)
	if err = os.WriteFile(filepath.Join(dir, m.KeyID+".pub"), otherPub, 0600); err != nil {
		t.Fatal(err)
	}
	preview = upload("/preview", previous.String(), 200)
	if len(preview.Cycles) != 1 || preview.Cycles[0].Source != archiveCycle || preview.Cycles[0].Year != c.Year {
		t.Fatal("a prévia perdeu a referência da instalação de origem")
	}
	if preview.Added != 1 || preview.Skipped != 0 {
		t.Fatal("contagem de ciclos novos incorreta")
	}
	commit := "/restore/" + preview.ID.String()
	upload(commit, raw, 409)
	for range 2 {
		v := upload(commit, previous.String(), 200)
		if v.Added != 1 || !v.Expires.Equal(preview.Expires) {
			t.Fatal("recuperação da versão original divergente")
		}
	}
	var history []struct{ ID, Source string }
	if err = json.Unmarshal([]byte(call("GET", path+"/history", owner, nil, 200)), &history); err != nil || len(history) != 1 || history[0].Source != archiveCycle {
		t.Fatal("histórico recuperado incorreto")
	}
	item := path + "/history/" + history[0].ID
	var recovered struct{ Originals map[string]string }
	if err = json.Unmarshal([]byte(call("GET", item, owner, nil, 200)), &recovered); err != nil {
		t.Fatal(err)
	}
	if original := call("GET", item+"/"+recovered.Originals[file.Entry], owner, nil, 200); original != string(content) {
		t.Fatal("original recuperado difere do PDF emitido")
	}
	return func() {
		current, _ := read(call("GET", archive, owner, nil, 200))
		for _, f := range current.Cycles[0].Files {
			if f.ID == report {
				t.Fatal("o pedido anterior reteve relatório cuja fonte foi retirada")
			}
		}
	}
}
