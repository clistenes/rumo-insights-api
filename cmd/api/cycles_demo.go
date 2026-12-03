//go:build rumo_demo

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type cycleError string

func (e cycleError) Error() string { return string(e) }

func cycleFailure(w http.ResponseWriter, err error) {
	var conflict cycleError
	if errors.As(err, &conflict) {
		http.Error(w, conflict.Error(), http.StatusConflict)
		return
	}
	apiError(w, err)
}

type sectorPopulation struct {
	ID       pgtype.UUID `json:"id"`
	Eligible int32       `json:"eligible"`
}

func validPopulation(sectors []sectorPopulation, eligible int32) bool {
	var total int64
	seen := map[pgtype.UUID]bool{}
	for _, sector := range sectors {
		if !sector.ID.Valid || seen[sector.ID] || sector.Eligible < 1 {
			return false
		}
		seen[sector.ID] = true
		total += int64(sector.Eligible)
	}
	return len(sectors) == 0 || total == int64(eligible)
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

// c is the cycle being prepared or displayed. A running cycle always uses its frozen copy.
const cycleSectorSnapshot = `(SELECT COALESCE(jsonb_agg(jsonb_build_object(
    'id',s.id,'name',s.name,'eligible',cs.eligible_count) ORDER BY s.name,s.id),'[]'::jsonb)
    FROM rumo.cycle_sectors cs JOIN rumo.sectors s ON s.id=cs.sector_id
    WHERE cs.organization_id=c.organization_id AND cs.cycle_id=c.id)`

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
	var in struct {
		Name                string
		Purpose             string
		Eligible            int32
		Deadline            time.Time
		MatrixSize          int
		ClosingMessage      string
		Sectors             []sectorPopulation
		AdditionalQuestions []string
	}
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	in.Name, in.Purpose, in.ClosingMessage = strings.TrimSpace(in.Name), strings.TrimSpace(in.Purpose), strings.TrimSpace(in.ClosingMessage)
	if strings.ContainsRune(in.Name+in.Purpose+in.ClosingMessage, 0) || in.Name == "" || utf8.RuneCountInString(in.Name) > 200 || in.Purpose == "" || utf8.RuneCountInString(in.Purpose) > 1000 ||
		in.Eligible < 1 || !in.Deadline.After(time.Now()) || (in.MatrixSize != 4 && in.MatrixSize != 5) || utf8.RuneCountInString(in.ClosingMessage) > 2000 {
		http.Error(w, "Revise o nome, a finalidade, a população, a matriz, a mensagem e o prazo futuro do ciclo.", http.StatusBadRequest)
		return
	}
	if !validPopulation(in.Sectors, in.Eligible) {
		http.Error(w, "Informe a população de cada setor e confira o total de elegíveis.", http.StatusBadRequest)
		return
	}
	if in.Sectors == nil {
		in.Sectors = []sectorPopulation{}
	}
	questions, err := cycleQuestions(in.AdditionalQuestions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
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

func cycleQuestions(labels []string) ([]openQuestion, error) {
	questions := make([]openQuestion, 0, len(labels))
	for i, text := range labels {
		text = strings.TrimSpace(text)
		if text == "" || utf8.RuneCountInString(text) > 500 || strings.ContainsRune(text, 0) {
			return nil, errors.New("Revise o texto das perguntas complementares (até 500 caracteres cada).")
		}
		questions = append(questions, openQuestion{ID: "extra-" + strconv.Itoa(i+1), Text: text})
	}
	return questions, nil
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

type cycleState struct {
	ID             pgtype.UUID
	Org            pgtype.UUID
	Mode           string
	Status         string
	Deadline       time.Time
	FutureDeadline bool
}

type cycleResult struct {
	ID    string `json:"id"`
	Token string `json:"token,omitempty"`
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
                AND c.response_deadline_at IS NOT NULL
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

func applyCycleAction(ctx context.Context, tx pgx.Tx, c cycleState, actor pgtype.UUID, action string, changeTime time.Time, inviteSector pgtype.UUID) (cycleResult, error) {
	result := cycleResult{ID: c.ID.String()}
	var err error
	details := map[string]any{}
	switch action {
	case "schedule":
		startsAt := changeTime
		details["scheduledStart"] = startsAt
		if c.Mode != "official" || c.Status != "draft" || !startsAt.Before(c.Deadline) {
			return result, cycleError("Agende um ciclo em preparação para antes do prazo final.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET scheduled_start_at=$2,status='scheduled' WHERE id=$1`, c.ID, startsAt)
		if err == nil {
			result.Token, err = issueInvite(ctx, tx, c, inviteSector)
		}
	case "cancel-schedule":
		if c.Status != "scheduled" {
			return result, cycleError("O ciclo já saiu do agendamento.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET scheduled_start_at=NULL,status='draft' WHERE id=$1`, c.ID)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE rumo_survey.invites SET revoked_at=clock_timestamp()
                WHERE cycle_id=$1 AND revoked_at IS NULL`, c.ID)
		}
	case "open", "test":
		if c.Mode != "official" || c.Status != "draft" || !c.FutureDeadline {
			return result, cycleError("A abertura exige um ciclo em preparação com prazo futuro.")
		}
		if err = closeLinkedTest(ctx, tx, c, actor); err != nil {
			return result, err
		}
		if action == "test" {
			var testID pgtype.UUID
			err = tx.QueryRow(ctx, `INSERT INTO rumo.cycles (organization_id,instrument_version_id,name,purpose,
                eligible_count,response_deadline_at,matrix_size,settings,mode,test_for_cycle_id,journey_edition)
                SELECT organization_id,instrument_version_id,name,purpose,eligible_count,response_deadline_at,
                    matrix_size,settings,'test',id,journey_edition FROM rumo.cycles WHERE id=$1 RETURNING id`, c.ID).Scan(&testID)
			if err != nil {
				return result, err
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_sectors (organization_id,cycle_id,sector_id,eligible_count)
                SELECT organization_id,$2,sector_id,eligible_count FROM rumo.cycle_sectors
                WHERE organization_id=$3 AND cycle_id=$1`, c.ID, testID, c.Org)
			if err != nil {
				return result, err
			}
			c.ID = testID
			result.ID = testID.String()
		}
		err = freezeCycle(ctx, tx, c.ID)
		if err == nil {
			result.Token, err = issueInvite(ctx, tx, c, inviteSector)
		}
	case "revoke-invites":
		if c.Status == "draft" || c.Status == "closed" {
			return result, cycleError("O ciclo não está recebendo convites.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo_survey.invites SET revoked_at=clock_timestamp()
            WHERE organization_id=$1 AND cycle_id=$2 AND revoked_at IS NULL`, c.Org, c.ID)
	case "rotate-invite", "sector-invite":
		if (c.Status != "open" && c.Status != "scheduled") || !c.FutureDeadline {
			return result, cycleError("Abra ou retome a coleta para gerar um convite.")
		}
		result.Token, err = issueInvite(ctx, tx, c, inviteSector)
	case "suspend":
		if c.Status != "open" || !c.FutureDeadline {
			return result, cycleError("A suspensão exige uma coleta aberta e dentro do prazo.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET status='suspended' WHERE id=$1`, c.ID)
	case "resume":
		if c.Status != "suspended" || !c.FutureDeadline {
			return result, cycleError("A retomada exige uma coleta suspensa com prazo futuro.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET status='open' WHERE id=$1`, c.ID)
	case "extend":
		deadline := changeTime
		details["previousDeadline"] = c.Deadline
		details["deadline"] = deadline
		if c.Status == "closed" || !deadline.After(c.Deadline) {
			return result, cycleError("O novo prazo deve ser posterior ao atual e o ciclo deve estar em andamento ou em preparação.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET response_deadline_at=$2 WHERE id=$1`, c.ID, deadline)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE rumo_survey.invites SET expires_at=$2 WHERE cycle_id=$1 AND revoked_at IS NULL`, c.ID, deadline)
		}
	case "close":
		if c.Status == "closed" && c.Mode == "official" {
			_, err = ensureAssessment(ctx, tx, c.ID)
			if err == nil {
				err = enqueueNotice(ctx, tx, c.Org, "coleta", c.ID.String(), "Uma coleta oficial da empresa foi encerrada.", nil)
			}
			return result, err
		}
		if c.Status != "open" && c.Status != "suspended" {
			return result, cycleError("Somente uma coleta iniciada pode ser encerrada.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET status='closed',closed_at=clock_timestamp() WHERE id=$1`, c.ID)
		if err == nil && c.Mode == "official" {
			_, err = ensureAssessment(ctx, tx, c.ID)
			if err == nil {
				err = enqueueNotice(ctx, tx, c.Org, "coleta", c.ID.String(), "Uma coleta oficial da empresa foi encerrada.", nil)
			}
		}
	default:
		return result, pgx.ErrNoRows
	}
	if err != nil {
		return result, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_events (organization_id,cycle_id,event_type,actor_id,details,occurred_at)
        VALUES ($1,$2,$3,$4,$5,clock_timestamp())`, c.Org, c.ID, action, actor, details)
	return result, err
}

func freezeCycle(ctx context.Context, tx pgx.Tx, id pgtype.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT o.id FROM rumo.organizations o JOIN rumo.cycles c ON c.organization_id=o.id WHERE c.id=$1 FOR UPDATE OF o`, id); err != nil {
		return err
	}
	var valid bool
	err := tx.QueryRow(ctx, `WITH selected AS (
        SELECT c.organization_id,c.settings->'scope'->>'kind' AS kind,
          ARRAY(SELECT jsonb_array_elements_text(c.settings->'scope'->'ids')::uuid) AS ids
        FROM rumo.cycles c WHERE id=$1
    ), sources AS (
        SELECT s.* FROM rumo.structure_catalog s JOIN selected x ON x.organization_id=s.organization_id
        WHERE s.id=ANY(x.ids) AND NOT s.archived AND ((s.kind='unit' AND x.kind='units') OR (s.kind='group' AND x.kind='groups'))
    ) SELECT NOT EXISTS(SELECT FROM rumo.cycle_sectors cs JOIN rumo.sectors s ON s.id=cs.sector_id WHERE cs.cycle_id=$1 AND s.archived_at IS NOT NULL) AND
        (COALESCE(x.kind,'company') NOT IN ('units','groups') OR ((SELECT count(*) FROM sources)=cardinality(x.ids)
        AND ARRAY(SELECT s.id FROM rumo.sectors s WHERE s.organization_id=x.organization_id AND s.archived_at IS NULL AND EXISTS(SELECT FROM sources src
            WHERE src.kind='unit' AND s.unit_id=src.id OR src.kind='group' AND s.id=ANY(src.sectors)) ORDER BY s.id)
        = ARRAY(SELECT sector_id FROM rumo.cycle_sectors WHERE cycle_id=$1 ORDER BY sector_id))) FROM selected x`, id).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return cycleError("A estrutura da abrangência mudou. Revise os setores do rascunho.")
	}
	if err = reserveCycleCapacity(ctx, tx, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rumo.cycles c SET status='open',opened_at=clock_timestamp(),
            scope_snapshot=jsonb_build_object('instrument',v.definition || jsonb_build_object(
                    'adicionais',COALESCE(c.settings->'additionalQuestions','[]'::jsonb)),
                'closingMessage',c.settings->>'closingMessage','version',v.version,
                'selection',c.settings->'scope','structure',rumo.cycle_structure(c.id),'matrixSize',c.matrix_size,'eligible',c.eligible_count,'sectors',`+cycleSectorSnapshot+`,'method','V8.1.12-demo')
            FROM rumo.instrument_versions v WHERE c.id=$1 AND v.id=c.instrument_version_id`, id)
	return err
}

func closeLinkedTest(ctx context.Context, tx pgx.Tx, c cycleState, actor pgtype.UUID) error {
	_, err := tx.Exec(ctx, `WITH closed AS (
        UPDATE rumo.cycles SET status='closed',closed_at=clock_timestamp()
        WHERE test_for_cycle_id=$1 AND status IN ('open','suspended')
        RETURNING id,organization_id
    ) INSERT INTO rumo.cycle_events (organization_id,cycle_id,event_type,actor_id)
        SELECT organization_id,id,'test-ended',$2 FROM closed`, c.ID, actor)
	return err
}

func issueInvite(ctx context.Context, tx pgx.Tx, c cycleState, sector pgtype.UUID) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw[:])
	_, err := tx.Exec(ctx, `UPDATE rumo_survey.invites SET revoked_at=clock_timestamp()
        WHERE organization_id=$1 AND cycle_id=$2 AND sector_id IS NOT DISTINCT FROM $3::uuid AND revoked_at IS NULL`, c.Org, c.ID, sector)
	if err != nil {
		return "", err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO rumo_survey.invites (organization_id,cycle_id,token_digest,expires_at,sector_id)
        SELECT $1,$2,$3,$4,$5::uuid WHERE $5::uuid IS NULL OR EXISTS (
            SELECT 1 FROM rumo.cycle_sectors WHERE organization_id=$1 AND cycle_id=$2 AND sector_id=$5
        )`, c.Org, c.ID, digest[:], c.Deadline, sector)
	if err == nil && tag.RowsAffected() != 1 {
		return "", pgx.ErrNoRows
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), err
}
