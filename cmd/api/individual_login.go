package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

const browserCookie = "__Host-rumo-login"
const sessionCookie = "__Host-rumo-session"

type loginConfig struct {
	Mail                                    *enrollmentMailer
	Issuer, ClientID, Secret, API, Frontend string
	MFAClasses                              []string
}
type individualLogin struct {
	db         *pgxpool.Pool
	config     loginConfig
	oauth      oauth2.Config
	verify     *oidc.IDTokenVerifier
	httpClient *http.Client
}

func loginEnvironment(frontend string) (loginConfig, error) {
	c := loginConfig{Issuer: os.Getenv("RUMO_OIDC_ISSUER"), ClientID: os.Getenv("RUMO_OIDC_CLIENT_ID"), API: os.Getenv("RUMO_API_ORIGIN"), Frontend: frontend,
		MFAClasses: strings.Fields(os.Getenv("RUMO_OIDC_MFA_ACR"))}
	secret := os.Getenv("RUMO_OIDC_CLIENT_SECRET_FILE")
	if c.Issuer == "" && (c.ClientID != "" || secret != "" || len(c.MFAClasses) > 0) {
		return c, errors.New("RUMO_OIDC_ISSUER is required for individual login")
	}
	if secret != "" {
		data, err := os.ReadFile(secret)
		if err != nil {
			return c, errors.New("cannot read OIDC client secret file")
		}
		c.Secret = strings.TrimSpace(string(data))
		if c.Secret == "" {
			return c, errors.New("empty OIDC client secret")
		}
	}
	var err error
	c.Mail, err = enrollmentMailEnvironment()
	return c, err
}
func trustedLoginURL(raw string, origin bool) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && !u.ForceQuery &&
		u.RawQuery == "" && (!origin || u.EscapedPath() == "")
}
func individualPool(ctx context.Context, db *pgxpool.Pool, issuer string) (*pgxpool.Pool, error) {
	config := db.Config()
	config.ConnConfig.RuntimeParams["rumo.identity_issuer"] = issuer
	return pgxpool.NewWithConfig(ctx, config)
}

func configureLogin(ctx context.Context, r chi.Router, db *pgxpool.Pool, c loginConfig, client *http.Client) error {
	if c.Issuer == "" {
		return nil
	}
	if !trustedLoginURL(c.Issuer, false) || !trustedLoginURL(c.API, true) || !trustedLoginURL(c.Frontend, true) || strings.TrimSpace(c.ClientID) == "" {
		return errors.New("individual login requires a client ID, HTTPS issuer, API and frontend origins")
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), c.Issuer)
	if err != nil {
		return errors.New("cannot load configured OIDC provider")
	}
	var meta struct {
		JWKS string `json:"jwks_uri"`
	}
	endpoint := provider.Endpoint()
	if err = provider.Claims(&meta); err != nil || !trustedLoginURL(meta.JWKS, false) || !trustedLoginURL(endpoint.AuthURL, false) || !trustedLoginURL(endpoint.TokenURL, false) {
		return errors.New("invalid OIDC discovery endpoints")
	}
	// Every connection used by this installation, including survey and delivery workers,
	// resolves the same published menu. Demo requests keep their original pool.
	db, err = individualPool(ctx, db, c.Issuer)
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, `INSERT INTO rumo.individual_menu_revisions(issuer,revision,state,rules)
        VALUES($1,1,'published','{}') ON CONFLICT(issuer,revision) DO NOTHING`, c.Issuer); err != nil {
		db.Close()
		return err
	}
	context.AfterFunc(ctx, db.Close)
	login := individualLogin{db: db, config: c, httpClient: client, verify: provider.VerifierContext(oidc.ClientContext(ctx, client), &oidc.Config{ClientID: c.ClientID}),
		oauth: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.Secret, Endpoint: endpoint, RedirectURL: c.API + "/auth/callback", Scopes: []string{oidc.ScopeOpenID}}}
	r.Route("/survey", func(r chi.Router) {
		survey := surveyAPI{db: db, issuer: c.Issuer}
		r.Use(login.origins)
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Origin") == c.Frontend {
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				}
				next.ServeHTTP(w, r)
			})
		})
		r.Options("/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
		r.Options("/submissions", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
		r.Get("/", survey.survey)
		r.Post("/submissions", survey.submitSurvey)
	})
	r.Route("/auth", func(r chi.Router) {
		r.Use(login.origins)
		methods := methodDesk{authorize: login.authorizeMethod}
		methods.suggest = methods.extractSource
		methods.routes(r)
		methods.nativeRoutes(r)
		r.Route("/guests", login.documentGuestRoutes)
		r.Options("/*", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
		r.Post("/login", login.begin)
		r.Get("/organizations/{id}/invitations", login.invitations)
		r.Post("/organizations/{id}/invitations", login.invitations)
		r.Post("/organizations/{id}/invitations/{invitation}/revoke", login.invitations)
		r.Get("/callback", login.callback)
		r.Get("/session", login.session)
		r.Post("/activity", login.activity)
		r.Get("/organizations/{id}/participation", login.participation("list"))
		r.Get("/organizations/{id}/participation/{cycleID}", login.participation("view"))
		r.Get("/organizations/{id}/participation/{cycleID}/export", login.participation("export"))
		r.Get("/organizations/{id}/participation/{cycleID}/reports/{docID}/pdf", login.participation("report"))
		r.Get("/organizations/{id}/participation/{cycleID}/monitors", login.participation("monitors"))
		r.Post("/organizations/{id}/participation/{cycleID}/monitors", login.participation("monitors"))
		registerPlanReviewRoutes(r, login)
		r.Get("/organizations/{id}/plans", login.plan("list"))
		r.Get("/organizations/{id}/plans/{cycleID}", login.plan("project"))
		r.Post("/organizations/{id}/plans/{cycleID}/access", login.plan("access"))
		r.Post("/organizations/{id}/plans/{cycleID}/executions", login.plan("execution"))
		r.Get("/organizations/{id}/plans/{cycleID}/executions/{measureID}/{executionID}/evidence", login.plan("proof"))
		r.Get("/organizations/{id}/plans/{cycleID}/prevention", login.plan("measures"))
		r.Post("/organizations/{id}/plans/{cycleID}/prevention/decisions", login.plan("decision"))
		r.Post("/organizations/{id}/plans/{cycleID}/prevention/link", login.plan("link"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/documents/invitations", login.documents("invites"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/invitations", login.documents("invite"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/invitations/{inviteID}/revoke", login.documents("revoke"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/documents/selection", login.documents("selection"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/selection", login.documents("selection"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/documents/selection/archive", login.documents("archive"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/documents", login.documents("list"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/documents/{docID}/{format}", login.documents("original"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/pathway", login.documents("pathway"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/evidence", login.documents("evidence"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/aep", login.documents("aep"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/inventory", login.documents("inventory"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/documents/plan", login.documents("plan"))
		r.Get("/organizations/{id}/cycles/preparation", login.cycleDraft)
		assessmentHTTP{authorize: login.assessmentAccessFor}.routes(r)
		login.privateListening().listeningRoutes(r)
		portfolio := login.accountDesk()
		portfolio.partnerRoutes(r)
		portfolio.transferRoutes(r)
		portfolio.commercialRoutes(r)
		portfolio.structureRoutes(r)
		portfolio.contactRoutes(r)
		login.accountDeskWithIsolation(pgx.RepeatableRead).directoryRoutes(r)
		r.Get("/organizations/{id}/profile", portfolio.companyProfile)
		r.Post("/organizations/{id}/profile", portfolio.companyProfile)
		r.Get("/organizations/{id}/members", portfolio.companyMembers)
		r.Post("/organizations/{id}/members", portfolio.companyMembers)
		portfolio.noticeRoutes(r)
		portfolio.libraryRoutes(r)
		portfolio.moduleRoutes(r)
		portfolio.helpRoutes(r)
		portfolio.brandRoutes(r)
		portfolio.editionRoutes(r)
		portfolio.cycleConfigurationRoutes(r)
		journeyMail := journeyMailDesk{accountDesk: portfolio, enabled: c.Mail != nil}
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/mail", journeyMail.list)
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/mail", journeyMail.queue)
		portfolio.monitoringRoutes(r)
		assessmentHTTP{authorize: login.assessmentAccessFor}.reevaluationRoutes(r)
		login.accountDeskWithIsolation(pgx.RepeatableRead).portabilityRoutes(r)
		portfolio.offerRoutes(r)
		portfolio.cycleRequestRoutes(r)
		r.Get("/commercial/organizations", portfolio.directCompanies)
		r.Get("/commercial/help-partners", portfolio.helpPartners)
		r.Get("/organizations/{id}/technical-access", portfolio.technicalAccess)
		r.Post("/organizations/{id}/technical-access", portfolio.technicalAccess)
		r.Get("/organizations/{id}/technical-access/{requestID}", portfolio.technicalView)
		r.Post("/commercial/organizations", portfolio.addDirectOrganization)
		r.Get("/partner/clients", portfolio.consultantClients)
		reports := login.assessmentModule("relatorio")
		reports.reportRoutes(r)
		r.Get("/organizations/{id}/cycles/{cycleID}/feedback/originals", reports.feedbackOriginals)
		r.Get("/organizations/{id}/cycles/{cycleID}/feedback/originals/{docID}/{format}", reports.feedbackOriginals)
		r.Get("/organizations/{id}/assessments", login.assessments)
		r.Get("/organizations/{id}/cycles/{cycleID}/preliminary", login.assessmentPreliminary)
		r.Get("/organizations/{id}/cycles/{cycleID}/commands", login.cycleCommands)
		r.Post("/organizations/{id}/cycles/{cycleID}/commands", login.cycleCommands)
		r.Get("/organizations/{id}/cycles/{cycleID}/tests/{testID}", login.rehearsal)
		r.Post("/organizations/{id}/cycles/{cycleID}/tests/{testID}/close", login.rehearsal)
		r.Get("/organizations/{id}/cycles/{cycleID}/tests/{testID}/export/{kind}/{format}", login.rehearsal)
		r.Post("/organizations/{id}/cycles/preparation", login.cycleDraft)
		r.Get("/organizations/{id}/dashboard", login.workspace("cycles"))
		r.Get("/organizations/{id}/dashboard/{cycleID}", login.workspace("overview"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/preliminary", login.workspace("preliminary"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/preliminary", login.workspace("preliminary"))
		r.Get("/organizations/{id}/journeys/{cycleID}/drafts/{task}", login.journeyDraft(true))
		r.Post("/organizations/{id}/journeys/{cycleID}/drafts/{task}", login.journeyDraft(true))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/drafts/{task}", login.journeyDraft(false))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/drafts/{task}", login.journeyDraft(false))
		r.Get("/organizations/{id}/journeys/{cycleID}/evidence", login.scopedWorkspace("evidence", true))
		r.Post("/organizations/{id}/journeys/{cycleID}/evidence", login.scopedWorkspace("evidence", true))
		r.Get("/organizations/{id}/journeys/{cycleID}/evidence/{fileID}", login.scopedWorkspace("file", true))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/evidence", login.scopedWorkspace("evidence", false))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/evidence", login.scopedWorkspace("evidence", false))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/evidence/{fileID}", login.scopedWorkspace("file", false))
		r.Post("/organizations/{id}/journeys/{cycleID}/visit", login.scopedWorkspace("visit", true))
		r.Post("/organizations/{id}/journeys/{cycleID}/preference", login.scopedWorkspace("preference", true))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/visit", login.workspace("visit"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/preference", login.workspace("preference"))
		r.Get("/organizations/{id}/journeys", login.scopedWorkspace("cycles", true))
		r.Get("/organizations/{id}/journeys/{cycleID}", login.scopedWorkspace("journey", true))
		r.Post("/organizations/{id}/journeys/{cycleID}/activities", login.scopedWorkspace("activity", true))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/permissions", login.workspace("permissions"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/permissions", login.workspace("permissions"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/coordinator", login.workspace("coordinator"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/summaries", login.workspace("summaries"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/summaries", login.workspace("generate"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey/summaries/{summaryID}", login.workspace("summaryView"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/structure", login.workspace("structure"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/start", login.workspace("start"))
		r.Post("/organizations/{id}/dashboard/{cycleID}/journey/activities", login.workspace("activity"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/journey", login.workspace("journey"))
		r.Get("/organizations/{id}/dashboard/{cycleID}/summary/{summaryID}", login.workspace("summary"))
		r.Post("/logout", login.logout)
		r.Post("/logout-all", login.logout)
	})
	go (cycleSchedule{db: db, issuer: c.Issuer}).runCycleSchedule(ctx)
	notices := noticeWorker{db: db, issuer: c.Issuer}
	if c.Mail != nil {
		notices.send = c.Mail.send
		notices.journey = (journeyMailWorker{db: db, issuer: c.Issuer, frontend: c.Frontend, send: c.Mail.sendJourney}).deliver
		go login.runEnrollmentMail(ctx)
	}
	go notices.runNotices(ctx)
	return nil
}

func (a individualLogin) origins(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if (r.Method == http.MethodPost || r.Method == http.MethodOptions) && origin != a.config.Frontend {
			http.Error(w, "Origem não autorizada.", 403)
			return
		}
		if origin == a.config.Frontend {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		next.ServeHTTP(w, r)
	})
}
func loginRandom() string {
	var data [32]byte
	rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}
func tokenHash(value string) []byte { v := sha256.Sum256([]byte(value)); return v[:] }
func validLoginToken(s string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return len(s) == 43 && err == nil && len(b) == 32
}
func loginCookie(w http.ResponseWriter, key, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: key, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func authFailure(w http.ResponseWriter) {
	http.Error(w, "Acesso individual indisponível. Entre novamente ou consulte a administração.", http.StatusUnauthorized)
}
func loginUnavailable(w http.ResponseWriter) {
	http.Error(w, "O serviço de acesso individual está indisponível.", http.StatusServiceUnavailable)
}

func (a individualLogin) begin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Solicitação de acesso inválida.", 400)
		return
	}
	var invite pgtype.UUID
	if v := r.PostForm.Get("invitation"); v != "" && invite.Scan(v) != nil {
		authFailure(w)
		return
	}
	browser := loginRandom()
	if c, err := r.Cookie(browserCookie); err == nil && validLoginToken(c.Value) {
		browser = c.Value
	}
	state, nonce, verifier := loginRandom(), loginRandom(), oauth2.GenerateVerifier()
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM rumo.login_challenges WHERE expires_at<=statement_timestamp()`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rumo.individual_sessions WHERE expires_at<=statement_timestamp() OR last_seen<=statement_timestamp()-interval '30 minutes'`); err != nil {
			return err
		}
		if invite.Valid {
			var eligible bool
			if err := tx.QueryRow(ctx, `SELECT true FROM rumo.usable_account_invitations WHERE id=$1 AND issuer=$2`, invite, a.config.Issuer).Scan(&eligible); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO rumo.login_challenges(state_hash,browser_hash,nonce,verifier,invitation_id) VALUES($1,$2,$3,$4,$5)`, tokenHash(state), tokenHash(browser), nonce, verifier, invite)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		authFailure(w)
		return
	}
	if err != nil {
		loginUnavailable(w)
		return
	}
	loginCookie(w, browserCookie, browser, 300)
	flow := a.oauth
	if invite.Valid {
		flow.Scopes = []string{oidc.ScopeOpenID, "email"}
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)}
	if invite.Valid {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	if len(a.config.MFAClasses) > 0 {
		opts = append(opts, oauth2.SetAuthURLParam("acr_values", strings.Join(a.config.MFAClasses, " ")))
	}
	http.Redirect(w, r, flow.AuthCodeURL(state, opts...), http.StatusSeeOther)
}

func (a individualLogin) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	cookie, err := r.Cookie(browserCookie)
	if err != nil || !validLoginToken(cookie.Value) || !validLoginToken(state) || len(q["state"]) != 1 {
		authFailure(w)
		return
	}
	var nonce, verifier string
	var invite pgtype.UUID
	ctx := oidc.ClientContext(r.Context(), a.httpClient)
	err = a.db.QueryRow(ctx, `DELETE FROM rumo.login_challenges WHERE state_hash=$1 AND browser_hash=$2 AND expires_at>statement_timestamp() RETURNING nonce,verifier,invitation_id`,
		tokenHash(state), tokenHash(cookie.Value)).Scan(&nonce, &verifier, &invite)
	if errors.Is(err, pgx.ErrNoRows) {
		authFailure(w)
		return
	}
	if err != nil {
		loginUnavailable(w)
		return
	}
	code := q.Get("code")
	if q.Get("error") != "" || code == "" || len(code) > 8192 || len(q["code"]) != 1 {
		authFailure(w)
		return
	}
	grant, err := a.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		authFailure(w)
		return
	}
	raw, _ := grant.Extra("id_token").(string)
	id, err := a.verify.Verify(ctx, raw)
	if err != nil || id.Subject == "" || len(id.Subject) > 255 || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(nonce)) != 1 {
		authFailure(w)
		return
	}
	var claims struct {
		Email    string   `json:"email"`
		Verified bool     `json:"email_verified"`
		AMR      []string `json:"amr"`
		ACR      string   `json:"acr"`
		AZP      string   `json:"azp"`
	}
	if err = id.Claims(&claims); err != nil || (len(id.Audience) > 1 || claims.AZP != "") && claims.AZP != a.config.ClientID || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		authFailure(w)
		return
	}
	mfa := slices.Contains(claims.AMR, "mfa") || claims.ACR != "" && slices.Contains(a.config.MFAClasses, claims.ACR)
	handle := loginRandom()
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if invite.Valid {
			if err := acceptAccountInvitation(ctx, tx, invite, a.config.Issuer, id.Subject, claims.Email, claims.Verified, mfa); err != nil {
				return err
			}
		}
		var account, home pgtype.UUID
		var privileged bool
		err := tx.QueryRow(ctx, `SELECT a.id,p.organization_id,rights.privileged FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id JOIN rumo.organizations h ON h.id=p.organization_id
            `+individualRights+` WHERE a.identity_issuer=$1 AND a.identity_subject=$2 AND a.disabled_at IS NULL AND p.archived_at IS NULL AND h.archived_at IS NULL
            AND rights.roles>0 FOR UPDATE OF a`, a.config.Issuer, id.Subject).Scan(&account, &home, &privileged)
		if err != nil {
			return err
		}
		if privileged && !mfa {
			return pgx.ErrNoRows
		}
		if old, err := r.Cookie(sessionCookie); err == nil && validLoginToken(old.Value) {
			if _, err = tx.Exec(ctx, `DELETE FROM rumo.individual_sessions WHERE token_hash=$1`, tokenHash(old.Value)); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rumo.individual_sessions(token_hash,account_id,issuer,subject,mfa) VALUES($1,$2,$3,$4,$5)`, tokenHash(handle), account, a.config.Issuer, id.Subject, mfa); err != nil {
			return err
		}
		return recordLoginEvent(ctx, tx, account, home, "identity.login")
	})
	if errors.Is(err, pgx.ErrNoRows) {
		authFailure(w)
		return
	}
	if err != nil {
		loginUnavailable(w)
		return
	}
	loginCookie(w, sessionCookie, handle, 8*60*60)
	http.Redirect(w, r, a.config.Frontend+"/", http.StatusSeeOther)
}
