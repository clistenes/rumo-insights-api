//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const partnerManagers = `SELECT o.id FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
    WHERE g.role_code='partner_admin' AND o.kind='partner' AND o.archived_at IS NULL`
const partnerStaff = `SELECT DISTINCT a.id,p.name,p.organization_id FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id
    JOIN rumo.people p ON p.id=a.person_id WHERE p.organization_id=g.organization_id AND g.role_code='partner_consultant'
    AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
    AND p.archived_at IS NULL AND a.disabled_at IS NULL`

func (api demoAPI) partnerDirectory(w http.ResponseWriter, r *http.Request) {
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, managed AS (`+partnerManagers+`), staff AS (`+partnerStaff+`)
        SELECT COALESCE(jsonb_agg(jsonb_build_object('id',o.id,'name',o.name,'consultants',(
            SELECT COALESCE(jsonb_agg(jsonb_build_object('id',s.id,'name',s.name) ORDER BY s.name,s.id),'[]') FROM staff s WHERE s.organization_id=o.id),
            'clients',(SELECT COALESCE(jsonb_agg(jsonb_build_object('assignment',a.id,'id',c.id,'name',c.name,'whiteLabel',a.white_label,
                'brandRevision',COALESCE((SELECT max(revision) FROM rumo.portfolio_brand_history WHERE assignment_id=a.id),0),
                'seats',(SELECT COALESCE(jsonb_agg(jsonb_build_object('account',s.account_id,'mode',s.access_mode,'revision',s.revision)
                    ORDER BY s.account_id),'[]') FROM rumo.current_portfolio_seats s WHERE s.assignment_id=a.id))
                ORDER BY c.name,c.id),'[]') FROM rumo.portfolio_assignments a JOIN rumo.organizations c ON c.id=a.client_id
                WHERE a.partner_id=o.id AND a.revoked_at IS NULL AND c.archived_at IS NULL)) ORDER BY o.name),'[]')
            FROM rumo.organizations o JOIN managed m ON m.id=o.id HAVING EXISTS(SELECT FROM managed)`, actorID(r)).Scan(&result)
	writeOne(w, 200, result, err)
}

func (api demoAPI) addPartnerClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Partner        pgtype.UUID
		Name, Document string
		WhiteLabel     bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.Partner.Valid || !validReviewText(in.Name, 200) || in.Document != "" && !validReviewText(in.Document, 32) {
		http.Error(w, "Confira a empresa e a identificação da parceira.", 400)
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, managed AS (`+partnerManagers+`), created AS (
        INSERT INTO rumo.organizations(kind,name,document_number) SELECT 'client',$3,NULLIF($4,'') FROM managed WHERE id=$2 RETURNING id),
        linked AS (INSERT INTO rumo.portfolio_assignments(partner_id,client_id,white_label) SELECT $2,id,$5 FROM created RETURNING *),
        logged AS (INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            SELECT partner_id,$1,'portfolio.client_created','portfolio_assignment',id,jsonb_build_object('whiteLabel',white_label) FROM linked)
        SELECT jsonb_build_object('id',client_id,'assignment',id) FROM linked`, actorID(r), in.Partner, in.Name, in.Document, in.WhiteLabel).Scan(&result)
	writeOne(w, 201, result, err)
}

func (api demoAPI) changePartnerAccess(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "assignment")); err != nil {
		http.Error(w, "Vínculo inválido.", 400)
		return
	}
	var in struct {
		Account      pgtype.UUID
		Mode, Reason string
		Revision     int
		WhiteLabel   *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Revision < 0 || !validReviewText(in.Reason, 1000) || (in.WhiteLabel != nil) == in.Account.Valid ||
		in.Account.Valid && in.Mode != "read" && in.Mode != "edit" && in.Mode != "revoked" && in.Mode != "directory" {
		http.Error(w, "Confira a alteração de marca ou a atribuição individual e sua justificativa.", 400)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var partner pgtype.UUID
		var oldBrand bool
		err := tx.QueryRow(ctx, accessSQL+`, managed AS (`+partnerManagers+`)
            SELECT a.partner_id,a.white_label FROM rumo.portfolio_assignments a JOIN managed m ON m.id=a.partner_id
            JOIN rumo.organizations c ON c.id=a.client_id WHERE a.id=$2 AND a.revoked_at IS NULL AND c.archived_at IS NULL FOR UPDATE OF a`, actorID(r), id).Scan(&partner, &oldBrand)
		if err != nil {
			return err
		}
		var oldRevision int
		details := map[string]any{"reason": in.Reason}
		action := "portfolio.brand_changed"
		if in.WhiteLabel != nil {
			err = tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.portfolio_brand_history WHERE assignment_id=$1`, id).Scan(&oldRevision)
			if err != nil {
				return err
			}
			if oldRevision != in.Revision {
				return cycleError("A marca mudou. Atualize a carteira.")
			}
			if oldBrand == *in.WhiteLabel {
				return nil
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.portfolio_brand_history(assignment_id,revision,white_label,actor_id,reason) VALUES($1,$2,$3,$4,$5)`,
				id, oldRevision+1, *in.WhiteLabel, actorID(r), in.Reason)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE rumo.portfolio_assignments SET white_label=$2 WHERE id=$1`, id, *in.WhiteLabel)
			details["previous"], details["current"] = oldBrand, *in.WhiteLabel
		} else {
			var staff bool
			var oldMode string
			err = tx.QueryRow(ctx, `WITH staff AS (`+partnerStaff+`) SELECT EXISTS(SELECT FROM staff WHERE id=$2 AND organization_id=$3),
                COALESCE(s.revision,0),COALESCE(s.access_mode,'revoked') FROM (SELECT 1) x LEFT JOIN rumo.current_portfolio_seats s
                ON s.assignment_id=$1 AND s.account_id=$2`, id, in.Account, partner).Scan(&staff, &oldRevision, &oldMode)
			if err != nil {
				return err
			}
			if !staff {
				return pgx.ErrNoRows
			}
			if oldRevision != in.Revision {
				return cycleError("A atribuição mudou. Atualize a carteira.")
			}
			if oldMode == in.Mode {
				return nil
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.portfolio_seats(assignment_id,account_id,revision,access_mode,actor_id,reason)
                VALUES($1,$2,$3,$4,$5,$6)`, id, in.Account, oldRevision+1, in.Mode, actorID(r), in.Reason)
			details["account"], details["previous"], details["current"] = in.Account, oldMode, in.Mode
			action = "portfolio.seat_changed"
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,$3,'portfolio_assignment',$4,$5)`, partner, actorID(r), action, id, details)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
