//go:build rumo_demo

package main

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (api demoAPI) contractAccessGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/v1/organizations/{id}"
		pattern := chi.RouteContext(r.Context()).RoutePattern()
		if !strings.HasPrefix(pattern, prefix) {
			next.ServeHTTP(w, r)
			return
		}
		route := strings.TrimPrefix(pattern, prefix)
		// Contract administration has its own commercial and client scopes.
		if route == "/contract-access" || route == "/notifications/inbox" {
			next.ServeHTTP(w, r)
			return
		}
		org, ok := routeID(w, r)
		if !ok {
			return
		}
		var mode string
		if err := api.db.QueryRow(r.Context(), `SELECT rumo.contract_access($1)`, org).Scan(&mode); err != nil {
			apiError(w, err)
			return
		}
		read := r.Method == http.MethodGet
		if mode == "active" || mode == "warning" || ((mode == "export" || mode == "read_only") && (read || route == "/portability")) ||
			(mode == "signed_only" && read && (route == "/signed-documents" || route == "/signed-documents/{cycleID}/{docID}/{format}")) {
			next.ServeHTTP(w, r)
			return
		}
		if route == "/capacity" {
			var allowed bool
			if err := api.db.QueryRow(r.Context(), accessSQL+` SELECT EXISTS(`+directContractScope+`)`, actorID(r), org).Scan(&allowed); err != nil {
				apiError(w, err)
				return
			}
			if allowed {
				next.ServeHTTP(w, r)
				return
			}
		}
		apiError(w, pgx.ErrNoRows)
	})
}
