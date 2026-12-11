package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"time"
)

// c is the cycle being prepared or displayed. A running cycle always uses its frozen copy.
const cycleSectorSnapshot = `(SELECT COALESCE(jsonb_agg(jsonb_build_object(
    'id',s.id,'name',s.name,'eligible',cs.eligible_count) ORDER BY s.name,s.id),'[]'::jsonb)
    FROM rumo.cycle_sectors cs JOIN rumo.sectors s ON s.id=cs.sector_id
    WHERE cs.organization_id=c.organization_id AND cs.cycle_id=c.id)`

type cycleState struct {
	ID             pgtype.UUID
	Org            pgtype.UUID
	Mode           string
	Status         string
	Deadline       time.Time
	FutureDeadline bool
	Native         bool
	InviteBytes    []byte
}

type cycleResult struct {
	ID    string `json:"id"`
	Token string `json:"token,omitempty"`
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
		err = freezeCycle(ctx, tx, c.ID, c.Native)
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

func freezeCycle(ctx context.Context, tx pgx.Tx, id pgtype.UUID, native bool) error {
	if _, err := tx.Exec(ctx, `SELECT o.id FROM rumo.organizations o JOIN rumo.cycles c ON c.organization_id=o.id WHERE c.id=$1 FOR UPDATE OF o`, id); err != nil {
		return err
	}
	var valid, beforeDeadline bool
	var openedAt time.Time
	// Decide the opening time only after acquiring the organization lock used for capacity.
	err := tx.QueryRow(ctx, `WITH selected AS (
        SELECT c.organization_id,c.response_deadline_at,c.settings->'scope'->>'kind' AS kind,
          ARRAY(SELECT jsonb_array_elements_text(c.settings->'scope'->'ids')::uuid) AS ids
        FROM rumo.cycles c WHERE id=$1
    ), sources AS (
        SELECT s.* FROM rumo.structure_catalog s JOIN selected x ON x.organization_id=s.organization_id
        WHERE s.id=ANY(x.ids) AND NOT s.archived AND ((s.kind='unit' AND x.kind='units') OR (s.kind='group' AND x.kind='groups'))
    ) SELECT NOT EXISTS(SELECT FROM rumo.cycle_sectors cs JOIN rumo.sectors s ON s.id=cs.sector_id WHERE cs.cycle_id=$1 AND s.archived_at IS NOT NULL) AND
        (COALESCE(x.kind,'company') NOT IN ('units','groups') OR ((SELECT count(*) FROM sources)=cardinality(x.ids)
        AND ARRAY(SELECT s.id FROM rumo.sectors s WHERE s.organization_id=x.organization_id AND s.archived_at IS NULL AND EXISTS(SELECT FROM sources src
            WHERE src.kind='unit' AND s.unit_id=src.id OR src.kind='group' AND s.id=ANY(src.sectors)) ORDER BY s.id)
        = ARRAY(SELECT sector_id FROM rumo.cycle_sectors WHERE cycle_id=$1 ORDER BY sector_id))),
        COALESCE(statement_timestamp() < x.response_deadline_at,false),statement_timestamp()
        FROM selected x`, id).Scan(&valid, &beforeDeadline, &openedAt)
	if err != nil {
		return err
	}
	if !beforeDeadline {
		return cycleError("Prorrogue o prazo antes de abrir a coleta.")
	}
	if !valid {
		return cycleError("A estrutura da abrangência mudou. Revise os setores do rascunho.")
	}
	if err = reserveCycleCapacity(ctx, tx, id, native); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rumo.cycles c SET status='open',opened_at=$3,
            scope_snapshot=jsonb_build_object('instrument',v.definition || jsonb_build_object(
                    'adicionais',COALESCE(c.settings->'additionalQuestions','[]'::jsonb)),
                'closingMessage',c.settings->>'closingMessage','version',v.version,
                'selection',c.settings->'scope','structure',rumo.cycle_structure(c.id),'matrixSize',c.matrix_size,'eligible',c.eligible_count,'sectors',`+cycleSectorSnapshot+`,'method',CASE WHEN $2 THEN v.version ELSE 'V8.1.12-demo' END)
            FROM rumo.instrument_versions v WHERE c.id=$1 AND v.id=c.instrument_version_id`, id, native, openedAt)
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
	raw := c.InviteBytes
	if len(raw) == 0 {
		raw = make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
	}
	digest := sha256.Sum256(raw)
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
	return base64.RawURLEncoding.EncodeToString(raw), err
}
