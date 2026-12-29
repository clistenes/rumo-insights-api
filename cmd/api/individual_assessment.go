package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const assessmentRoles = `, roles AS (
    SELECT g.role_code FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
    WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND g.role_code IN ('client_admin','cycle_reviewer')
)`
const partnerAssessmentRead = `EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit'))`
const partnerAssessmentEdit = `EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode='edit')`
const assessmentModules = ` (SELECT count(*)=2 FROM rumo.company_menu($2,` + publishedMenu + `) WHERE code IN ('resultados','inventario') AND available)`
const nativeAssessmentEdition = `e.issuer=$3 AND c.mode='official' AND c.status='closed'
        AND c.scope_snapshot->>'method'=$4 AND c.scope_snapshot->'instrument'->>'packageDigest'=e.package_digest`
const assessmentCycle = ` FROM rumo.cycles c JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
    WHERE c.organization_id=$2 AND ` + nativeAssessmentEdition

func (a individualLogin) assessments(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		authFailure(w)
		return
	}
	var org pgtype.UUID
	if org.Scan(chi.URLParam(r, "id")) != nil {
		http.NotFound(w, r)
		return
	}
	var cycles json.RawMessage
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, accessSQL+assessmentRoles+` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,'planAvailable',EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='plano' AND available),'reports',(SELECT label FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='relatorio' AND available),'listening',(SELECT label FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='escuta' AND available),'canWrite',rumo.contract_access($2) IN ('active','warning')) ORDER BY c.closed_at DESC,c.id)`+assessmentCycle+`),'[]')
            WHERE (EXISTS(SELECT FROM roles) OR `+partnerAssessmentRead+`) AND rumo.contract_access($2) IN ('active','warning','read_only','export') AND `+assessmentModules, p.Account, org, a.config.Issuer, nativeMethodVersion).Scan(&cycles)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, cycles, nil)
}

func (a individualLogin) assessmentAccessFor(w http.ResponseWriter, r *http.Request, partners bool, fn func(pgx.Tx, assessmentAccess) error) error {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		return errIndividualSession
	}
	var ac assessmentAccess
	if ac.org.Scan(chi.URLParam(r, "id")) != nil || ac.cycle.Scan(chi.URLParam(r, "cycleID")) != nil {
		return pgx.ErrNoRows
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		ac.actor = p.Account
		err = tx.QueryRow(ctx, accessSQL+assessmentRoles+` SELECT EXISTS(SELECT FROM roles WHERE role_code='cycle_reviewer'),
            EXISTS(SELECT FROM roles WHERE role_code='client_admin'),$7 AND `+partnerAssessmentRead+`,$7 AND `+partnerAssessmentEdit+assessmentCycle+` AND c.id=$5 AND (EXISTS(SELECT FROM roles) OR $7 AND `+partnerAssessmentRead+`)
            AND rumo.contract_access($2) IN ('active','warning','read_only','export') AND (NOT $6 OR rumo.contract_access($2) IN ('active','warning'))
            AND `+assessmentModules+` FOR UPDATE OF c`, ac.actor, ac.org, a.config.Issuer, nativeMethodVersion, ac.cycle, r.Method == http.MethodPost, partners).Scan(&ac.reviewer, &ac.client, &ac.partnerRead, &ac.partnerEdit)
		if err != nil {
			return err
		}
		return fn(tx, ac)
	})
}

func (a individualLogin) assessmentPreliminary(w http.ResponseWriter, r *http.Request) {
	var records []preliminaryRecord
	err := a.assessmentAccessFor(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer && !ac.partnerEdit {
			return pgx.ErrNoRows
		}
		var err error
		records, err = loadPreliminary(r.Context(), tx, ac.cycle)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, records, nil)
}

func (a individualLogin) assessmentModule(code string) assessmentHTTP {
	return assessmentHTTP{authorize: func(w http.ResponseWriter, r *http.Request, partners bool, fn func(pgx.Tx, assessmentAccess) error) error {
		return a.assessmentAccessFor(w, r, partners, func(tx pgx.Tx, ac assessmentAccess) error {
			var available bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code=$2 AND available)`, ac.org, code).Scan(&available); err != nil {
				return err
			}
			if !available {
				return pgx.ErrNoRows
			}
			return fn(tx, ac)
		})
	}}
}
