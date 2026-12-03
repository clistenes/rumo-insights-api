//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

func (api demoAPI) notificationSettings(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT jsonb_build_object(
        'people',ARRAY(SELECT jsonb_build_object('id',p.id,'name',p.name,'hasEmail',COALESCE(p.email,'')<>'','account',EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id AND a.disabled_at IS NULL))
            FROM rumo.people p WHERE p.organization_id=$2 AND p.archived_at IS NULL ORDER BY p.name,p.id),
        'rules',ARRAY(SELECT jsonb_build_object('code',c.code,'label',c.label,'essential',c.essential,'cadence',COALESCE(v.cadence,c.default_cadence),
            'internal',COALESCE(v.internal,true),'email',COALESCE(v.email,true),'revision',COALESCE(v.revision,0),'recipients',COALESCE(v.recipients,'{}'::uuid[]))
            FROM rumo.notice_categories c LEFT JOIN rumo.current_notice_preferences v ON v.organization_id=$2 AND v.category=c.code ORDER BY c.essential DESC,c.label))
        WHERE EXISTS(SELECT FROM allowed)`, actorID(r), org).Scan(&result)
	writeOne(w, 200, result, err)
}
func (api demoAPI) saveNoticeSettings(w http.ResponseWriter, r *http.Request) {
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
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var id pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+clientScope+`) FOR UPDATE OF o`, actorID(r), org).Scan(&id); err != nil {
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
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, org, category, revision+1, in.Internal, in.Email, in.Cadence, in.Recipients, actorID(r))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'notification.preferences_saved','organization',$1,jsonb_build_object('category',$3::text,'current',$4::int))`, org, actorID(r), category, revision+1)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func (api demoAPI) noticeInbox(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	api.readNoticeInbox(w, r, org)
}

func (api demoAPI) personalNoticeInbox(w http.ResponseWriter, r *http.Request) {
	var org pgtype.UUID
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT p.organization_id FROM rumo.people p JOIN rumo.accounts a ON a.person_id=p.id
        WHERE a.id=$1 AND EXISTS(SELECT FROM grants g WHERE g.organization_id=p.organization_id)`, actorID(r)).Scan(&org)
	if err != nil {
		apiError(w, err)
		return
	}
	api.readNoticeInbox(w, r, org)
}

func (api demoAPI) readNoticeInbox(w http.ResponseWriter, r *http.Request, org pgtype.UUID) {
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (SELECT FROM grants WHERE organization_id=$2)
        SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.at DESC,v.id),'[]') FROM (
            SELECT e.id,c.label,e.message,e.created_at AS at FROM rumo.notice_deliveries d JOIN rumo.notice_events e ON e.id=d.event_id
            JOIN rumo.notice_categories c ON c.code=e.category JOIN rumo.accounts a ON a.person_id=d.person_id
            WHERE d.organization_id=$2 AND a.id=$1 AND d.channel='internal' AND d.cancelled_at IS NULL AND d.due_at<=statement_timestamp()
            AND (e.category='contract' OR rumo.contract_access($2) NOT IN ('expired','signed_only'))
            AND (e.category NOT IN ('ciclo90','novociclo') OR EXISTS(SELECT FROM rumo.cycle_notice_targets t WHERE t.category=e.category AND t.organization_id=d.organization_id AND t.source=e.source
                AND (t.client_id=t.organization_id OR d.person_id=ANY(t.people))))
            ORDER BY e.created_at DESC,e.id LIMIT 100) v HAVING EXISTS(SELECT FROM allowed)`, actorID(r), org).Scan(&result)
	writeOne(w, 200, result, err)
}

// Extra IDs belong to the designated people for an operational event. A notice
// creates only delivery rows. Account creation and access grants are independent.
func enqueueNotice(ctx context.Context, tx pgx.Tx, org pgtype.UUID, category, source, message string, extra []pgtype.UUID) error {
	_, err := tx.Exec(ctx, `WITH new_event AS (
        INSERT INTO rumo.notice_events(organization_id,category,source,message) VALUES($1,$2,$3,$4)
        ON CONFLICT(organization_id,category,source) DO NOTHING RETURNING id
    ), config AS (
        SELECT COALESCE(v.internal,true) AS internal,COALESCE(v.email,true) AS email,COALESCE(v.cadence,c.default_cadence) AS cadence,
        COALESCE(v.recipients,'{}'::uuid[]) AS recipients,c.essential FROM rumo.notice_categories c
        LEFT JOIN rumo.current_notice_preferences v ON v.category=c.code AND v.organization_id=$1 WHERE c.code=$2
    ), audience AS (
        SELECT p.id,p.email AS address,a.id IS NOT NULL AS account,c.*,EXISTS(SELECT FROM rumo.access_grants g WHERE g.account_id=a.id AND g.organization_id=$1
            AND g.role_code='client_admin' AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())) AS admin
        FROM rumo.people p CROSS JOIN config c LEFT JOIN rumo.accounts a ON a.person_id=p.id AND a.disabled_at IS NULL
        WHERE p.archived_at IS NULL AND p.organization_id=$1
    ) INSERT INTO rumo.notice_deliveries(organization_id,event_id,person_id,channel,due_at)
        SELECT $1,e.id,u.id,ch.name,CASE u.cadence WHEN 'event' THEN statement_timestamp() ELSE
            (date_trunc(CASE u.cadence WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' ELSE 'month' END,statement_timestamp() AT TIME ZONE 'America/Fortaleza')
            + CASE u.cadence WHEN 'daily' THEN interval '1 day' WHEN 'weekly' THEN interval '1 week' ELSE interval '1 month' END) AT TIME ZONE 'America/Fortaleza' END
        FROM new_event e CROSS JOIN audience u CROSS JOIN (VALUES('internal'),('email')) ch(name)
        WHERE (u.id=ANY(u.recipients) OR u.admin AND (u.essential OR cardinality(u.recipients)=0) OR u.id=ANY($5::uuid[]))
        AND ((ch.name='internal' AND u.internal AND u.account) OR (ch.name='email' AND u.address IS NOT NULL AND u.address<>'' AND u.email))`, org, category, source, message, extra)
	return err
}
