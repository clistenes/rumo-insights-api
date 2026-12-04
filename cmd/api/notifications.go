package main

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api accountDesk) notificationSettings(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.clientModule(r, org, "notif", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT jsonb_build_object(
        'people',ARRAY(SELECT jsonb_build_object('id',p.id,'name',p.name,'hasEmail',COALESCE(p.email,'')<>'','account',EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id AND a.disabled_at IS NULL AND a.identity_issuer=$3))
            FROM rumo.people p WHERE p.organization_id=$2 AND p.archived_at IS NULL ORDER BY p.name,p.id),
        'rules',ARRAY(SELECT jsonb_build_object('code',c.code,'label',c.label,'essential',c.essential,'cadence',COALESCE(v.cadence,c.default_cadence),
            'internal',COALESCE(v.internal,true),'email',COALESCE(v.email,true),'revision',COALESCE(v.revision,0),'recipients',COALESCE(v.recipients,'{}'::uuid[]))
            FROM rumo.notice_categories c LEFT JOIN rumo.current_notice_preferences v ON v.organization_id=$2 AND v.category=c.code ORDER BY c.essential DESC,c.label))
        WHERE EXISTS(SELECT FROM allowed)`, actor, org, api.issuer).Scan(&result)
	})
	writeOne(w, 200, result, err)
}
func (api accountDesk) saveNoticeSettings(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	category := chi.URLParam(r, "category")
	var in struct {
		Revision        int
		Internal, Email bool
		Cadence         string
		Recipients      []pgtype.UUID
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	if in.Revision < 0 || (in.Cadence != "event" && in.Cadence != "daily" && in.Cadence != "weekly" && in.Cadence != "monthly") {
		http.Error(w, "Confira a frequência desejada.", 400)
		return
	}
	if in.Recipients == nil {
		in.Recipients = []pgtype.UUID{}
	}
	ctx := r.Context()
	err := api.clientModule(r, org, "notif", func(tx pgx.Tx, actor pgtype.UUID) error {
		var id pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+clientScope+`) FOR UPDATE OF o`, actor, org).Scan(&id); err != nil {
			return err
		}
		var essential bool
		var revision, valid int
		err := tx.QueryRow(ctx, `SELECT c.essential,COALESCE((SELECT max(revision) FROM rumo.notice_preferences WHERE organization_id=$1 AND category=$2),0),
            (SELECT count(*) FROM rumo.people p WHERE p.organization_id=$1 AND p.id=ANY($3::uuid[]) AND p.archived_at IS NULL)
            FROM rumo.notice_categories c WHERE c.code=$2`, org, category, in.Recipients).Scan(&essential, &revision, &valid)
		if err != nil {
			return err
		}
		if valid != len(in.Recipients) {
			return pgx.ErrNoRows
		}
		if revision != in.Revision {
			return cycleError("As preferências mudaram. Consulte a revisão atual.")
		}
		if essential && (!in.Internal || in.Cadence != "event") {
			return cycleError("O aviso prioritário interno deve ser entregue conforme o evento.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.notice_preferences(organization_id,category,revision,internal,email,cadence,recipients,actor_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, org, category, revision+1, in.Internal, in.Email, in.Cadence, in.Recipients, actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'notification.preferences_saved','organization',$1,jsonb_build_object('category',$3::text,'current',$4::int))`, org, actor, category, revision+1)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func (api accountDesk) noticeInbox(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	api.readNoticeInbox(w, r, org)
}

func (api accountDesk) personalNoticeInbox(w http.ResponseWriter, r *http.Request) {
	api.readNoticeInbox(w, r, pgtype.UUID{})
}

func (api accountDesk) readNoticeInbox(w http.ResponseWriter, r *http.Request, org pgtype.UUID) {
	var result json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		if !org.Valid {
			if err := tx.QueryRow(r.Context(), `SELECT p.organization_id FROM rumo.people p JOIN rumo.accounts a ON a.person_id=p.id WHERE a.id=$1`, actor).Scan(&org); err != nil {
				return err
			}
		}
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (SELECT FROM grants WHERE organization_id=$2)
        SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.at DESC,v.id),'[]') FROM (
            SELECT e.id,c.label,e.message,e.created_at AS at FROM rumo.notice_deliveries d JOIN rumo.notice_events e ON e.id=d.event_id
            JOIN rumo.notice_categories c ON c.code=e.category JOIN rumo.accounts a ON a.person_id=d.person_id
            WHERE e.issuer=$3 AND d.organization_id=$2 AND a.id=$1 AND d.channel='internal' AND d.cancelled_at IS NULL AND d.due_at<=statement_timestamp()
            AND (e.category='contract' OR rumo.contract_access($2) NOT IN ('expired','signed_only'))
            AND (e.category NOT IN ('ciclo90','novociclo') OR EXISTS(SELECT FROM rumo.cycle_notice_targets t WHERE t.category=e.category AND t.organization_id=d.organization_id AND t.source=e.source
                AND (t.client_id=t.organization_id OR d.person_id=ANY(t.people))))
            ORDER BY e.created_at DESC,e.id LIMIT 100) v HAVING EXISTS(SELECT FROM allowed)`, actor, org, api.issuer).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) noticeRoutes(r chi.Router) {
	r.Get("/organizations/{id}/notifications", api.notificationSettings)
	r.Post("/organizations/{id}/notifications/{category}", api.saveNoticeSettings)
	r.Get("/organizations/{id}/notifications/inbox", api.noticeInbox)
	r.Get("/me/notifications/inbox", api.personalNoticeInbox)
}
