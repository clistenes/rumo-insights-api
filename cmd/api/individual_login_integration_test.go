//go:build rumo_oidc_test

package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

type testGrant struct {
	nonce, challenge, subject string
	strong                    bool
	email                     string
	verified                  bool
}
type localProvider struct {
	*httptest.Server
	mu    sync.Mutex
	codes map[string]testGrant
}

func newLocalProvider(t *testing.T) *localProvider {
	return newLocalProviderFor(t, "https://api.example.test/auth/callback", "")
}
func newLocalProviderFor(t *testing.T, redirectURI, authorization string) *localProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "local-test"))
	if err != nil {
		t.Fatal(err)
	}
	p := &localProvider{codes: map[string]testGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		endpoint := authorization
		if endpoint == "" {
			endpoint = p.URL + "/authorize"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": p.URL, "authorization_endpoint": endpoint, "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}, "code_challenge_methods_supported": []string{"S256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "local-test", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		g, ok := p.codes[r.FormValue("code")]
		delete(p.codes, r.FormValue("code"))
		p.mu.Unlock()
		client, secret, _ := r.BasicAuth()
		if !ok || client != "rumo-test" || secret != "test-local" || r.FormValue("redirect_uri") != redirectURI ||
			oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != g.challenge {
			http.Error(w, "invalid grant", 400)
			return
		}
		claims := map[string]any{"iss": p.URL, "sub": g.subject, "aud": "rumo-test", "nonce": g.nonce, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "amr": []string{"pwd"}}
		if g.email != "" {
			claims["email"] = g.email
			claims["email_verified"] = g.verified
		}
		if g.strong {
			claims["acr"] = "test:two-factors"
		}
		payload, err := json.Marshal(claims)
		if err != nil {
			t.Error(err)
			return
		}
		jwt, err := signer.Sign(payload)
		if err != nil {
			t.Error(err)
			return
		}
		raw, err := jwt.CompactSerialize()
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "local-test-access", "token_type": "Bearer", "id_token": raw})
	})
	p.Server = httptest.NewTLSServer(mux)
	t.Cleanup(p.Close)
	return p
}

func TestIndividualIdentityFlow(t *testing.T) {
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	provider := newLocalProvider(t)
	subject := "test-" + loginRandom()
	var org, account string
	err = pool.QueryRow(ctx, `WITH o AS (INSERT INTO rumo.organizations(kind,name) VALUES('client','Teste de acesso individual') RETURNING id),
        p AS (INSERT INTO rumo.people(organization_id,name) SELECT id,'Pessoa de teste OIDC' FROM o RETURNING id,organization_id),
        a AS (INSERT INTO rumo.accounts(person_id,identity_issuer,identity_subject) SELECT id,$1,$2 FROM p RETURNING id)
        INSERT INTO rumo.access_grants(account_id,organization_id,role_code) SELECT a.id,p.organization_id,'journey_member' FROM a,p RETURNING organization_id::text,account_id::text`, provider.URL, subject).Scan(&org, &account)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `UPDATE rumo.accounts SET disabled_at=clock_timestamp() WHERE id=$1`, account)
		if err != nil {
			t.Error(err)
		}
		_, err = pool.Exec(context.Background(), `UPDATE rumo.organizations SET archived_at=clock_timestamp() WHERE id=$1`, org)
		if err != nil {
			t.Error(err)
		}
	})
	const front = "https://app.example.test"
	router := chi.NewRouter()
	cfg := loginConfig{Issuer: provider.URL, ClientID: "rumo-test", Secret: "test-local", Frontend: front, API: "https://api.example.test", MFAClasses: []string{"test:two-factors"}}
	if err = configureLogin(ctx, router, pool, cfg, provider.Client()); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, origin string, cookie *http.Cookie, want int) *http.Response {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d, aguardava %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		result := w.Result()
		t.Cleanup(func() { result.Body.Close() })
		return result
	}
	signIn := func(sub string, mfa bool, want int) *http.Cookie {
		t.Helper()
		start := call("POST", "/auth/login", front, nil, 303)
		dest, err := url.Parse(start.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		q := dest.Query()
		if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("acr_values") != "test:two-factors" ||
			q.Get("scope") != "openid" || !validLoginToken(q.Get("state")) || !validLoginToken(q.Get("nonce")) {
			t.Fatal("parâmetros do pedido de autorização incorretos")
		}
		code := loginRandom()
		provider.mu.Lock()
		provider.codes[code] = testGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), subject: sub, strong: mfa}
		provider.mu.Unlock()
		path := "/auth/callback?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
		cookie := start.Cookies()[0]
		call("GET", path, "", nil, 401)
		res := call("GET", path, "", cookie, want)
		call("GET", path, "", cookie, 401)
		if want != 303 {
			return nil
		}
		if res.Header.Get("Location") != front+"/" {
			t.Fatal("destino inesperado após o login")
		}
		var token *http.Cookie
		for _, c := range res.Cookies() {
			if c.Name == sessionCookie {
				token = c
			}
		}
		if token == nil || !token.Secure || !token.HttpOnly || token.SameSite != http.SameSiteLaxMode || token.Domain != "" || token.Path != "/" || !validLoginToken(token.Value) {
			t.Fatal("cookie de sessão inválido")
		}
		return token
	}
	call("POST", "/auth/login", "https://other.example.test", nil, 403)
	signIn(subject+"-sem-cadastro", true, 401)
	first := signIn(subject, false, 303)
	result := call("GET", "/auth/session", front, first, 200)
	var info individualProfile
	if err = json.NewDecoder(result.Body).Decode(&info); err != nil || info.Name != "Pessoa de teste OIDC" || info.MFA || !strings.Contains(string(info.Grants), "journey_member") {
		t.Fatal("perfil inicial divergente")
	}
	if result.Header.Get("Access-Control-Allow-Origin") != front || result.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("origem incorreta")
	}
	query := func(stmt string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	query(`INSERT INTO rumo.access_grants(account_id,organization_id,role_code) VALUES($1,$2,'client_admin')`, account, org)
	call("GET", "/auth/session", front, first, 401)
	signIn(subject, false, 401)
	one, two := signIn(subject, true, 303), signIn(subject, true, 303)
	t.Run("convite_individual", func(t *testing.T) { exerciseEnrollment(t, pool, router, cfg, provider, org, one, signIn) })
	query(`UPDATE rumo.individual_sessions SET last_seen=statement_timestamp()-interval '20 minutes' WHERE token_hash=$1`, tokenHash(one.Value))
	call("GET", "/auth/session", front, one, 200)
	var idle bool
	if err = pool.QueryRow(ctx, `SELECT last_seen<statement_timestamp()-interval '19 minutes' FROM rumo.individual_sessions WHERE token_hash=$1`, tokenHash(one.Value)).Scan(&idle); err != nil || !idle {
		t.Fatal("a consulta passiva reiniciou a inatividade")
	}
	call("POST", "/auth/activity", front, one, 204)
	if err = pool.QueryRow(ctx, `SELECT last_seen<statement_timestamp()-interval '19 minutes' FROM rumo.individual_sessions WHERE token_hash=$1`, tokenHash(one.Value)).Scan(&idle); err != nil || idle {
		t.Fatal("atividade não atualizou a sessão")
	}
	workspace := "/auth/organizations/" + org + "/dashboard"
	call("GET", workspace, front, nil, 401)
	call("GET", "/auth/organizations/10000000-0000-4000-8000-000000000003/dashboard", front, one, 404)
	var cycle, summary string
	// A fresh installation has neither demo users nor a preloaded instrument.
	pkg, err := currentNativePackage()
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `WITH i AS (INSERT INTO rumo.instruments(code,name)
          VALUES ('oidc-'||$1::uuid::text,'Instrumento de teste OIDC') RETURNING id),
        v AS (INSERT INTO rumo.instrument_versions(instrument_id,version,definition,published_at)
          SELECT id,$3,$4,now() FROM i RETURNING id),
        c AS (INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,matrix_size)
          SELECT $1,id,'Ciclo da conta de teste',4 FROM v RETURNING id),
        j AS (INSERT INTO rumo.journeys(organization_id,cycle_id,version,stages,started_by) SELECT $1,id,'Aceite',
        '[{"name":"Preparar","activities":[{"id":"1.1","name":"Definir responsáveis","guide":"Identificar a equipe","evidence":"Registro da designação"}]}]'::jsonb,$2 FROM c RETURNING cycle_id)
        INSERT INTO rumo.program_summaries(organization_id,cycle_id,id,generated_by,projection,pdf)
        SELECT $1,cycle_id,gen_random_uuid(),$2,'{"done":0,"total":1,"coordinator":"Comitê"}','original-ficticio'::bytea FROM j RETURNING cycle_id::text,id::text`, org, account, nativeMethodVersion, pkg.Questionnaire).Scan(&cycle, &summary)
	if err != nil {
		t.Fatal(err)
	}
	var cycles []struct{ ID string }
	if err = json.NewDecoder(call("GET", workspace, front, one, 200).Body).Decode(&cycles); err != nil || len(cycles) != 1 || cycles[0].ID != cycle {
		t.Fatal("ciclo autorizado ausente")
	}
	var overview struct {
		Journey struct {
			Total int
			Next  struct{ Name string }
		}
	}
	if err = json.NewDecoder(call("GET", workspace+"/"+cycle, front, one, 200).Body).Decode(&overview); err != nil || overview.Journey.Total != 1 || overview.Journey.Next.Name != "Definir responsáveis" {
		t.Fatal("projeção incorreta")
	}
	var journey struct {
		Activities []struct{ Name string }
		Summary    struct{ ID string }
	}
	if err = json.NewDecoder(call("GET", workspace+"/"+cycle+"/journey", front, one, 200).Body).Decode(&journey); err != nil || len(journey.Activities) != 1 || journey.Summary.ID != summary {
		t.Fatal("Jornada ou versão do resumo incorretas")
	}
	var published string
	t.Run("catalogo_metodologico", func(t *testing.T) { published = exerciseMethods(t, pool, router, provider.URL, front, one, signIn) })
	t.Run("preparacao_do_ciclo", func(t *testing.T) {
		prepared := exerciseCycleDraft(t, pool, router, front, org, published, one, two)
		t.Run("teste_e_coleta_oficial", func(t *testing.T) {
			exerciseIndividualCollection(t, pool, router, front, org, prepared, account, one, signIn)
		})
	})
	t.Run("andamento_da_jornada", func(t *testing.T) { exerciseJourney(t, pool, router, provider.URL, front, org, one, two) })
	t.Run("designacoes_da_equipe", func(t *testing.T) { exerciseTeamJourney(t, pool, router, provider.URL, front, org, cycle, one, signIn) })
	t.Run("adesao_do_rh", func(t *testing.T) { exerciseParticipation(t, pool, router, provider.URL, front, org, one, signIn) })
	t.Run("equipe_do_plano", func(t *testing.T) {
		exerciseIndividualPlan(t, pool, router, provider.URL, front, org, cycle, account, one, signIn)
	})
	t.Run("originais_do_ciclo", func(t *testing.T) { exerciseDocuments(t, pool, router, cfg, provider, org, cycle, account, one, two) })
	file := workspace + "/" + cycle + "/summary/" + summary
	pdf := call("GET", file, front, one, 200)
	content, err := io.ReadAll(pdf.Body)
	if err != nil || string(content) != "original-ficticio" || pdf.Header.Get("Content-Type") != "application/pdf" {
		t.Fatal("original divergente")
	}
	query(`UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE account_id=$1 AND organization_id=$2 AND role_code='client_admin'`, account, org)
	call("GET", workspace+"/"+cycle+"/preliminary", front, two, 404)
	call("GET", file, front, one, 404)
	call("POST", workspace+"/"+cycle+"/journey/start", front, one, 404)
	call("GET", workspace, front, two, 404)
	query(`UPDATE rumo.access_grants SET revoked_at=NULL WHERE account_id=$1 AND organization_id=$2 AND role_code='client_admin'`, account, org)

	query(`UPDATE rumo.individual_sessions SET last_seen=statement_timestamp()-interval '31 minutes' WHERE token_hash=$1`, tokenHash(one.Value))
	call("GET", "/auth/session", front, one, 401)
	call("GET", "/auth/session", front, two, 200)
	call("POST", "/auth/logout", "https://other.example.test", two, 403)
	one = signIn(subject, true, 303)
	call("POST", "/auth/logout", front, one, 204)
	call("GET", "/auth/session", front, one, 401)
	call("GET", "/auth/session", front, two, 200)
	one = signIn(subject, true, 303)
	call("POST", "/auth/logout-all", front, two, 204)
	call("GET", "/auth/session", front, one, 401)
	call("GET", "/auth/session", front, two, 401)
	one = signIn(subject, true, 303)
	query(`UPDATE rumo.accounts SET disabled_at=clock_timestamp() WHERE id=$1`, account)
	call("GET", "/auth/session", front, one, 401)
	signIn(subject, true, 401)
}
