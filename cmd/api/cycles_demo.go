//go:build rumo_demo

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func cycleFailure(w http.ResponseWriter, err error) {
	var conflict cycleError
	if errors.As(err, &conflict) {
		http.Error(w, conflict.Error(), http.StatusConflict)
		return
	}
	apiError(w, err)
}

func (api demoAPI) sectors(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var rows json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`)
        SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'name',name) ORDER BY name,id)
            FROM rumo.sectors WHERE organization_id=$2 AND archived_at IS NULL),'[]'::jsonb)
        WHERE EXISTS (SELECT 1 FROM allowed)`, actorID(r), org).Scan(&rows)
	writeOne(w, http.StatusOK, rows, err)
}

func (api demoAPI) cycles(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`
        , allowed AS (
            SELECT g.role_code FROM grants g JOIN rumo.organizations o ON g.organization_id = o.id
            WHERE o.id = $2 AND o.kind = 'client' AND o.archived_at IS NULL
                AND g.role_code IN ('client_admin','client_monitor','cycle_reviewer')
            UNION SELECT 'partner_technical' FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit')
        )
        SELECT COALESCE((SELECT jsonb_agg(to_jsonb(item) ORDER BY item."createdAt" DESC, item.id)
            FROM (
                SELECT c.id, c.name, c.purpose, c.mode,
                    CASE WHEN c.mode='official' AND EXISTS (SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v7journey' AND available) AND EXISTS (SELECT 1 FROM allowed WHERE role_code='client_admin') THEN
                        (SELECT jsonb_build_object('done',j.done,'total',j.total,'next',j.next)
                         FROM rumo.journey_summaries j WHERE j.cycle_id=c.id) END AS journey,
                    CASE WHEN c.mode='official' AND EXISTS(SELECT FROM allowed WHERE role_code='client_admin') THEN
                        (SELECT `+planSummaryJSON+` FROM rumo.plan_summaries ps WHERE ps.cycle_id=c.id) END AS plan,
                    c.test_for_cycle_id AS "testForCycleId" ,
                    CASE WHEN c.status = 'open' AND c.response_deadline_at <= statement_timestamp()
                        THEN 'expired' ELSE c.status END AS status,
                    c.opened_at AS "openedAt", c.closed_at AS "closedAt", c.scheduled_start_at AS "scheduledStart", c.response_deadline_at AS deadline, c.eligible_count AS eligible,
                    (SELECT count(*) FROM rumo_survey.submissions s
                        WHERE s.organization_id = c.organization_id AND s.cycle_id = c.id) AS completed,
                    CASE WHEN EXISTS (SELECT 1 FROM allowed WHERE role_code='client_admin')
                        THEN COALESCE(c.scope_snapshot->'sectors',`+cycleSectorSnapshot+`) ELSE '[]'::jsonb END AS sectors,
                    CASE WHEN EXISTS (SELECT 1 FROM allowed WHERE role_code='client_admin') THEN
                      COALESCE((SELECT jsonb_agg(jsonb_build_object('id',m.account_id,'name',p.name) ORDER BY p.name,p.id)
                        FROM rumo.cycle_monitors m JOIN rumo.accounts a ON a.id=m.account_id
                        JOIN rumo.people p ON p.id=a.person_id WHERE m.cycle_id=c.id AND m.revoked_at IS NULL),'[]'::jsonb)
                      ELSE '[]'::jsonb END AS monitors,
                    CASE WHEN c.status='draft' AND EXISTS (SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v7config' AND available) AND EXISTS (SELECT 1 FROM allowed WHERE role_code='client_admin')
                        THEN c.settings ELSE NULL END AS "draftSettings",
                    c.created_at AS "createdAt"
                FROM rumo.cycles c WHERE c.organization_id = $2
                    AND (EXISTS (SELECT 1 FROM allowed WHERE role_code = 'client_admin') OR
                        (c.mode='official' AND EXISTS(SELECT FROM allowed WHERE role_code='partner_technical')) OR
                        (c.mode='official' AND c.status='closed' AND EXISTS (SELECT 1 FROM allowed WHERE role_code='cycle_reviewer')) OR
                        (c.mode='official' AND c.opened_at IS NOT NULL AND EXISTS (
                            SELECT 1 FROM rumo.cycle_monitors m WHERE m.cycle_id=c.id AND m.account_id=$1 AND m.revoked_at IS NULL)))
            ) item), '[]'::jsonb) WHERE EXISTS (SELECT 1 FROM allowed)
    `, actorID(r), org).Scan(&result)
	writeOne(w, http.StatusOK, result, err)
}

func (api demoAPI) createCycle(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in cyclePreparation
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	questions, err := in.prepare()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	var id string
	err = api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`), selected AS (
        SELECT s.id,x.eligible FROM jsonb_to_recordset($9::jsonb) AS x(id uuid,eligible integer)
        JOIN rumo.sectors s ON s.id=x.id WHERE s.organization_id=$2 AND s.archived_at IS NULL
    ), created AS (
        INSERT INTO rumo.cycles (organization_id,instrument_version_id,name,purpose,eligible_count,response_deadline_at,matrix_size,settings,journey_edition)
        SELECT DISTINCT a.id, v.id, $3::text, $4::text, $5::integer, $6::timestamptz, $7::smallint,
            jsonb_build_object('closingMessage',$8::text,'additionalQuestions',$10::jsonb),`+activeEdition+`
        FROM allowed a CROSS JOIN rumo.instrument_versions v JOIN rumo.instruments i ON i.id=v.instrument_id
        WHERE i.code='copsoq-ii-br-demo' AND v.version='V8.1.12-demo' AND v.published_at IS NOT NULL
            AND (SELECT count(*) FROM selected)=jsonb_array_length($9::jsonb)
        RETURNING id,organization_id
    ), grouped AS (
        INSERT INTO rumo.cycle_sectors (organization_id,cycle_id,sector_id,eligible_count)
        SELECT c.organization_id,c.id,s.id,s.eligible FROM created c CROSS JOIN selected s
    ), logged AS (
        INSERT INTO rumo.cycle_events (organization_id,cycle_id,event_type,actor_id)
        SELECT organization_id,id,'created',$1 FROM created
    ) SELECT id::text FROM created`, actorID(r), org, in.Name, in.Purpose, in.Eligible, in.Deadline, in.MatrixSize, in.ClosingMessage, in.Sectors, questions).Scan(&id)
	writeOne(w, http.StatusCreated, map[string]string{"id": id}, err)
}

func (api demoAPI) configureCycle(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision            int32
		ParticipationTarget *int
		ClearTarget         bool
		ClosingMessage      string
		AdditionalQuestions []string
	}
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	in.ClosingMessage = strings.TrimSpace(in.ClosingMessage)
	if in.ParticipationTarget != nil && (*in.ParticipationTarget < 1 || *in.ParticipationTarget > 100 || in.ClearTarget) {
		http.Error(w, "A meta deve ficar entre 1% e 100%.", 400)
		return
	}
	if in.Revision < 1 || utf8.RuneCountInString(in.ClosingMessage) > 2000 || strings.ContainsRune(in.ClosingMessage, 0) {
		http.Error(w, "Revise a mensagem final e a versão do rascunho.", http.StatusBadRequest)
		return
	}
	questions, err := cycleQuestions(in.AdditionalQuestions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var found, changed bool
	err = api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`), target AS (
        SELECT id,organization_id,status,settings FROM rumo.cycles
        WHERE id=$3 AND organization_id IN (SELECT id FROM allowed) AND mode='official' FOR UPDATE
    ), updated AS (
        UPDATE rumo.cycles c SET settings=(CASE WHEN $8 THEN t.settings-'participationTarget' ELSE t.settings END) || jsonb_strip_nulls(jsonb_build_object('participationTarget',$7::integer)) || jsonb_build_object('revision',$4::int+1,
            'closingMessage',$5::text,'additionalQuestions',$6::jsonb)
        FROM target t WHERE c.id=t.id AND t.status='draft' AND COALESCE((t.settings->>'revision')::int,1)=$4
        RETURNING c.id,c.organization_id
    ), logged AS (
        INSERT INTO rumo.cycle_events (organization_id,cycle_id,event_type,actor_id,details)
        SELECT organization_id,id,'configured',$1,jsonb_build_object('revision',$4::int+1) FROM updated
    ) SELECT EXISTS (SELECT 1 FROM target),EXISTS (SELECT 1 FROM updated)`, actorID(r), org, id, in.Revision, in.ClosingMessage, questions, in.ParticipationTarget, in.ClearTarget).Scan(&found, &changed)
	if err != nil {
		apiError(w, err)
		return
	}
	if !found {
		apiError(w, pgx.ErrNoRows)
		return
	}
	if !changed {
		cycleFailure(w, cycleError("O rascunho mudou ou já saiu da preparação. Atualize o ciclo e confira a configuração."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func cycleRouteID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "cycleID")) != nil {
		http.Error(w, "Identificador de ciclo inválido.", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func (api demoAPI) changeCycle(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	action := chi.URLParam(r, "action")
	var inviteSector pgtype.UUID
	if action == "sector-invite" {
		var input struct{ SectorID pgtype.UUID }
		if !readJSON(w, r, &input) {
			return
		}
		if !input.SectorID.Valid {
			http.Error(w, "Selecione o setor do convite.", http.StatusBadRequest)
			return
		}
		inviteSector = input.SectorID
	}
	var changeTime time.Time
	if action == "schedule" {
		var in struct{ Start time.Time }
		if !readJSON(w, r, &in) {
			return
		}
		changeTime = in.Start
		if !changeTime.After(time.Now()) {
			http.Error(w, "Selecione uma data futura para abertura.", http.StatusBadRequest)
			return
		}
	}
	if action == "extend" {
		var in struct{ Deadline time.Time }
		if !readJSON(w, r, &in) {
			return
		}
		changeTime = in.Deadline
		if !changeTime.After(time.Now()) {
			http.Error(w, "Informe uma nova data futura.", http.StatusBadRequest)
			return
		}
	}
	var result cycleResult
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		c := cycleState{ID: id, Org: org}
		err := tx.QueryRow(ctx, accessSQL+`, allowed AS (`+clientScope+`)
            SELECT c.mode,c.status,c.response_deadline_at,c.response_deadline_at>clock_timestamp()
            FROM rumo.cycles c WHERE c.id=$3 AND c.organization_id IN (SELECT id FROM allowed)
                AND c.response_deadline_at IS NOT NULL AND NOT EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id)
            FOR UPDATE OF c`, actorID(r), org, id).Scan(&c.Mode, &c.Status, &c.Deadline, &c.FutureDeadline)
		if err != nil {
			return err
		}
		result, err = applyCycleAction(ctx, tx, c, actorID(r), action, changeTime, inviteSector)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, result, nil)
}
