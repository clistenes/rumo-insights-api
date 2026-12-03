//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"net/http"
)

func (api demoAPI) demoMethodAccess(r *http.Request, fn func(pgx.Tx, methodRoles) error) error {
	return pgx.BeginFunc(r.Context(), api.db, func(tx pgx.Tx) error { return authorizeMethodRole(r.Context(), tx, actorID(r), "", fn) })
}
