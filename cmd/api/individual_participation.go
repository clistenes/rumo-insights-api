package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a individualLogin) participation(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var org, cycle, doc pgtype.UUID
		if org.Scan(chi.URLParam(r, "id")) != nil || page != "list" && cycle.Scan(chi.URLParam(r, "cycleID")) != nil ||
			page == "report" && doc.Scan(chi.URLParam(r, "docID")) != nil {
			http.Error(w, "Identificador inválido.", 400)
			return
		}
		var view individualParticipationView
		var file documentFormat
		var data json.RawMessage
		var change monitorChange
		writing := r.Method == http.MethodPost
		options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead}
		if writing {
			var ok bool
			change, ok = readMonitorChange(w, r)
			if !ok {
				return
			}
			options = pgx.TxOptions{}
		}
		ctx := r.Context()
		err = pgx.BeginTxFunc(ctx, a.db, options, func(tx pgx.Tx) error {
			profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
			if errors.Is(err, pgx.ErrNoRows) {
				return errIndividualSession
			}
			if err != nil {
				return err
			}
			ac := assessmentAccess{org: org, cycle: cycle, actor: profile.Account}
			module := "resultados"
			if page == "monitors" {
				module = "ciclo"
			}
			var allowed bool
			err = tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
                WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND
                    (g.role_code='client_admin' OR (NOT $3 AND g.role_code='client_monitor')))
                AND rumo.contract_access($2) IN ('active','warning','read_only','export')
                AND (NOT $4 OR rumo.contract_access($2) IN ('active','warning'))
                AND EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code=$5 AND available)`,
				ac.actor, org, page == "monitors", writing, module).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
			switch page {
			case "list":
				return tx.QueryRow(ctx, accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,
                    'status',`+participationStatus+`,'closed',c.closed_at) ORDER BY c.created_at DESC,c.id),'[]')
                FROM rumo.cycles c WHERE c.organization_id=$2 AND c.mode='official' AND c.opened_at IS NOT NULL
                AND (EXISTS(`+clientScope+`) OR EXISTS(SELECT FROM rumo.cycle_monitors m JOIN grants g ON g.organization_id=m.organization_id AND g.role_code='client_monitor'
                    WHERE m.cycle_id=c.id AND m.account_id=$1 AND m.revoked_at IS NULL))`, ac.actor, org).Scan(&data)
			case "monitors":
				if writing {
					return saveMonitor(ctx, tx, ac, change)
				}
				return tx.QueryRow(ctx, accessSQL+`, candidates AS (`+monitorCandidates+`) SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',p.id,'name',p.name,
                    'authorized',EXISTS(SELECT FROM rumo.cycle_monitors m WHERE m.cycle_id=c.id AND m.account_id=p.id AND m.revoked_at IS NULL)) ORDER BY p.name,p.id)
                    FROM candidates p),'[]') FROM rumo.cycles c WHERE c.id=$3 AND c.mode='official' AND c.opened_at IS NOT NULL AND c.organization_id IN (`+clientScope+`)`, ac.actor, org, cycle).Scan(&data)
			case "view", "export":
				if err := loadParticipation(ctx, tx, ac, page == "export", &view.participationDashboard); err != nil || page == "export" || view.Status != "closed" {
					return err
				}
				return loadMonitorPublications(ctx, tx, ac, a.config.Issuer, &view)
			case "report":
				return loadMonitorReport(ctx, tx, ac, a.config.Issuer, doc, &file)
			}
			return pgx.ErrNoRows
		})
		var conflict cycleError
		var dbError *pgconn.PgError
		switch {
		case errors.Is(err, errIndividualSession):
			authFailure(w)
		case errors.Is(err, pgx.ErrNoRows):
			http.Error(w, "Recurso indisponível.", 404)
		case errors.As(err, &conflict):
			http.Error(w, conflict.Error(), 409)
		case errors.As(err, &dbError) && dbError.Code == "23505":
			http.Error(w, "A conta já possui acesso a este ciclo.", 409)
		case err != nil:
			loginUnavailable(w)
		case writing:
			w.WriteHeader(http.StatusNoContent)
		case page == "export":
			_ = writeParticipationCSV(w, view.participationDashboard)
		case page == "report":
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
			_, _ = w.Write(file.Bytes)
		default:
			w.Header().Set("Content-Type", "application/json")
			if page == "view" {
				_ = json.NewEncoder(w).Encode(view)
			} else {
				_, _ = w.Write(data)
			}
		}
	}
}
