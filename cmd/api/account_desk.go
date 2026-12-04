package main

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type accountDesk struct {
	demo   bool
	issuer string
	run    func(*http.Request, func(pgx.Tx, pgtype.UUID) error) error
}

func (a individualLogin) accountDesk() accountDesk {
	return accountDesk{issuer: a.config.Issuer, run: func(r *http.Request, fn func(pgx.Tx, pgtype.UUID) error) error {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			return errIndividualSession
		}
		return pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
			p, err := individualSession(r.Context(), tx, cookie.Value, a.config.Issuer)
			if errors.Is(err, pgx.ErrNoRows) {
				return errIndividualSession
			}
			if err != nil {
				return err
			}
			return fn(tx, p.Account)
		})
	}}
}

func (api accountDesk) organization(r *http.Request, org pgtype.UUID, fn func(pgx.Tx, pgtype.UUID) error) error {
	return api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		if !api.demo {
			var present bool
			if err := tx.QueryRow(r.Context(), `SELECT rumo.organization_in_issuer($1,$2)`, org, api.issuer).Scan(&present); err != nil {
				return err
			}
			if !present {
				return pgx.ErrNoRows
			}
		}
		return fn(tx, actor)
	})
}
