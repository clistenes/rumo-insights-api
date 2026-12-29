package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Callers hold the cycle row lock. A close and all its derived records commit
// together. Previously closed demonstration cycles use the same path on first read.
func ensureAssessment(ctx context.Context, tx pgx.Tx, id pgtype.UUID) (assessment, error) {
	var result assessment
	err := tx.QueryRow(ctx, `SELECT result FROM rumo.cycle_assessments WHERE cycle_id=$1`, id).Scan(&result)
	if !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	result, err = calculateAssessment(ctx, tx, id)
	if err != nil {
		return result, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_assessments (organization_id,cycle_id,method_version,result)
        SELECT organization_id,id,scope_snapshot->>'method',$2 FROM rumo.cycles WHERE id=$1`, id, result)
	if err != nil {
		return result, err
	}
	for _, a := range result.Referrals {
		_, err = tx.Exec(ctx, `INSERT INTO rumo.report_actions (organization_id,cycle_id,report_type,sector_id,scope_name,due_at)
            SELECT organization_id,id,$2,NULLIF($3::text,'')::uuid,$4,closed_at+interval '30 days' FROM rumo.cycles WHERE id=$1`,
			id, a.Type, a.Sector, a.Scope)
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func calculateAssessment(ctx context.Context, tx pgx.Tx, id pgtype.UUID) (assessment, error) {
	var result assessment
	var snapshot frozenAssessment
	var org pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT organization_id,scope_snapshot FROM rumo.cycles WHERE id=$1 AND mode='official' AND status='closed'`, id).Scan(&org, &snapshot)
	if err != nil {
		return result, err
	}
	return scoreSubmissions(ctx, tx, org, id, snapshot)
}

// Both flows use the frozen instrument and the same disclosure rules. This
// function does not persist an official assessment or create plan actions.
func scoreSubmissions(ctx context.Context, tx pgx.Tx, org, id pgtype.UUID, snapshot frozenAssessment) (assessment, error) {
	var result assessment
	// The published native edition applies the same V8.1.12 rules as the frozen reference.
	// Keep the public edition name and package digest in the persistent cycle snapshot.
	if snapshot.Method == nativeMethodVersion {
		snapshot.Method = assessmentMethod.Version
	}
	engine, err := newAssessmentEngine(snapshot)
	if err != nil {
		return result, err
	}
	rows, err := tx.Query(ctx, `SELECT COALESCE(sector_id::text,''),scoring_eligible,closed_answers,
        COALESCE(optional_answers->'origins','{}'::jsonb) FROM rumo_survey.submissions WHERE cycle_id=$1 AND organization_id=$2`, id, org)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var sector string
		var eligible bool
		var answers map[string]*int
		var origins map[string][]string
		if err = rows.Scan(&sector, &eligible, &answers, &origins); err != nil {
			return result, err
		}
		if err = engine.add(sector, eligible, answers, origins); err != nil {
			return result, err
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	return engine.finish(), nil
}
