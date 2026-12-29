package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const planRoleScope = `SELECT o.id FROM rumo.organizations o JOIN grants g ON g.organization_id=o.id
    WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND g.role_code IN ('client_admin','plan_member')`

func planClientAccess(ctx context.Context, tx pgx.Tx, ac *assessmentAccess, writing bool) error {
	if writing {
		var locked pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT c.id FROM rumo.cycles c WHERE c.id=$3 AND c.organization_id IN (`+planRoleScope+`)
            AND c.mode='official' FOR UPDATE`, ac.actor, ac.org, ac.cycle).Scan(&locked); err != nil {
			return err
		}
	}
	return tx.QueryRow(ctx, accessSQL+`, project AS (
        SELECT a.administer FROM rumo.plan_account_access a JOIN grants g ON g.organization_id=a.organization_id AND g.role_code='plan_member'
        WHERE a.organization_id=$2 AND a.cycle_id=$3 AND a.account_id=$1)
        SELECT EXISTS(`+clientScope+`),EXISTS(`+clientScope+`) OR EXISTS(SELECT FROM project WHERE administer) FROM rumo.cycles c
        WHERE c.organization_id IN (`+planRoleScope+`) AND c.id=$3 AND c.mode='official'
            AND (EXISTS(`+clientScope+`) OR EXISTS(SELECT FROM project))
            AND rumo.contract_access($2) IN ('active','warning','read_only','export')
            AND (NOT $4 OR rumo.contract_access($2) IN ('active','warning'))
            AND EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='plano' AND available)`,
		ac.actor, ac.org, ac.cycle, writing).Scan(&ac.client, &ac.planAdmin)
}

func (a individualLogin) plan(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var ac assessmentAccess
		if ac.org.Scan(chi.URLParam(r, "id")) != nil || page != "list" && ac.cycle.Scan(chi.URLParam(r, "cycleID")) != nil {
			http.Error(w, "Identificador inválido.", 400)
			return
		}
		var opinion planOpinionInput
		var opinions json.RawMessage
		var execution executionChange
		var access planAccessChange
		var measure, execID pgtype.UUID
		var proofRevision int
		var in measureDecision
		var rec *recommendation
		var link struct{ ID pgtype.UUID }
		switch page {
		case "opinions":
			if r.Method == http.MethodPost {
				var ok bool
				opinion, ok = readPlanOpinion(w, r)
				if !ok {
					return
				}
			}
		case "execution":
			var ok bool
			execution, ok = readExecution(w, r)
			if !ok {
				return
			}
		case "access":
			var ok bool
			access, ok = readPlanAccess(w, r)
			if !ok {
				return
			}
		case "proof":
			if raw := r.URL.Query().Get("revision"); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 {
					http.Error(w, "Revisão inválida.", 400)
					return
				}
				proofRevision = n
			}
			if measure.Scan(chi.URLParam(r, "measureID")) != nil || execID.Scan(chi.URLParam(r, "executionID")) != nil {
				http.Error(w, "Identificador inválido.", 400)
				return
			}
		case "decision":
			var ok bool
			in, rec, ok = readMeasureDecision(w, r)
			if !ok {
				return
			}
		case "link":
			if !readLimitedJSON(w, r, &link, 8192) {
				return
			}
			if !link.ID.Valid {
				http.Error(w, "Medida inválida.", 400)
				return
			}
		}
		ctx := r.Context()
		writing := r.Method == http.MethodPost
		var view preventionView
		var plan executionPlanView
		var cycles json.RawMessage
		var filename string
		var file []byte
		err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
			if errors.Is(err, pgx.ErrNoRows) {
				return errIndividualSession
			}
			if err != nil {
				return err
			}
			ac.actor = profile.Account
			if page == "list" {
				return tx.QueryRow(ctx, accessSQL+` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,'canWrite',rumo.contract_access($2) IN ('active','warning'),
                    'plan',`+planSummaryJSON+`) ORDER BY c.created_at DESC,c.id) FROM rumo.cycles c JOIN rumo.plan_summaries ps ON ps.cycle_id=c.id
                    WHERE c.organization_id=$2 AND c.mode='official' AND (EXISTS(`+clientScope+`) OR EXISTS(SELECT FROM rumo.plan_account_access p
                        WHERE p.cycle_id=c.id AND p.account_id=$1))),'[]')
                    WHERE EXISTS(`+planRoleScope+`) AND rumo.contract_access($2) IN ('active','warning','read_only','export') AND
                    EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='plano' AND available)`, ac.actor, ac.org).Scan(&cycles)
			}
			if err := planClientAccess(ctx, tx, &ac, writing); err != nil {
				return err
			}
			if ac.planAdmin && !profile.MFA {
				return errIndividualSession
			}
			switch page {
			case "project":
				plan, err = loadExecutionPlan(ctx, tx, ac)
				return err
			case "execution":
				return savePlanExecution(ctx, tx, ac, execution)
			case "proof":
				return loadExecutionProof(ctx, tx, ac, measure, execID, proofRevision, &filename, &file)
			}
			if !ac.planAdmin {
				return pgx.ErrNoRows
			}
			switch page {
			case "opinions":
				if writing {
					return savePlanOpinion(ctx, tx, ac, opinion, false)
				}
				return readPlanOpinions(ctx, tx, ac, &opinions)
			case "access":
				return savePlanAccess(ctx, tx, ac, access)
			case "measures":
				return loadPrevention(ctx, tx, ac, &view)
			case "decision":
				return saveMeasureDecision(ctx, tx, ac, in, rec)
			case "link":
				return carryPrevention(ctx, tx, ac, link.ID)
			}
			return pgx.ErrNoRows
		})
		var conflict cycleError
		switch {
		case errors.Is(err, errIndividualSession):
			authFailure(w)
		case errors.Is(err, pgx.ErrNoRows):
			http.Error(w, "Recurso indisponível.", 404)
		case errors.As(err, &conflict):
			http.Error(w, conflict.Error(), 409)
		case err != nil:
			loginUnavailable(w)
		case page == "proof":
			downloadPrivate(w, filename, file)
		case writing:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Content-Type", "application/json")
			switch page {
			case "opinions":
				_, _ = w.Write(opinions)
			case "list":
				_, _ = w.Write(cycles)
			case "project":
				_ = json.NewEncoder(w).Encode(plan)
			default:
				_ = json.NewEncoder(w).Encode(view)
			}
		}
	}
}
