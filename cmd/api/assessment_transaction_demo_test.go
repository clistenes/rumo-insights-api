//go:build rumo_demo

package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Exercise the last FK write of close after aggregation and action generation.
// All fixture changes are rolled back, including the successful retry.
func TestCloseRollbackAndRetry(t *testing.T) {
	if os.Getenv("RUMO_ACCEPTANCE_DB") != "1" {
		t.Skip("requires local fictitious acceptance data")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var sample, actor pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT c.id,a.id FROM rumo.cycles c JOIN rumo.report_actions m ON m.cycle_id=c.id
        CROSS JOIN rumo.accounts a WHERE c.name LIKE 'Aceite de apuração%' AND a.identity_subject='client-alfa' LIMIT 1`).Scan(&sample, &actor)
	if err != nil {
		t.Fatal(err)
	}
	c := cycleState{Mode: "official", Status: "open"}
	err = tx.QueryRow(ctx, `INSERT INTO rumo.cycles(organization_id,instrument_version_id,name,mode,status,matrix_size,
        eligible_count,scope_snapshot,opened_at,response_deadline_at)
        SELECT organization_id,instrument_version_id,'Rollback fictício','official','open',matrix_size,eligible_count,
            scope_snapshot,opened_at,response_deadline_at FROM rumo.cycles WHERE id=$1 RETURNING id,organization_id`, sample).Scan(&c.ID, &c.Org)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count)
        SELECT organization_id,$2,sector_id,eligible_count FROM rumo.cycle_sectors WHERE cycle_id=$1`, sample, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo_survey.submissions(organization_id,cycle_id,sector_id,submission_key,closed_answers,optional_answers,scoring_eligible)
        SELECT organization_id,$2,sector_id,submission_key,closed_answers,optional_answers,scoring_eligible FROM rumo_survey.submissions WHERE cycle_id=$1`, sample, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = applyCycleAction(ctx, attempt, c, pgtype.UUID{Valid: true}, "close", c.Deadline, pgtype.UUID{})
	var dbErr *pgconn.PgError
	if !errors.As(err, &dbErr) || dbErr.Code != "23503" {
		t.Fatalf("expected actor foreign key failure, got %v", err)
	}
	if err = attempt.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var open bool
	err = tx.QueryRow(ctx, `SELECT status='open' AND NOT EXISTS(SELECT 1 FROM rumo.cycle_assessments WHERE cycle_id=$1)
        AND NOT EXISTS(SELECT 1 FROM rumo.report_actions WHERE cycle_id=$1) FROM rumo.cycles WHERE id=$1`, c.ID).Scan(&open)
	if err != nil || !open {
		t.Fatal("partial close persisted", err)
	}
	if _, err = applyCycleAction(ctx, tx, c, actor, "close", c.Deadline, pgtype.UUID{}); err != nil {
		t.Fatal(err)
	}
	calc, err := ensureAssessment(ctx, tx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM rumo.report_actions WHERE cycle_id=$1`, c.ID).Scan(&n)
	if err != nil || n == 0 || n != len(calc.Referrals) {
		t.Fatalf("expected %d actions, got %d: %v", len(calc.Referrals), n, err)
	}
}

func TestProtectedCyclesHaveNoStoredActions(t *testing.T) {
	if os.Getenv("RUMO_ACCEPTANCE_DB") != "1" {
		t.Skip("requires local fictitious acceptance data")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var protected, actions int
	err = db.QueryRow(ctx, `SELECT count(DISTINCT a.cycle_id),count(m.id) FROM rumo.cycle_assessments a
        JOIN rumo.cycles c ON c.id=a.cycle_id LEFT JOIN rumo.report_actions m ON m.cycle_id=c.id
        WHERE c.name LIKE 'Aceite de apuração%' AND a.result->>'notice'=$1 AND NOT (a.result ? 'scopes')`, companyAlert).Scan(&protected, &actions)
	if err != nil || protected < 2 || actions != 0 {
		t.Fatalf("%d ciclos protegidos, %d ações: %v", protected, actions, err)
	}
}
