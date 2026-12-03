//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var demoSubjects = map[string]string{
	"rumo-demo-comercial":       "commercial",
	"rumo-demo-suporte":         "support",
	"rumo-demo-gestor-parceira": "partner-admin",
	"rumo-demo-consultor":       "partner-technical",
	"rumo-demo-method":          "method-editor",
	"rumo-demo-curator":         "library-curator",
	"rumo-demo-carlos":          "carlos-alfa",
	"rumo-demo-joana":           "joana-alfa",
	"rumo-demo-admin":           "rumo-admin",
	"rumo-demo-alfa":            "client-alfa",
	"rumo-demo-signer-alfa":     "signer-alfa",
	"rumo-demo-review-alfa":     "review-alfa",
	"rumo-demo-rh-alfa":         "rh-alfa",
	"rumo-demo-beta":            "client-beta",
	"rumo-demo-parceira":        "partner-consultant",
}

type demoAPI struct{ db *pgxpool.Pool }

type actorKey struct{}

func mountDemo(ctx context.Context, r chi.Router, db *pgxpool.Pool, frontendOrigin string) {
	api := demoAPI{db: db}
	go api.runCycleSchedule(ctx)
	go api.runNotices(ctx)
	r.Route("/v1", func(r chi.Router) {
		r.Use(demoCORS(frontendOrigin))
		r.Post("/shared/{inviteID}/code", api.requestGuestCode)
		r.Post("/shared/{inviteID}/verify", api.verifyGuestCode)
		r.Get("/shared/documents", api.guestDocuments)
		r.Get("/shared/documents/{docID}/{format}", api.guestOriginal)
		r.Get("/survey", api.survey)
		r.Post("/survey/submissions", api.submitSurvey)
		r.Group(func(r chi.Router) {
			r.Use(api.authenticate)
			r.Use(api.contractAccessGuard)
			r.With(api.requireModule("notif")).Get("/organizations/{id}/notifications", api.notificationSettings)
			r.With(api.requireModule("notif")).Post("/organizations/{id}/notifications/{category}", api.saveNoticeSettings)
			r.Get("/organizations/{id}/notifications/inbox", api.noticeInbox)
			r.Get("/me/notifications/inbox", api.personalNoticeInbox)
			r.Get("/organizations/{id}/contract-access", api.contractAccess)
			r.Post("/organizations/{id}/contract-access", api.changeContractAccess)
			r.Get("/organizations/{id}/signed-documents", api.signedDocuments)
			r.Get("/organizations/{id}/signed-documents/{cycleID}/{docID}/{format}", api.signedOriginal)
			r.Get("/organizations/{id}/monitors", api.monitors)
			r.With(api.requireModule("v7config")).Post("/organizations/{id}/cycles/{cycleID}/configure", api.configureCycle)
			r.Post("/organizations/{id}/cycles/{cycleID}/monitor", api.changeMonitor)
			r.With(api.requireModule("empresa")).Get("/organizations/{id}/structure", api.structureDesk)
			r.With(api.requireModule("empresa")).Post("/organizations/{id}/structure", api.changeStructure)
			r.With(api.requireModule("empresa")).Get("/organizations/{id}/structure/{elementID}", api.structureHistory)
			r.With(api.requireModule("v7config")).Post("/organizations/{id}/cycles/{cycleID}/scope", api.setCycleScope)
			r.Get("/organizations/{id}/sectors", api.sectors)
			r.With(api.requireModule("escuta")).Get("/organizations/{id}/cycles/{cycleID}/assessment/listening", api.listening)
			r.With(api.requireModule("escuta")).Post("/organizations/{id}/cycles/{cycleID}/assessment/listening", api.changeListening)
			r.With(api.requireModule("escuta")).Get("/organizations/{id}/cycles/{cycleID}/assessment/listening/fieldwork", api.fieldwork)
			r.With(api.requireModule("escuta")).Post("/organizations/{id}/cycles/{cycleID}/assessment/listening/fieldwork", api.addFieldwork)
			r.Get("/organizations/{id}/cycles/{cycleID}/assessment", api.assessmentView)
			r.Get("/organizations/{id}/cycles/{cycleID}/assessment/export/{format}", api.exportAssessment)
			r.Post("/organizations/{id}/cycles/{cycleID}/assessment/reprocess", api.reprocessAssessment)
			r.Post("/organizations/{id}/cycles/{cycleID}/assessment/release", api.releaseAssessment)
			r.Post("/organizations/{id}/cycles/{cycleID}/assessment/inventory", api.saveInventory)
			r.Post("/organizations/{id}/cycles/{cycleID}/assessment/reviews", api.reviewRisk)
			r.Post("/organizations/{id}/cycles/{cycleID}/assessment/actions/{actionID}", api.updateReportAction)
			r.Get("/organizations/{id}/cycles/{cycleID}/assessment/actions/{actionID}/evidence", api.actionEvidence)
			r.Get("/commercial/journey-editions", api.editionDesk)
			r.Post("/commercial/journey-editions", api.publishEdition)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/edition-reviews", api.editionQueue)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/edition", api.adoptEdition)
			r.Get("/commercial/help", api.helpDesk)
			r.Post("/commercial/help", api.editHelp)
			r.With(api.requireModule("v7help")).Get("/organizations/{id}/help", api.companyHelp)
			r.Get("/commercial/modules", api.moduleDesk)
			r.Post("/commercial/modules", api.changeMenu)
			r.Get("/organizations/{id}/modules", api.effectiveMenu)
			r.With(api.requireModule("v8library")).Get("/organizations/{id}/library/catalog", api.libraryCatalog)
			r.Get("/organizations/{id}/quotes", api.assistedQuotes)
			r.Post("/organizations/{id}/quotes", api.makeQuote)
			r.Post("/organizations/{id}/quotes/{quote}", api.decideQuote)
			r.Get("/commercial/method-brand", api.brandContracts)
			r.Post("/commercial/method-brand/{id}", api.saveBrandContract)
			r.Get("/commercial/sellers", api.sellers)
			r.Get("/commercial/sellers/{id}/offers", api.sellerCatalog)
			r.Post("/commercial/sellers/{id}/offers", api.saveOffer)
			r.Get("/commercial/plans", api.commercialPlans)
			r.Post("/commercial/plans", api.addCommercialPlan)
			r.With(api.requireModule("v8dashboard")).Get("/organizations/{id}/dashboard", api.dashboardCycles)
			r.With(api.requireModule("v8dashboard")).Get("/organizations/{id}/dashboard/{cycleID}", api.executiveDashboard)
			r.Get("/organizations/{id}/cycle-requests", api.cycleRequests)
			r.Post("/organizations/{id}/cycle-requests", api.newCycleRequest)
			r.Post("/organizations/{id}/cycle-requests/{request}/withdraw", api.decideCycleRequest)
			r.Get("/commercial/cycle-requests", api.commercialCycleRequests)
			r.Post("/commercial/cycle-requests/{request}/receive", api.decideCycleRequest)
			r.Get("/organizations/{id}/cycles/{cycleID}/reevaluation", api.reevaluation)
			r.Post("/organizations/{id}/cycles/{cycleID}/reevaluation", api.setReevaluation)
			r.Get("/organizations/{id}/report-logo", api.reportLogo)
			r.Post("/organizations/{id}/report-logo", api.saveReportLogo)
			r.Get("/organizations/{id}/channel", api.channelDesk)
			r.Post("/organizations/{id}/channel", api.saveChannel)
			r.Post("/organizations/{id}/channel/terms", api.channelTerms)
			r.Get("/organizations/{id}/capacity", api.capacityDesk)
			r.Post("/organizations/{id}/capacity", api.saveCapacity)
			r.Get("/methods", api.methodRegistry)
			r.Post("/methods", api.importMethod)
			r.Post("/methods/{proposalID}", api.editMethod)
			r.Get("/methods/{proposalID}/sources/{kind}", api.methodSource)
			r.Get("/library/catalog", api.libraryCatalog)
			r.Get("/library/curation", api.libraryDesk)
			r.Post("/library/curation/{contributionID}", api.reviewContribution)
			r.With(api.requireModule("v8library")).Get("/organizations/{id}/library", api.libraryDesk)
			r.With(api.requireModule("v8library")).Post("/organizations/{id}/library", api.offerContribution)
			r.With(api.requireModule("v8library")).Post("/organizations/{id}/library/{contributionID}", api.reviewContribution)
			r.With(api.requireModule("v8comparar")).Get("/organizations/{id}/comparisons", api.comparisonCycles)
			r.With(api.requireModule("v8comparar")).Get("/organizations/{id}/comparisons/{baseline}/{followup}", api.compareCycles)
			r.With(api.requireModule("v8comparar")).Post("/organizations/{id}/comparisons/{baseline}/{followup}", api.compareCycles)
			r.With(api.requireModule("v7monitor")).Get("/organizations/{id}/monitoring", api.effectiveness)
			r.With(api.requireModule("v7monitor")).Post("/organizations/{id}/monitoring/{measureID}/{operation}", api.changeEffectiveness)
			r.With(api.requireModule("v7monitor")).Get("/organizations/{id}/monitoring/{measureID}/evidence/{observationID}", api.effectivenessFile)
			r.Get("/organizations/{id}/plans", api.plans)
			r.Get("/organizations/{id}/cycles/{cycleID}/plan", api.executionPlan)
			r.Get("/organizations/{id}/cycles/{cycleID}/plan/export", api.planExport)
			r.Post("/organizations/{id}/cycles/{cycleID}/plan/access", api.planAccess)
			r.Post("/organizations/{id}/cycles/{cycleID}/plan/executions", api.saveExecution)
			r.Get("/organizations/{id}/cycles/{cycleID}/plan/executions/{measureID}/{executionID}/evidence", api.executionProof)
			r.With(api.requireModule("relatorio")).Get("/organizations/{id}/cycles/{cycleID}/feedback", api.feedbackOptions)
			r.With(api.requireModule("relatorio")).Post("/organizations/{id}/cycles/{cycleID}/feedback", api.editFeedback)
			r.With(api.requireModule("relatorio")).Get("/organizations/{id}/cycles/{cycleID}/reports", api.reportDesk)
			r.With(api.requireModule("relatorio")).Post("/organizations/{id}/cycles/{cycleID}/reports/publication", api.publishReport)
			r.With(api.requireModule("relatorio")).Post("/organizations/{id}/cycles/{cycleID}/reports/{kind}", api.changeReport)
			r.Get("/organizations/{id}/portability", api.portabilityOptions)
			r.Post("/organizations/{id}/portability", api.requestPortability)
			r.Get("/organizations/{id}/portability/issuer", api.portabilityIssuer)
			r.Post("/organizations/{id}/portability/preview", api.previewReturn)
			r.Post("/organizations/{id}/portability/restore/{previewID}", api.commitReturn)
			r.Get("/organizations/{id}/portability/history", api.restoredHistory)
			r.Get("/organizations/{id}/portability/history/{restoredID}", api.restoredCycle)
			r.Get("/organizations/{id}/portability/history/{restoredID}/{originalID}", api.restoredOriginal)
			r.Get("/organizations/{id}/portability/{requestID}/archive", api.portabilityArchive)
			r.Get("/organizations/{id}/cycles/{cycleID}/participation", api.participationDashboard)
			r.Get("/organizations/{id}/cycles/{cycleID}/participation/export", api.participationDashboard)
			r.Get("/organizations/{id}/cycles/{cycleID}/documents", api.documents)
			r.Get("/organizations/{id}/cycles/{cycleID}/documents/invitations", api.inviteList)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/invitations", api.createInvite)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/invitations/{inviteID}/revoke", api.revokeInvite)
			r.Get("/organizations/{id}/cycles/{cycleID}/documents/selection", api.selection)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/selection", api.changeSelection)
			r.Get("/organizations/{id}/cycles/{cycleID}/documents/selection/archive", api.selectionArchive)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/pathway", api.documentPathway)
			r.With(api.requireModule("evidencias")).Post("/organizations/{id}/cycles/{cycleID}/documents/evidence", api.evidenceDocument)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/plan", api.planDocument)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/inventory", api.inventoryDocument)
			r.Post("/organizations/{id}/cycles/{cycleID}/documents/aep", api.uploadAEP)
			r.Get("/organizations/{id}/cycles/{cycleID}/documents/{docID}/{format}", api.documentOriginal)
			r.Get("/organizations/{id}/cycles/{cycleID}/prevention", api.prevention)
			r.Post("/organizations/{id}/cycles/{cycleID}/prevention/decisions", api.decideMeasure)
			r.Post("/organizations/{id}/cycles/{cycleID}/prevention/link", api.carryMeasure)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/structure", api.adaptJourney)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/preference", api.setJourneyPreference)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey/mail", api.journeyMailDesk)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/mail", api.queueJourneyMail)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/visit", api.visitJourney)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/coordinator", api.coordinate)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/summary", api.generateProgram)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey/summary", api.lastProgram)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey/summary/{summaryID}/pdf", api.programOriginal)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey/evidence", api.journeyFiles)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/evidence", api.linkJourneyFile)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey/evidence/{fileID}", api.journeyFile)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/journeys", api.memberJourneys)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/journey-members", api.journeyMembers)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/access", api.journeyAccess)
			r.With(api.requireModule("v7journey")).Get("/organizations/{id}/cycles/{cycleID}/journey", api.journey)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/start", api.openJourney)
			r.With(api.requireModule("v7journey")).Post("/organizations/{id}/cycles/{cycleID}/journey/activities", api.updateJourney)
			r.Get("/organizations/{id}/cycles/{cycleID}/preliminary", api.preliminary)
			r.Post("/organizations/{id}/cycles/{cycleID}/preliminary", api.addPreliminary)
			r.With(api.requireModule("auditoria")).Get("/organizations/{id}/cycles/{cycleID}/history", api.cycleHistory)
			r.Get("/organizations/{id}/cycles", api.cycles)
			r.Post("/organizations/{id}/cycles", api.createCycle)
			r.Post("/organizations/{id}/cycles/{cycleID}/{action}", api.changeCycle)
			r.Get("/audit/scopes", api.auditScopes)
			r.Get("/organizations/{id}/audit", api.auditTimeline)
			r.Get("/organizations/{id}/audit/export/{format}", api.auditTimeline)
			r.Get("/directory", api.directory)
			r.Get("/organizations", api.organizations)
			r.Post("/organizations", api.createOrganization)
			r.Get("/organizations/{id}", api.organization)
			r.Get("/organizations/{id}/people", api.people)
			r.Post("/organizations/{id}/people", api.createPerson)
			r.Get("/organizations/{id}/transfers", api.transferDesk)
			r.Post("/organizations/{id}/transfers", api.requestTransfer)
			r.Get("/portfolio/transfers", api.incomingTransfers)
			r.Get("/portfolio/transfers/{transferID}/authorization", api.transferAuthorization)
			r.Post("/portfolio/transfers/{transferID}/decision", api.decideTransfer)
			r.Get("/partner/portfolio", api.partnerDirectory)
			r.Post("/partner/portfolio", api.addPartnerClient)
			r.Post("/partner/portfolio/{assignment}", api.changePartnerAccess)
			r.Get("/portfolio", api.portfolio)
			r.Post("/portfolio", api.assign)
			r.Post("/portfolio/{id}/revoke", api.revoke)
		})
	})
}

func demoCORS(allowedOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Vary", "Origin")
			origin := r.Header.Get("Origin")
			if origin != "" {
				if origin != allowedOrigin {
					http.Error(w, "Origem não autorizada.", http.StatusForbidden)
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (api demoAPI) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		subject := demoSubjects[token]
		if !ok || subject == "" {
			http.Error(w, "Selecione uma identidade de demonstração.", http.StatusUnauthorized)
			return
		}
		var actor pgtype.UUID
		err := api.db.QueryRow(r.Context(), `
			SELECT a.id FROM rumo.accounts a
			JOIN rumo.people p ON p.id = a.person_id
			JOIN rumo.organizations o ON o.id = p.organization_id
			WHERE a.identity_issuer = 'rumo-local-demo' AND a.identity_subject = $1
				AND a.disabled_at IS NULL AND p.archived_at IS NULL AND o.archived_at IS NULL
		`, subject).Scan(&actor)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "Identidade de demonstração indisponível.", http.StatusUnauthorized)
			} else {
				apiError(w, err)
			}
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, actor)))
	})
}

func actorID(r *http.Request) pgtype.UUID {
	return r.Context().Value(actorKey{}).(pgtype.UUID)
}

// Re-read grants and assignments for every operation, including requests using an existing token.
const accessSQL = `
	WITH grants AS (
		SELECT g.organization_id, g.role_code
		FROM rumo.access_grants g
		JOIN rumo.accounts a ON a.id = g.account_id
		JOIN rumo.people p ON p.id = a.person_id
		JOIN rumo.organizations home ON home.id = p.organization_id
		WHERE g.account_id = $1 AND g.revoked_at IS NULL
			AND (g.expires_at IS NULL OR g.expires_at > statement_timestamp())
			AND a.disabled_at IS NULL AND p.archived_at IS NULL AND home.archived_at IS NULL
	), partner_scope AS (
        SELECT DISTINCT pa.client_id, CASE WHEN g.role_code='partner_admin' THEN 'directory' ELSE s.access_mode END AS access_mode
        FROM grants g JOIN rumo.organizations p ON p.id=g.organization_id AND p.kind='partner' AND p.archived_at IS NULL
        JOIN rumo.portfolio_assignments pa ON pa.partner_id=p.id AND pa.revoked_at IS NULL
        JOIN rumo.organizations client ON client.id=pa.client_id AND client.archived_at IS NULL
        LEFT JOIN rumo.current_portfolio_seats s ON s.assignment_id=pa.id AND s.account_id=$1
        WHERE g.role_code='partner_admin' OR (g.role_code='partner_consultant' AND s.access_mode IN ('directory','read','edit'))
    ), administrator AS (
		SELECT 1 FROM grants g JOIN rumo.organizations o ON o.id = g.organization_id
		WHERE g.role_code = 'rumo_admin' AND o.kind = 'rumo' AND o.archived_at IS NULL
	)
`

const visibleOrganization = `
	o.archived_at IS NULL AND (
		(EXISTS (SELECT 1 FROM administrator) AND NOT EXISTS (
			SELECT 1 FROM rumo.portfolio_assignments pa
			WHERE pa.client_id = o.id AND pa.white_label AND pa.revoked_at IS NULL
		))
		OR (o.kind = 'client' AND EXISTS (
			SELECT 1 FROM grants g WHERE g.organization_id = o.id AND g.role_code IN ('client_admin', 'client_monitor','cycle_reviewer','journey_member','plan_member')
		))
		OR (o.kind='client' AND EXISTS (SELECT FROM partner_scope s WHERE s.client_id=o.id))
	)
`

type organization struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (api demoAPI) organizations(w http.ResponseWriter, r *http.Request) {
	rows, err := api.db.Query(r.Context(), accessSQL+
		`SELECT o.id::text, o.kind, o.name FROM rumo.organizations o WHERE `+directoryVisible+
		` ORDER BY o.name, o.id`, actorID(r))
	writeRows[organization](w, rows, err)
}

func (api demoAPI) organization(w http.ResponseWriter, r *http.Request) {
	id, ok := routeID(w, r)
	if !ok {
		return
	}
	var org organization
	err := api.db.QueryRow(r.Context(), accessSQL+
		`SELECT o.id::text, o.kind, o.name FROM rumo.organizations o WHERE o.id = $2 AND `+directoryVisible,
		actorID(r), id).Scan(&org.ID, &org.Kind, &org.Name)
	writeOne(w, http.StatusOK, org, err)
}

func (api demoAPI) createOrganization(w http.ResponseWriter, r *http.Request) {
	var input struct{ Name, Kind string }
	if !readJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 200 || (input.Kind != "client" && input.Kind != "partner") {
		http.Error(w, "Informe o nome e selecione cliente ou parceira.", http.StatusBadRequest)
		return
	}

	var org organization
	err := api.db.QueryRow(r.Context(), accessSQL+`
		, created AS (
			INSERT INTO rumo.organizations (kind, name)
			SELECT $2, $3 WHERE EXISTS (SELECT 1 FROM administrator)
			RETURNING id, kind, name
		), audited AS (
			INSERT INTO rumo.audit_events (organization_id, actor_id, action, resource_type, resource_id)
			SELECT id, $1, 'organization.created', 'organization', id FROM created
		)
		SELECT id::text, kind, name FROM created
	`, actorID(r), input.Kind, input.Name).Scan(&org.ID, &org.Kind, &org.Name)
	writeOne(w, http.StatusCreated, org, err)
}

type person struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Email *string `json:"email"`
}

const clientScope = `
	SELECT o.id FROM rumo.organizations o JOIN grants g ON g.organization_id = o.id
	WHERE o.id = $2 AND o.kind = 'client' AND o.archived_at IS NULL AND g.role_code = 'client_admin'
`

func (api demoAPI) people(w http.ResponseWriter, r *http.Request) {
	id, ok := routeID(w, r)
	if !ok {
		return
	}
	// The NULL row distinguishes an authorized empty list from an inaccessible organization.
	rows, err := api.db.Query(r.Context(), accessSQL+`, allowed AS (`+clientScope+`)
		SELECT p.id::text, p.name, p.email FROM (SELECT DISTINCT id FROM allowed) a
		LEFT JOIN rumo.people p ON p.organization_id = a.id AND p.archived_at IS NULL
		ORDER BY p.name, p.id
	`, actorID(r), id)
	if err != nil {
		apiError(w, err)
		return
	}
	defer rows.Close()

	result := []person{}
	allowed := false
	for rows.Next() {
		allowed = true
		var rowID, name, email *string
		if err := rows.Scan(&rowID, &name, &email); err != nil {
			apiError(w, err)
			return
		}
		if rowID != nil {
			result = append(result, person{ID: *rowID, Name: *name, Email: email})
		}
	}
	if err := rows.Err(); err != nil {
		apiError(w, err)
		return
	}
	writeOne(w, http.StatusOK, result, missingUnless(allowed))
}

func (api demoAPI) createPerson(w http.ResponseWriter, r *http.Request) {
	id, ok := routeID(w, r)
	if !ok {
		return
	}
	var input struct{ Name, Email string }
	if !readJSON(w, r, &input) {
		return
	}
	input.Name, input.Email = strings.TrimSpace(input.Name), strings.TrimSpace(input.Email)
	if input.Name == "" || len(input.Name) > 200 || len(input.Email) > 254 {
		http.Error(w, "Revise o nome e o e-mail do contato.", http.StatusBadRequest)
		return
	}

	var record person
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`), created AS (
		INSERT INTO rumo.people (organization_id, name, email)
		SELECT DISTINCT id, $3::text, NULLIF($4::text, '') FROM allowed
		RETURNING id, organization_id, name, email
	), audited AS (
		INSERT INTO rumo.audit_events (organization_id, actor_id, action, resource_type, resource_id)
		SELECT organization_id, $1, 'person.created', 'person', id FROM created
	)
	SELECT id::text, name, email FROM created
	`, actorID(r), id, input.Name, input.Email).Scan(&record.ID, &record.Name, &record.Email)
	writeOne(w, http.StatusCreated, record, err)
}

type assignment struct {
	ID       string `json:"id"`
	Partner  string `json:"partner"`
	Client   string `json:"client"`
	ClientID string `json:"clientId"`
}

func (api demoAPI) portfolio(w http.ResponseWriter, r *http.Request) {
	rows, err := api.db.Query(r.Context(), accessSQL+`
		SELECT pa.id::text, p.name, o.name, o.id::text AS client_id FROM rumo.portfolio_assignments pa
		JOIN rumo.organizations p ON p.id = pa.partner_id
		JOIN rumo.organizations o ON o.id = pa.client_id
		WHERE pa.revoked_at IS NULL AND NOT pa.white_label AND p.archived_at IS NULL
			AND (EXISTS (SELECT 1 FROM administrator) OR `+commercialActor+`) AND `+directoryVisible+
		` ORDER BY p.name, o.name, pa.id`, actorID(r))
	writeRows[assignment](w, rows, err)
}

func (api demoAPI) assign(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PartnerID string `json:"partnerId"`
		ClientID  string `json:"clientId"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	var partnerID, clientID pgtype.UUID
	if partnerID.Scan(input.PartnerID) != nil || clientID.Scan(input.ClientID) != nil {
		http.Error(w, "Selecione a parceira e a empresa cliente.", http.StatusBadRequest)
		return
	}
	var item assignment
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var locked pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id=$2 AND o.kind='client'
            AND EXISTS(SELECT FROM administrator) AND `+visibleOrganization+` FOR UPDATE OF o`, actorID(r), clientID).Scan(&locked)
		if err != nil {
			return err
		}
		var established bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.portfolio_assignments WHERE client_id=$1) OR
            EXISTS(SELECT FROM rumo.capacity_contracts WHERE organization_id=$1) OR EXISTS(SELECT FROM rumo.cycles WHERE organization_id=$1)
            OR EXISTS(SELECT FROM rumo.portfolio_transfers WHERE organization_id=$1)`, clientID).Scan(&established)
		if err != nil {
			return err
		}
		if established {
			return cycleError("A mudança de carteira desta empresa exige o pedido formal de transferência.")
		}
		return tx.QueryRow(ctx, `WITH created AS (
            INSERT INTO rumo.portfolio_assignments(partner_id,client_id)
            SELECT p.id,$3 FROM rumo.organizations p WHERE p.id=$2 AND p.kind='partner' AND p.archived_at IS NULL
            RETURNING id,partner_id,client_id
        ), audited AS (
            INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            SELECT client_id,$1,'portfolio.assigned','portfolio_assignment',id,jsonb_build_object('partner_id',partner_id) FROM created)
            SELECT a.id::text,p.name,c.name,c.id::text FROM created a JOIN rumo.organizations p ON p.id=a.partner_id
            JOIN rumo.organizations c ON c.id=a.client_id`, actorID(r), partnerID, clientID).Scan(&item.ID, &item.Partner, &item.Client, &item.ClientID)
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	writeOne(w, http.StatusCreated, item, nil)
}

func (api demoAPI) revoke(w http.ResponseWriter, r *http.Request) {
	id, ok := routeID(w, r)
	if !ok {
		return
	}
	tag, err := api.db.Exec(r.Context(), accessSQL+`, locked AS MATERIALIZED (
        SELECT o.id FROM rumo.organizations o JOIN rumo.portfolio_assignments a ON a.client_id=o.id
        WHERE a.id=$2 AND a.revoked_at IS NULL AND EXISTS(SELECT FROM administrator) AND `+visibleOrganization+` FOR UPDATE OF o
    ), revoked AS (
		UPDATE rumo.portfolio_assignments pa SET revoked_at = statement_timestamp()
		FROM rumo.organizations o WHERE pa.client_id IN (SELECT id FROM locked) AND pa.id = $2 AND pa.revoked_at IS NULL
			AND NOT pa.white_label AND o.id = pa.client_id
			AND EXISTS (SELECT 1 FROM administrator) AND `+visibleOrganization+`
		RETURNING pa.id, pa.client_id, pa.partner_id
	)
	INSERT INTO rumo.audit_events (organization_id, actor_id, action, resource_type, resource_id, details)
	SELECT client_id, $1, 'portfolio.revoked', 'portfolio_assignment', id,
		jsonb_build_object('partner_id', partner_id) FROM revoked
	`, actorID(r), id)
	if err == nil {
		err = missingUnless(tag.RowsAffected() == 1)
	}
	if err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func routeID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "Identificador inválido.", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	return readLimitedJSON(w, r, target, 8192)
}

func readLimitedJSON(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		err = decoder.Decode(new(any))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "O conteúdo excede o tamanho permitido para esta operação.", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, "Corpo JSON inválido.", http.StatusBadRequest)
	}
	return false
}

func writeRows[T any](w http.ResponseWriter, rows pgx.Rows, err error) {
	if err != nil {
		apiError(w, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	writeOne(w, http.StatusOK, items, err)
}

func writeOne(w http.ResponseWriter, status int, item any, err error) {
	if err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(item)
}

func missingUnless(found bool) error {
	if !found {
		return pgx.ErrNoRows
	}
	return nil
}

func apiError(w http.ResponseWriter, err error) {
	var dbError *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "Recurso indisponível para este perfil.", http.StatusNotFound)
	case errors.As(err, &dbError) && dbError.Code == "23505":
		http.Error(w, "Já existe um registro com esses dados.", http.StatusConflict)
	default:
		log.Printf("demo database failure (%T)", err)
		http.Error(w, "Não foi possível concluir a operação.", http.StatusInternalServerError)
	}
}
