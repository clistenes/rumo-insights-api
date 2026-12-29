package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"log"
	"net/mail"
	"strings"
	"time"
)

type noticeWorker struct {
	db      *pgxpool.Pool
	issuer  string
	send    func(context.Context, string, string, string, string) error
	journey func(context.Context) (bool, error)
}
type pendingNotice struct {
	Org                       pgtype.UUID
	Category, Source, Message string
	People                    []pgtype.UUID
}

const scheduledNotices = `WITH day AS (SELECT (statement_timestamp() AT TIME ZONE 'America/Fortaleza')::date AS today),
    terms AS (SELECT DISTINCT ON(organization_id) * FROM rumo.contract_access_changes ORDER BY organization_id,revision DESC),
    changes AS (SELECT t.organization_id,'contract' AS category,t.revision||':'||stage.code AS source,stage.message,ARRAY[]::uuid[] AS people
        FROM terms t JOIN rumo.accounts author ON author.id=t.author_id AND author.identity_issuer=$1 CROSS JOIN day CROSS JOIN LATERAL (VALUES
        ('5',t.state='ended' AND t.export_through-day.today=4,'Restam cinco dias corridos para consultar e exportar o histórico da empresa.'),
        ('1',t.state='ended' AND t.export_through=day.today,'Hoje é o último dia para consultar e exportar o histórico da empresa.'),
        ('arrears5',t.state='arrears' AND day.today=t.effective_on+5,'O acesso da empresa passou para somente leitura.'),
        ('arrears15',t.state='arrears' AND day.today=t.effective_on+15,'O acesso da empresa está restrito aos documentos assinados disponíveis.')) stage(code,due,message)
        WHERE stage.due
    ), measures AS (
        SELECT u.*,day.today,due_date-day.today AS days FROM rumo.current_executions u JOIN rumo.accounts author ON author.id=u.author_id AND author.identity_issuer=$1 CROSS JOIN day
        WHERE status IN ('planned','underway') AND due_date<=day.today+15 AND rumo.contract_access(u.organization_id) IN ('active','warning')
    ), deadlines AS (
        SELECT m.organization_id,CASE days WHEN 15 THEN 'prazo15' WHEN 0 THEN 'prazo0' ELSE 'atraso' END,
            m.measure_id||':'||m.execution_id||':'||m.due_date||':'||
                CASE WHEN days<0 THEN date_trunc('week',m.today::timestamp)::date::text ELSE days::text END,
            CASE days WHEN 15 THEN 'Há uma medida com vencimento em 15 dias.' WHEN 0 THEN 'Há uma medida com vencimento hoje.' ELSE 'Há uma medida com prazo vencido.' END,
            ARRAY(SELECT a.person_id FROM rumo.accounts a WHERE a.id=ANY(m.responsible_ids) AND a.disabled_at IS NULL)
        FROM measures m WHERE days IN (0,15) OR days<0
    ), candidates AS (SELECT * FROM changes UNION ALL SELECT * FROM deadlines UNION ALL
        SELECT t.organization_id,t.category,t.source,t.message,t.people FROM rumo.cycle_notice_targets t
        WHERE (t.category='novociclo' AND EXISTS(SELECT FROM rumo.cycle_requests r JOIN rumo.accounts a ON a.id=r.requested_by
            WHERE r.id::text=t.source AND a.identity_issuer=$1) OR t.category='ciclo90' AND EXISTS(SELECT FROM rumo.current_reevaluations r
            JOIN rumo.accounts a ON a.id=r.actor_id WHERE r.cycle_id::text=split_part(t.source,':',1) AND a.identity_issuer=$1))
            AND (t.organization_id=t.client_id OR EXISTS(SELECT FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE
                    p.organization_id=t.organization_id AND a.identity_issuer=$1)))
    SELECT v.* FROM candidates v WHERE NOT EXISTS(SELECT FROM rumo.notice_events e WHERE
        (e.organization_id,e.category,e.source)=(v.organization_id,v.category,v.source)) ORDER BY v.organization_id,v.source LIMIT 150`

func (api noticeWorker) scheduleNotices(ctx context.Context) error {
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, scheduledNotices, api.issuer)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pendingNotice])
		if err != nil {
			return err
		}
		for _, n := range list {
			if err = enqueueNotice(ctx, tx, n.Org, n.Category, n.Source, n.Message, n.People); err != nil {
				return err
			}
		}
		return nil
	})
}

func (api noticeWorker) deliverNotices(ctx context.Context) (bool, error) {
	work := false
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var org, person pgtype.UUID
		var due time.Time
		// One transaction owns a recipient's due digest. A second worker skips
		// locked rows, and the advisory lock also serializes distinct events.
		err := tx.QueryRow(ctx, `SELECT d.organization_id,d.person_id,d.due_at FROM rumo.notice_deliveries d JOIN rumo.notice_events e ON e.id=d.event_id WHERE e.issuer=$1 AND channel='email'
            AND delivered_at IS NULL AND cancelled_at IS NULL AND due_at<=statement_timestamp() AND retry_at<=statement_timestamp()
            ORDER BY due_at,event_id,person_id LIMIT 1 FOR UPDATE OF d SKIP LOCKED`, api.issuer).Scan(&org, &person, &due)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var locked bool
		if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1::text,48641))`, person.String()).Scan(&locked); err != nil || !locked {
			return err
		}
		type delivery struct {
			ID      pgtype.UUID
			Address string
			Message string
			Allowed bool
		}
		rows, err := tx.Query(ctx, `SELECT d.event_id,COALESCE(p.email,''),e.message,p.archived_at IS NULL AND o.archived_at IS NULL AND COALESCE(pref.email,true)
            AND NOT EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id AND (a.identity_issuer<>e.issuer OR a.disabled_at IS NOT NULL))
            AND (e.category='contract' OR rumo.contract_access(d.organization_id) NOT IN ('signed_only','expired'))
            AND (e.category NOT IN ('ciclo90','novociclo') OR EXISTS(SELECT FROM rumo.cycle_notice_targets t WHERE t.category=e.category AND t.organization_id=d.organization_id AND t.source=e.source
                AND (t.client_id=t.organization_id OR d.person_id=ANY(t.people))))
            AND (p.id=ANY(COALESCE(pref.recipients,'{}'::uuid[])) OR EXISTS(
                SELECT FROM rumo.access_grants g JOIN rumo.accounts a ON a.id=g.account_id WHERE a.person_id=p.id AND a.disabled_at IS NULL
                AND g.organization_id=d.organization_id AND g.role_code='client_admin' AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
                AND (cat.essential OR cardinality(COALESCE(pref.recipients,'{}'::uuid[]))=0))
                OR (e.category IN ('ciclo90','novociclo') AND EXISTS(SELECT FROM rumo.cycle_notice_targets t WHERE t.category=e.category AND t.organization_id=d.organization_id AND t.source=e.source AND d.person_id=ANY(t.people)))
                OR (e.category IN ('prazo0','prazo15','atraso') AND EXISTS(SELECT FROM rumo.current_executions u JOIN rumo.accounts a ON a.id=ANY(u.responsible_ids)
                    WHERE a.person_id=p.id AND a.disabled_at IS NULL AND u.organization_id=d.organization_id AND u.status IN ('planned','underway')
                    AND e.source LIKE u.measure_id::text||':'||u.execution_id::text||':'||u.due_date::text||':%')))
            FROM rumo.notice_deliveries d JOIN rumo.notice_events e ON e.id=d.event_id JOIN rumo.notice_categories cat ON cat.code=e.category
            JOIN rumo.people p ON p.id=d.person_id AND p.organization_id=d.organization_id JOIN rumo.organizations o ON o.id=p.organization_id
            LEFT JOIN rumo.current_notice_preferences pref ON pref.organization_id=d.organization_id AND pref.category=e.category
            WHERE e.issuer=$4 AND d.organization_id=$1 AND d.person_id=$2 AND d.due_at=$3 AND d.channel='email' AND d.delivered_at IS NULL
            AND d.cancelled_at IS NULL AND d.retry_at<=statement_timestamp() ORDER BY d.event_id FOR UPDATE OF d SKIP LOCKED`, org, person, due, api.issuer)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[delivery])
		if err != nil {
			return err
		}
		var sent, skipped []pgtype.UUID
		messages := []string{}
		address := ""
		for _, item := range list {
			parsed, parseErr := mail.ParseAddress(item.Address)
			if !item.Allowed || parseErr != nil || parsed.Address != item.Address || strings.ContainsAny(item.Address, "\r\n") {
				skipped = append(skipped, item.ID)
				continue
			}
			address = item.Address
			sent = append(sent, item.ID)
			messages = append(messages, item.Message)
		}
		if len(skipped) > 0 {
			if _, err = tx.Exec(ctx, `UPDATE rumo.notice_deliveries SET cancelled_at=statement_timestamp() WHERE channel='email' AND person_id=$1 AND event_id=ANY($2::uuid[])`, person, skipped); err != nil {
				return err
			}
		}
		if len(sent) > 0 {
			body := strings.Join(messages, "\n") + "\n\nO recebimento deste aviso não concede acesso ao sistema."
			err = api.send(ctx, address, "Avisos da empresa", body, sent[0].String()+"."+person.String())
			if err != nil {
				_, err = tx.Exec(ctx, `UPDATE rumo.notice_deliveries SET attempts=attempts+1,retry_at=statement_timestamp()+interval '30 seconds'
                    WHERE channel='email' AND person_id=$1 AND event_id=ANY($2::uuid[])`, person, sent)
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE rumo.notice_deliveries SET delivered_at=clock_timestamp(),attempts=attempts+1 WHERE channel='email' AND person_id=$1 AND event_id=ANY($2::uuid[])`, person, sent)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,action,resource_type,resource_id,details)
                VALUES($1,'notification.email_sent','notification',$2,jsonb_build_object('events',$3::int))`, org, sent[0], len(sent))
			if err != nil {
				return err
			}
		}
		work = len(list) > 0
		return nil
	})
	return work, err
}
func (api noticeWorker) runNotices(ctx context.Context) {
	// Urgent delivery must keep running while the scheduler scans deadlines.
	if api.send != nil {
		go api.runDelivery(ctx)
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := api.scheduleNotices(ctx); err != nil && ctx.Err() == nil {
			log.Printf("falha ao preparar avisos (%T)", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (api noticeWorker) runDelivery(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		for i := 0; i < 100 && ctx.Err() == nil; i++ {
			more, err := api.deliverNotices(ctx)
			if err != nil && ctx.Err() == nil {
				log.Printf("falha ao processar avisos (%T)", err)
			}
			var journey bool
			var mailErr error
			if api.journey != nil {
				journey, mailErr = api.journey(ctx)
			}
			if mailErr != nil && ctx.Err() == nil {
				log.Printf("falha ao processar envio da Jornada (%T)", mailErr)
			}
			if (!more && !journey) || err != nil || mailErr != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
