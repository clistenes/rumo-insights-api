//go:build rumo_demo

package main

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

type evidenceSource struct {
	ID        pgtype.UUID
	Plan      pgtype.UUID
	Measure   pgtype.UUID
	Execution pgtype.UUID
}

// Resolve the execution and its immutable revision from the issued plan.
// A later change of proof or ownership must not replace the selected original.
func (api demoAPI) evidenceDocument(w http.ResponseWriter, r *http.Request) {
	var in evidenceSource
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid || !in.Plan.Valid || !in.Measure.Valid || !in.Execution.Valid {
		http.Error(w, "Selecione a execução do extrato.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var same bool
		err := tx.QueryRow(ctx, `SELECT d.kind='evidence' AND d.projection->>'plan'=$3 AND d.projection->>'measure'=$4 AND d.projection->>'execution'=$5
            AND d.author_id=$6 FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.id=$2 AND `+documentVisible,
			ac.cycle, in.ID, in.Plan.String(), in.Measure.String(), in.Execution.String(), ac.actor).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O identificador pertence a outro documento.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var release pgtype.UUID
		var path, version int
		var measure planDocMeasure
		var row planDocExecution
		err = tx.QueryRow(ctx, `SELECT d.release_id,d.pathway_revision,d.version,m-'executions',e FROM rumo.cycle_documents d
            CROSS JOIN LATERAL jsonb_array_elements(d.projection->'measures') m CROSS JOIN LATERAL jsonb_array_elements(m->'executions') e
            WHERE d.cycle_id=$1 AND d.id=$2 AND d.kind='plan' AND m->>'id'=$3 AND e->>'id'=$4 AND e->>'proof'='true' AND `+documentVisible,
			ac.cycle, in.Plan, in.Measure.String(), in.Execution.String()).Scan(&release, &path, &version, &measure, &row)
		if err != nil {
			return err
		}
		var file documentFormat
		if measure.Decision == "Obrigatória" {
			err = tx.QueryRow(ctx, `SELECT evidence_name,evidence FROM rumo.report_actions WHERE organization_id=$1 AND cycle_id=$2 AND id=$3 AND revision=$4 AND evidence IS NOT NULL`, ac.org, ac.cycle, in.Execution, row.Revision).Scan(&file.Name, &file.Bytes)
		} else {
			err = tx.QueryRow(ctx, `SELECT u.proof_name,u.proof FROM rumo.prevention_cycle_executions l JOIN rumo.execution_updates u USING(organization_id,measure_id,execution_id)
                WHERE l.organization_id=$1 AND l.cycle_id=$2 AND l.measure_id=$3 AND l.execution_id=$4 AND u.revision=$5 AND u.proof IS NOT NULL`,
				ac.org, ac.cycle, in.Measure, in.Execution, row.Revision).Scan(&file.Name, &file.Bytes)
		}
		if err != nil {
			return err
		}
		file.Key, file.Media = "original", "application/octet-stream"
		details := map[string]any{"plan": in.Plan.String(), "planVersion": version, "measure": in.Measure.String(), "measureTitle": measure.Title,
			"execution": in.Execution.String(), "executionRevision": row.Revision, "scope": row.Scope, "owners": row.Owners, "due": row.Due, "status": row.Status}
		var guard *pgtype.UUID
		if release.Valid {
			guard = &release
		}
		if err = saveDocument(ctx, tx, ac, in.ID, "evidence", "Evidência · "+measure.Title+" · "+row.Scope, path, guard, details, []documentFormat{file}); err != nil {
			return err
		}
		return linkDocumentSource(ctx, tx, ac.cycle, in.ID, in.Plan)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
