package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Extra IDs belong to the designated people for an operational event. A notice
// creates only delivery rows. Account creation and access grants are independent.
func enqueueNotice(ctx context.Context, tx pgx.Tx, org pgtype.UUID, category, source, message string, extra []pgtype.UUID) error {
	_, err := tx.Exec(ctx, `WITH new_event AS (
        INSERT INTO rumo.notice_events(organization_id,category,source,message) VALUES($1,$2,$3,$4)
        ON CONFLICT(organization_id,category,source) DO NOTHING RETURNING id,issuer
    ), config AS (
        SELECT COALESCE(v.internal,true) AS internal,COALESCE(v.email,true) AS email,COALESCE(v.cadence,c.default_cadence) AS cadence,
        COALESCE(v.recipients,'{}'::uuid[]) AS recipients,c.essential FROM rumo.notice_categories c
        LEFT JOIN rumo.current_notice_preferences v ON v.category=c.code AND v.organization_id=$1 WHERE c.code=$2
    ), audience AS (
        SELECT p.id,p.email AS address,a.id IS NOT NULL AS account,c.*,EXISTS(SELECT FROM rumo.access_grants g WHERE g.account_id=a.id AND g.organization_id=$1
            AND g.role_code='client_admin' AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())) AS admin
        FROM rumo.people p CROSS JOIN config c CROSS JOIN new_event event LEFT JOIN rumo.accounts a ON a.person_id=p.id AND a.disabled_at IS NULL AND a.identity_issuer=event.issuer
        WHERE p.archived_at IS NULL AND p.organization_id=$1 AND (a.id IS NOT NULL OR NOT EXISTS(SELECT FROM rumo.accounts foreign_account WHERE foreign_account.person_id=p.id))
    ) INSERT INTO rumo.notice_deliveries(organization_id,event_id,person_id,channel,due_at)
        SELECT $1,e.id,u.id,ch.name,CASE u.cadence WHEN 'event' THEN statement_timestamp() ELSE
            (date_trunc(CASE u.cadence WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' ELSE 'month' END,statement_timestamp() AT TIME ZONE 'America/Fortaleza')
            + CASE u.cadence WHEN 'daily' THEN interval '1 day' WHEN 'weekly' THEN interval '1 week' ELSE interval '1 month' END) AT TIME ZONE 'America/Fortaleza' END
        FROM new_event e CROSS JOIN audience u CROSS JOIN (VALUES('internal'),('email')) ch(name)
        WHERE (u.id=ANY(u.recipients) OR u.admin AND (u.essential OR cardinality(u.recipients)=0) OR u.id=ANY($5::uuid[]))
        AND ((ch.name='internal' AND u.internal AND u.account) OR (ch.name='email' AND u.address IS NOT NULL AND u.address<>'' AND u.email))`, org, category, source, message, extra)
	return err
}
