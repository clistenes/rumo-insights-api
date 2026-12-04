package main

import (
	"context"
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
	return a.accountDeskWithIsolation("")
}

func (a individualLogin) accountDeskWithIsolation(level pgx.TxIsoLevel) accountDesk {
	return accountDesk{issuer: a.config.Issuer, run: func(r *http.Request, fn func(pgx.Tx, pgtype.UUID) error) error {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			return errIndividualSession
		}
		return pgx.BeginTxFunc(r.Context(), a.db, pgx.TxOptions{IsoLevel: level}, func(tx pgx.Tx) error {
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

// Serialize client changes with transfers and contract updates before checking current access.
func (api accountDesk) clientOperation(r *http.Request, org pgtype.UUID, fn func(pgx.Tx, pgtype.UUID) error) error {
	return api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		if r.Method != http.MethodGet {
			var locked pgtype.UUID
			if err := tx.QueryRow(r.Context(), `SELECT id FROM rumo.organizations WHERE id=$1 AND archived_at IS NULL FOR UPDATE`, org).Scan(&locked); err != nil {
				return err
			}
		}
		var allowed bool
		if err := tx.QueryRow(r.Context(), `SELECT rumo.contract_access($1) IN ('active','warning') OR ($2 AND rumo.contract_access($1) IN ('export','read_only'))`, org, r.Method == http.MethodGet).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		return fn(tx, actor)
	})
}

func requireCompanyModule(ctx context.Context, tx pgx.Tx, org pgtype.UUID, code string) error {
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code=$2 AND available)`, org, code).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return pgx.ErrNoRows
	}
	return nil
}

func (api accountDesk) clientModule(r *http.Request, org pgtype.UUID, code string, fn func(pgx.Tx, pgtype.UUID) error) error {
	return api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		if err := requireCompanyModule(r.Context(), tx, org, code); err != nil {
			return err
		}
		return fn(tx, actor)
	})
}
