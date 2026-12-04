package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type journeyMailDesk struct {
	accountDesk
	enabled bool
}

func (api journeyMailDesk) access(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx, assessmentAccess) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return errRouteWritten
	}
	return api.clientModule(r, org, "v7journey", func(tx pgx.Tx, actor pgtype.UUID) error {
		ac := assessmentAccess{org: org, cycle: cycle, actor: actor}
		if !api.demo {
			if err := authorizeWorkspace(r.Context(), tx, ac, "journey", false, r.Method == http.MethodPost, ""); err != nil {
				return err
			}
		} else {
			var locked pgtype.UUID
			if err := tx.QueryRow(r.Context(), accessSQL+` SELECT id FROM rumo.cycles WHERE id=$3 AND organization_id IN (`+clientScope+`) AND mode='official' FOR UPDATE`, actor, org, cycle).Scan(&locked); err != nil {
				return err
			}
		}
		return fn(tx, ac)
	})
}

type journeyMailInput struct {
	ID         pgtype.UUID
	Activity   string
	Revision   int
	Summary    pgtype.UUID
	Reviewed   bool
	Recipients []pgtype.UUID
}

// A designated member must still hold an active account and Journey grant.
// A named institutional contact can receive the message without gaining a seat.
const journeyRecipients = `SELECT p.id,p.name,p.email
    FROM rumo.people p WHERE p.organization_id=$1 AND p.archived_at IS NULL AND NULLIF(btrim(p.email),'') IS NOT NULL
    AND (NOT EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id) OR EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id AND a.identity_issuer=$4 AND a.disabled_at IS NULL))
    AND ($3='' OR EXISTS(SELECT FROM rumo.journey_assignments j JOIN rumo.accounts a ON a.id=j.account_id
      JOIN rumo.access_grants g ON g.account_id=a.id AND g.organization_id=p.organization_id
      WHERE j.cycle_id=$2 AND j.activity=$3 AND a.person_id=p.id AND a.identity_issuer=$4 AND a.disabled_at IS NULL AND g.revoked_at IS NULL
        AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp()) AND g.role_code IN ('journey_member','client_admin'))
    OR (NOT EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id) AND
      lower(p.email)=lower((SELECT responsible FROM rumo.journey_updates WHERE cycle_id=$2 AND activity=$3 ORDER BY revision DESC LIMIT 1))))`

func (api journeyMailDesk) list(w http.ResponseWriter, r *http.Request) {
	activity := r.URL.Query().Get("activity")
	if len(activity) > 128 {
		http.Error(w, "Identificador de atividade inválido.", 400)
		return
	}
	var view json.RawMessage
	err := api.access(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `WITH contacts AS (`+journeyRecipients+`)
            SELECT jsonb_build_object('emailEnabled',$5::boolean,'contacts',COALESCE((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.name,c.id) FROM contacts c),'[]'),
                'history',COALESCE((SELECT jsonb_agg(to_jsonb(h) ORDER BY h.at DESC,h.id,h.person) FROM (
                    SELECT q.id,d.person_id AS person,p.name,d.state,d.attempts,d.updated_at AS at,q.summary_id AS summary
                    FROM rumo.journey_mail_requests q JOIN rumo.journey_mail_deliveries d ON d.cycle_id=q.cycle_id AND d.request_id=q.id
                    JOIN rumo.people p ON p.id=d.person_id JOIN rumo.accounts a ON a.id=q.actor_id AND a.identity_issuer=$4 WHERE q.cycle_id=$2 AND COALESCE(q.activity,'')=$3
                    ORDER BY d.updated_at DESC,q.id,d.person_id LIMIT 50) h),'[]'))`, ac.org, ac.cycle, activity, api.issuer, api.enabled).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func (api journeyMailDesk) queue(w http.ResponseWriter, r *http.Request) {
	var in journeyMailInput
	if !readLimitedJSON(w, r, &in, 16<<10) {
		return
	}
	if !in.ID.Valid || (in.Activity != "") == in.Summary.Valid || len(in.Activity) > 128 || in.Revision < 0 ||
		in.Summary.Valid && (!in.Reviewed || in.Revision != 0) || len(in.Recipients) == 0 || len(in.Recipients) > 50 {
		http.Error(w, "Confira a atividade ou a versão revisada do resumo e selecione os destinatários.", 400)
		return
	}
	slices.SortFunc(in.Recipients, func(a, b pgtype.UUID) int { return strings.Compare(a.String(), b.String()) })
	for i, v := range in.Recipients {
		if !v.Valid || i > 0 && in.Recipients[i-1] == v {
			http.Error(w, "Destinatários inválidos.", 400)
			return
		}
	}
	ctx := r.Context()
	err := api.access(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		var same bool
		err := tx.QueryRow(ctx, `SELECT actor_id=$3 AND COALESCE(activity,'')=$4 AND activity_revision=$5 AND summary_id IS NOT DISTINCT FROM $6 AND recipients=$7
            FROM rumo.journey_mail_requests WHERE cycle_id=$1 AND id=$2`, ac.cycle, in.ID, ac.actor, in.Activity, in.Revision, in.Summary, in.Recipients).Scan(&same)
		if err == nil {
			if !same {
				return cycleError("O identificador já corresponde a outro envio.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if in.Summary.Valid {
			var found bool
			if err = tx.QueryRow(ctx, `SELECT true FROM rumo.program_summaries WHERE cycle_id=$1 AND id=$2`, ac.cycle, in.Summary).Scan(&found); err != nil {
				return err
			}
		} else {
			_, _, rev, err := journeyMailActivity(ctx, tx, ac.cycle, in.Activity)
			if err != nil {
				return err
			}
			if rev != in.Revision {
				return cycleError("A atividade mudou. Confira o andamento antes do envio.")
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.journey_mail_requests(cycle_id,id,organization_id,actor_id,activity,activity_revision,summary_id,recipients)
            VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7,$8)`, ac.cycle, in.ID, ac.org, ac.actor, in.Activity, in.Revision, in.Summary, in.Recipients)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `WITH selected AS (`+journeyRecipients+`) INSERT INTO rumo.journey_mail_deliveries(cycle_id,request_id,person_id,address)
            SELECT $2,$5,id,email FROM selected WHERE id=ANY($6) RETURNING address`, ac.org, ac.cycle, in.Activity, api.issuer, in.ID, in.Recipients)
		if err != nil {
			return err
		}
		addresses, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(addresses) != len(in.Recipients) {
			return pgx.ErrNoRows
		}
		for _, addr := range addresses {
			if !journeyAddress(addr) {
				return cycleError("Confira o e-mail no cadastro da pessoa.")
			}
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.mail_queued", map[string]any{"request": in.ID.String(), "recipients": len(addresses)})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func journeyMailActivity(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, activity string) (string, string, int, error) {
	var name, due string
	var revision int
	err := tx.QueryRow(ctx, `SELECT a->>'name',COALESCE(to_char(u.due_date,'DD/MM/YYYY'),''),COALESCE(u.revision,0)
        FROM rumo.journeys j CROSS JOIN LATERAL jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) s
        CROSS JOIN LATERAL jsonb_array_elements(s->'activities') a LEFT JOIN LATERAL
        (SELECT revision,due_date,status FROM rumo.journey_updates WHERE cycle_id=j.cycle_id AND activity=$2 ORDER BY revision DESC LIMIT 1) u ON true
        WHERE j.cycle_id=$1 AND a->>'id'=$2 AND COALESCE(u.status,'pending') IN ('pending','underway')`, cycle, activity).Scan(&name, &due, &revision)
	return name, due, revision, err
}
func journeyAddress(raw string) bool {
	a, err := mail.ParseAddress(raw)
	return err == nil && a.Address == raw && !strings.ContainsAny(raw, "\r\n")
}

type journeyMailWorker struct {
	db               *pgxpool.Pool
	issuer, frontend string
	send             func(context.Context, string, string, string, string, []byte) error
}

func (api journeyMailWorker) deliver(ctx context.Context) (bool, error) {
	var worked bool
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var org, cycle, id, person, actor, summary pgtype.UUID
		var activity, address, cycleName string
		var revision int
		// Claim the company as well as the cycle before sending. An administrative
		// write may hold the company while waiting for the cycle; the audit insert
		// needs a key-share lock on that same company after SMTP has accepted.
		err := tx.QueryRow(ctx, `SELECT q.organization_id,q.cycle_id,q.id,q.actor_id,q.summary_id,COALESCE(q.activity,''),q.activity_revision,d.person_id,d.address,c.name
            FROM rumo.journey_mail_deliveries d JOIN rumo.journey_mail_requests q ON q.id=d.request_id AND q.cycle_id=d.cycle_id JOIN rumo.cycles c ON c.id=q.cycle_id
            JOIN rumo.organizations o ON o.id=q.organization_id
            JOIN rumo.accounts source ON source.id=q.actor_id AND source.identity_issuer=$1
            WHERE d.state='queued' AND d.retry_at<=statement_timestamp() ORDER BY d.retry_at,d.request_id,d.person_id
            LIMIT 1 FOR SHARE OF o SKIP LOCKED FOR UPDATE OF d,c SKIP LOCKED`, api.issuer).
			Scan(&org, &cycle, &id, &actor, &summary, &activity, &revision, &person, &address, &cycleName)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var allowed bool
		err = tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`) AND rumo.contract_access($2) IN ('active','warning')
            AND EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v7journey' AND available)
            AND ($3 OR EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v8dashboard' AND available))`, actor, org, api.issuer == "rumo-local-demo").Scan(&allowed)
		if err != nil {
			return err
		}
		var selected bool
		if err = tx.QueryRow(ctx, `WITH selected AS (`+journeyRecipients+`) SELECT EXISTS(SELECT FROM selected WHERE id=$5 AND email=$6)`, org, cycle, activity, api.issuer, person, address).Scan(&selected); err != nil {
			return err
		}
		state := "cancelled"
		if allowed && selected && journeyAddress(address) {
			var pdf []byte
			var title, body string
			if summary.Valid {
				err = tx.QueryRow(ctx, `SELECT pdf FROM rumo.program_summaries WHERE cycle_id=$1 AND id=$2`, cycle, summary).Scan(&pdf)
				if err != nil {
					return err
				}
				title = "Resumo revisado do programa"
				body = "O resumo do ciclo " + cycleName + " foi revisado pela administração da empresa. O PDF desta versão está em anexo."
			} else {
				name, due, rev, err := journeyMailActivity(ctx, tx, cycle, activity)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				if err == nil && rev == revision {
					title = "Designação de atividade da Jornada"
					body = fmt.Sprintf("Atividade · %s\nCiclo · %s", name, cycleName)
					if due != "" {
						body += "\nPrazo · " + due
					}
					link := strings.TrimRight(api.frontend, "/") + "/#"
					if api.issuer != "rumo-local-demo" {
						link += "empresa/" + org.String() + "/"
					}
					body += "\n" + link + "jornada/" + cycle.String() + "/" + url.PathEscape(activity) + "\nO recebimento deste aviso não concede acesso ao sistema."
				}
			}
			if title != "" {
				messageID := id.String() + "." + person.String()
				err = api.send(ctx, address, title, body, messageID, pdf)
				if err == nil {
					state = "delivered"
				} else {
					state = "queued"
				}
			}
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.journey_mail_deliveries SET state=$4,attempts=attempts+CASE WHEN $4='cancelled' THEN 0 ELSE 1 END,
            updated_at=clock_timestamp(),retry_at=clock_timestamp()+interval '1 minute' WHERE cycle_id=$1 AND request_id=$2 AND person_id=$3`, cycle, id, person, state)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,action,resource_type,resource_id,details)
           VALUES($1,'journey.mail_delivery','journey_mail',$2,jsonb_build_object('cycle',$3::uuid,'recipient',$4::uuid,'state',$5::text))`, org, id, cycle, person, state)
		worked = true
		return err
	})
	return worked, err
}

func journeyMessageBody(w io.Writer, body string, pdf []byte) error {
	if len(pdf) == 0 {
		_, err := fmt.Fprintf(w, "Content-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", body)
		return err
	}
	parts := multipart.NewWriter(w)
	if _, err := fmt.Fprintf(w, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", parts.Boundary()); err != nil {
		return err
	}
	part, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=UTF-8"}, "Content-Transfer-Encoding": {"base64"}})
	if err != nil {
		return err
	}
	if err = writeMailBase64(part, []byte(body)); err != nil {
		return err
	}
	file, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/pdf"}, "Content-Disposition": {`attachment; filename="resumo-do-programa.pdf"`}, "Content-Transfer-Encoding": {"base64"}})
	if err != nil {
		return err
	}
	if err = writeMailBase64(file, pdf); err != nil {
		return err
	}
	return parts.Close()
}

func writeMailBase64(w io.Writer, data []byte) error {
	var line [76]byte
	for len(data) > 0 {
		n := min(57, len(data))
		base64.StdEncoding.Encode(line[:], data[:n])
		if _, err := w.Write(line[:base64.StdEncoding.EncodedLen(n)]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\r\n"); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (m *enrollmentMailer) sendJourney(ctx context.Context, to, title, body, id string, pdf []byte) error {
	return m.sendMessage(ctx, to, title, id, func(w io.Writer) error { return journeyMessageBody(w, body, pdf) })
}
