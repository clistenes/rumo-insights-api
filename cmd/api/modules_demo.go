//go:build rumo_demo

package main

import "net/http"

func (api demoAPI) requireModule(code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			org, ok := routeID(w, r)
			if !ok {
				return
			}
			var available bool
			err := api.db.QueryRow(r.Context(), `SELECT available FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code=$2`, org, code).Scan(&available)
			if err == nil {
				err = missingUnless(available)
			}
			if err != nil {
				apiError(w, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
