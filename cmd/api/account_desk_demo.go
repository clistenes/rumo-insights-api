//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api demoAPI) accountDesk() accountDesk {
	return accountDesk{demo: true, issuer: "rumo-local-demo", run: func(r *http.Request, fn func(pgx.Tx, pgtype.UUID) error) error {
		return pgx.BeginFunc(r.Context(), api.db, func(tx pgx.Tx) error { return fn(tx, actorID(r)) })
	}}
}
