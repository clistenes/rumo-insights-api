package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"slices"
	"strings"
	"time"
)

type executionChange struct {
	ID, Measure                             pgtype.UUID
	Sector                                  *pgtype.UUID
	Status, Planned, Due, Started, Finished string
	Reason, Resources                       string
	Accounts                                []pgtype.UUID
	Proof                                   *privateAttachment
	Revision                                int
	ConfirmOther                            bool
}

func (in executionChange) valid() bool {
	if !in.ID.Valid || !in.Measure.Valid || in.Revision < 0 || in.Due == "" || planStatusLabels[in.Status] == "" ||
		(in.Reason != "" && !validReviewText(in.Reason, 2000)) || (in.Resources != "" && !validReviewText(in.Resources, 2000)) ||
		(in.Proof != nil && !in.Proof.valid()) || len(in.Accounts) > 100 {
		return false
	}
	for _, s := range []string{in.Planned, in.Due, in.Started, in.Finished} {
		if s != "" {
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return false
			}
		}
	}
	return (in.Status == "completed") == (in.Finished != "") && (in.Planned == "" || in.Planned <= in.Due) &&
		((in.Status != "underway" && in.Status != "completed") || in.Started != "") && (in.Finished == "" || in.Started <= in.Finished)
}

func readExecution(w http.ResponseWriter, r *http.Request) (executionChange, bool) {
	var in executionChange
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return in, false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.Resources = strings.TrimSpace(in.Resources)
	if !in.valid() {
		http.Error(w, "Confira a situação, o arquivo e as datas previstas e efetivas da execução.", 400)
		return in, false
	}
	slices.SortFunc(in.Accounts, func(a, b pgtype.UUID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) })
	return in, true
}
func savePlanExecution(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in executionChange) error {
	if ac.partnerRead && !ac.partnerEdit && !ac.client && !ac.planAdmin {
		return pgx.ErrNoRows
	}
	var decision string
	err := tx.QueryRow(ctx, `SELECT d.decision FROM rumo.prevention_cycle_measures l JOIN rumo.prevention_measures m ON m.organization_id=l.organization_id AND m.id=l.measure_id
            JOIN LATERAL(SELECT decision FROM rumo.prevention_decisions WHERE organization_id=l.organization_id AND measure_id=l.measure_id ORDER BY revision DESC LIMIT 1)d ON true
            WHERE l.organization_id=$1 AND l.cycle_id=$2 AND l.measure_id=$3 FOR UPDATE OF m`, ac.org, ac.cycle, in.Measure).Scan(&decision)
	if err != nil {
		return err
	}
	var previous executionChange
	var sector pgtype.UUID
	var previousProof *string
	var previousBytes []byte
	var author, recordedCycle pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT e.sector_id,u.revision,u.responsible_ids,u.status,COALESCE(u.planned_start::text,''),u.due_date::text,COALESCE(u.actual_start::text,''),
            COALESCE(u.actual_finish::text,''),u.proof_name,u.proof,u.author_id,u.cycle_id,u.reason,u.resources
            FROM rumo.prevention_executions e JOIN rumo.prevention_cycle_executions l ON (e.organization_id,e.measure_id,e.id)=(l.organization_id,l.measure_id,l.execution_id)
            JOIN LATERAL (SELECT * FROM rumo.execution_updates WHERE organization_id=e.organization_id AND measure_id=e.measure_id AND execution_id=e.id
                ORDER BY revision DESC LIMIT 1) u ON true WHERE e.organization_id=$1 AND l.cycle_id=$2 AND e.measure_id=$3 AND e.id=$4`,
		ac.org, ac.cycle, in.Measure, in.ID).Scan(&sector, &previous.Revision, &previous.Accounts, &previous.Status, &previous.Planned, &previous.Due, &previous.Started, &previous.Finished, &previousProof, &previousBytes, &author, &recordedCycle, &previous.Reason, &previous.Resources)
	creating := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !creating {
		return err
	}
	if !ac.planAdmin {
		if creating {
			return pgx.ErrNoRows
		}
		if !slices.Contains(previous.Accounts, ac.actor) {
			var general bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.plan_settings WHERE cycle_id=$1 AND mode='general')`, ac.cycle).Scan(&general)
			if err != nil {
				return err
			}
			if !general {
				return pgx.ErrNoRows
			}
			if !in.ConfirmOther {
				return cycleError("Esta execução está atribuída a outra pessoa. Confirme a edição para registrar sua autoria.")
			}
		}
		if !slices.Equal(in.Accounts, previous.Accounts) {
			return pgx.ErrNoRows
		}
	}
	if !creating && ((in.Sector != nil && *in.Sector != sector) || (in.Sector == nil && sector.Valid)) {
		return cycleError("O setor desta execução foi fixado na criação.")
	}
	if previous.Revision != in.Revision {
		sameFile := in.Proof == nil || (previousProof != nil && *previousProof == in.Proof.Name && bytes.Equal(previousBytes, in.Proof.Data))
		if previous.Revision == in.Revision+1 && author == ac.actor && recordedCycle == ac.cycle && slices.Equal(previous.Accounts, in.Accounts) && previous.Due == in.Due &&
			previous.Status == in.Status && previous.Planned == in.Planned && previous.Started == in.Started && previous.Finished == in.Finished && previous.Reason == in.Reason && previous.Resources == in.Resources && sameFile {
			return nil
		}
		return cycleError("A execução mudou. Consulte a revisão vigente.")
	}
	if !creating && (previous.Due != in.Due || previous.Planned != in.Planned) && in.Reason == "" {
		return cycleError("Informe o motivo da reprogramação do início previsto ou do prazo.")
	}
	if creating {
		if decision == "decline" || decision == "defer" {
			return cycleError("Registre uma medida assumida antes de abrir a execução.")
		}
		scope := "Empresa toda"
		if in.Sector != nil {
			err = tx.QueryRow(ctx, `SELECT name FROM rumo.sectors s WHERE organization_id=$1 AND id=$2 AND archived_at IS NULL
                    AND (NOT EXISTS(SELECT FROM rumo.cycle_sectors WHERE cycle_id=$3) OR EXISTS(SELECT FROM rumo.cycle_sectors WHERE cycle_id=$3 AND sector_id=s.id))`,
				ac.org, in.Sector, ac.cycle).Scan(&scope)
			if err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.prevention_executions(organization_id,measure_id,id,origin_cycle_id,sector_id,scope_name)
                VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, ac.org, in.Measure, in.ID, ac.cycle, in.Sector, scope)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return cycleError("Esta execução já existe em outro vínculo.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.prevention_cycle_executions(organization_id,cycle_id,measure_id,execution_id) VALUES($1,$2,$3,$4)`, ac.org, ac.cycle, in.Measure, in.ID)
		if err != nil {
			return err
		}
	}
	if ac.planAdmin && !slices.Equal(previous.Accounts, in.Accounts) {
		var count int
		err = tx.QueryRow(ctx, `WITH candidates AS (`+planCandidates+`) SELECT count(*) FROM candidates WHERE id=ANY($2::uuid[])`, ac.org, in.Accounts).Scan(&count)
		if err != nil {
			return err
		}
		if count != len(in.Accounts) {
			return pgx.ErrNoRows
		}
	}
	proofName, proof := previousProof, previousBytes
	if in.Proof != nil {
		proofName, proof = &in.Proof.Name, in.Proof.Data
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.execution_updates (organization_id,cycle_id,measure_id,execution_id,revision,status,
            planned_start,due_date,actual_start,actual_finish,responsible_ids,proof_name,proof,author_id,reason,resources)
            VALUES($1,$2,$3,$4,$5,$6,NULLIF($7::text,'')::date,$8::text::date,NULLIF($9::text,'')::date,NULLIF($10::text,'')::date,
            COALESCE($11::uuid[],'{}'),$12,$13,$14,$15,$16)`, ac.org, ac.cycle, in.Measure, in.ID, in.Revision+1, in.Status, in.Planned, in.Due, in.Started, in.Finished, in.Accounts, proofName, proof, ac.actor, in.Reason, in.Resources)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "plan.execution_updated", map[string]any{"measure": in.Measure, "execution": in.ID, "revision": in.Revision + 1, "previous": map[string]string{"status": previous.Status, "planned": previous.Planned, "due": previous.Due}, "current": map[string]string{"status": in.Status, "planned": in.Planned, "due": in.Due}, "reason": in.Reason})
}
func loadExecutionProof(ctx context.Context, tx pgx.Tx, ac assessmentAccess, m, e pgtype.UUID, revision int, name *string, data *[]byte) error {
	return tx.QueryRow(ctx, `SELECT u.proof_name,u.proof FROM rumo.prevention_cycle_executions l JOIN rumo.current_executions c USING(organization_id,measure_id,execution_id)
            JOIN rumo.execution_updates u USING(organization_id,measure_id,execution_id,revision)
            WHERE l.organization_id=$1 AND l.cycle_id=$2 AND l.measure_id=$3 AND l.execution_id=$4 AND u.proof_name IS NOT NULL AND ($7::int=0 OR c.revision=$7)
                AND ($5 OR $6=ANY(c.responsible_ids) OR EXISTS(SELECT FROM rumo.plan_settings WHERE cycle_id=$2 AND mode='general'))`,
		ac.org, ac.cycle, m, e, ac.planAdmin, ac.actor, revision).Scan(name, data)
}
