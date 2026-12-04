//go:build rumo_oidc_test

package main

import (
	"archive/zip"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"strings"
	"testing"
)

func exerciseIndividualReports(t *testing.T, db *pgxpool.Pool, call func(string, string, *http.Cookie, any, int) string, issuer, org, path, docs string, reviewer, owner *http.Cookie, signIn func(string, bool, int) *http.Cookie, measure string) []string {
	t.Helper()
	subject := loginRandom()
	var credential, feedback string
	if err := db.QueryRow(t.Context(), `WITH p AS (INSERT INTO rumo.people(organization_id,name) VALUES($1,'Assinante fictício') RETURNING id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$2,$3 FROM p RETURNING id),
        g AS (INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT id,$1,'cycle_reviewer' FROM a)
        INSERT INTO rumo.report_credentials(id,organization_id,account_id,label,valid_from,expires_at)
            SELECT gen_random_uuid(),$1,id,'Credencial fictícia de aceite',now()-interval '1 hour',now()+interval '1 hour' FROM a RETURNING id,gen_random_uuid()`, org, issuer, subject).Scan(&credential, &feedback); err != nil {
		t.Fatal(err)
	}
	signer := signIn(subject, true, 303)
	var originals []string
	for _, kind := range []string{"executive_report", "technical_report"} {
		endpoint := path + "/reports/" + kind
		transition := func(revision int, op string, session *http.Cookie, want int) {
			t.Helper()
			call("POST", endpoint, session, map[string]any{"operation": op, "revision": revision, "narrative": map[string]string{"analysis": "Interpretação coletiva fictícia", "next": "Acompanhar as medidas assumidas"}}, want)
		}
		transition(0, "save", owner, 404)
		transition(0, "save", reviewer, 204)
		transition(1, "review", reviewer, 204)
		transition(2, "approve", reviewer, 204)
		transition(3, "sign", reviewer, 404)
		transition(3, "sign", signer, 204)
		var desk struct {
			Reports []struct {
				Document    *string
				Kind, State string
			}
		}
		if err := json.Unmarshal([]byte(call("GET", path+"/reports", reviewer, nil, 200)), &desk); err != nil {
			t.Fatal(err)
		}
		var id string
		for _, r := range desk.Reports {
			if r.Kind == kind && r.State == "signed" && r.Document != nil {
				id = *r.Document
			}
		}
		if id == "" {
			t.Fatal("original assinado ausente")
		}
		call("GET", docs+"/"+id+"/pdf", owner, nil, 404)
		publication := map[string]any{"revision": 0, "publish": true, "document": id}
		call("POST", path+"/reports/publication", owner, publication, 404)
		call("POST", path+"/reports/publication", reviewer, publication, 204)
		raw := call("GET", docs+"/"+id+"/docx", owner, nil, 200)
		z, err := zip.NewReader(strings.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		xml, err := io.ReadAll(f)
		f.Close()
		if err != nil || !strings.Contains(string(xml), "Credencial fictícia de aceite") || strings.Contains(string(xml), "ambiente de demonstração") {
			t.Fatal("assinatura e identificação do relatório divergentes")
		}
		if !strings.HasPrefix(call("GET", docs+"/"+id+"/pdf", owner, nil, 200), "%PDF-") {
			t.Fatal("PDF do relatório inválido")
		}
		originals = append(originals, id)
	}
	if _, err := db.Exec(t.Context(), `UPDATE rumo.report_credentials SET revoked_at=now() WHERE id=$1`, credential); err != nil {
		t.Fatal(err)
	}
	var rights struct{ CanSign *bool }
	if err := json.Unmarshal([]byte(call("GET", path+"/reports", signer, nil, 200)), &rights); err != nil || rights.CanSign == nil || *rights.CanSign {
		t.Fatal("credencial revogada ainda disponível")
	}
	edit := map[string]any{"variant": "full", "opening": "Conversa de teste com a equipe", "next": "Acompanhar a medida", "measures": []string{measure}}
	var preview struct{ Digest string }
	if err := json.Unmarshal([]byte(call("POST", path+"/feedback", owner, map[string]any{"edit": edit}, 200)), &preview); err != nil || preview.Digest == "" {
		t.Fatal("prévia da devolutiva ausente")
	}
	form := map[string]any{"edit": edit, "digest": strings.Repeat("0", 64), "id": feedback}
	call("POST", path+"/feedback", owner, form, 409)
	form["digest"] = preview.Digest
	call("POST", path+"/feedback", owner, form, 204)
	call("POST", path+"/feedback", owner, form, 204)
	listing := call("GET", path+"/feedback/originals", reviewer, nil, 200)
	if !strings.Contains(listing, feedback) || strings.Contains(listing, originals[0]) {
		t.Fatal("histórico da devolutiva divergente")
	}
	for _, format := range []string{"txt", "docx", "pptx", "pdf"} {
		file := call("GET", path+"/feedback/originals/"+feedback+"/"+format, owner, nil, 200)
		if file != call("GET", docs+"/"+feedback+"/"+format, owner, nil, 200) {
			t.Fatal("divergência entre pasta e devolutiva")
		}
		if format == "pptx" {
			z, err := zip.NewReader(strings.NewReader(file), int64(len(file)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = z.Open("ppt/slides/slide1.xml"); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("contratos_e_guarda", func(t *testing.T) {
		exerciseIndividualCommercial(t, db, call, issuer, org, path, docs, originals[0], feedback, owner, signIn)
	})
	return append(originals, feedback)
}
