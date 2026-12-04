//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api demoAPI) accountDesk() accountDesk {
	return api.accountDeskWithIsolation("")
}

func (api demoAPI) accountDeskWithIsolation(level pgx.TxIsoLevel) accountDesk {
	return accountDesk{demo: true, issuer: "rumo-local-demo", run: func(r *http.Request, fn func(pgx.Tx, pgtype.UUID) error) error {
		return pgx.BeginTxFunc(r.Context(), api.db, pgx.TxOptions{IsoLevel: level}, func(tx pgx.Tx) error { return fn(tx, actorID(r)) })
	}}
}
