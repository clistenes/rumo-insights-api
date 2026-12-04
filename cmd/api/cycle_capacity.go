package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const commercialDay = "(clock_timestamp() AT TIME ZONE 'America/Fortaleza')::date"

func capacityAlerts(ctx context.Context, tx pgx.Tx, contract pgtype.UUID, revision, limit int32, used int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.capacity_alerts(contract_id,revision,eligible_limit,threshold,eligible_used)
        SELECT $1,$2,$3,t,$4 FROM unnest(ARRAY[80,90,100]) t WHERE $4::bigint*100 >= $3::integer::bigint*t
        ON CONFLICT(contract_id,eligible_limit,threshold) DO NOTHING`, contract, revision, limit, used)
	return err
}

func reserveCycleCapacity(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, required bool) error {
	var org pgtype.UUID
	var mode string
	var eligible int32
	err := tx.QueryRow(ctx, `SELECT o.id,c.mode,c.eligible_count FROM rumo.cycles c JOIN rumo.organizations o ON o.id=c.organization_id
        WHERE c.id=$1 FOR UPDATE OF o`, cycle).Scan(&org, &mode, &eligible)
	if err != nil || mode != "official" {
		return err
	}
	var access string
	if err = tx.QueryRow(ctx, `SELECT rumo.contract_access($1)`, org).Scan(&access); err != nil {
		return err
	}
	if access != "active" && access != "warning" {
		return cycleError("A situação contratual impede uma nova abertura.")
	}
	var contract pgtype.UUID
	var basis, overage string
	var revision, limit, registered int32
	err = tx.QueryRow(ctx, `SELECT c.id,c.basis,t.revision,t.eligible_limit,t.registered,t.overage FROM rumo.capacity_contracts c
        JOIN rumo.current_capacity_terms t ON t.contract_id=c.id WHERE c.organization_id=$1 AND `+commercialDay+` BETWEEN t.starts_on AND t.ends_on`, org).
		Scan(&contract, &basis, &revision, &limit, &registered, &overage)
	if errors.Is(err, pgx.ErrNoRows) {
		var configured bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.capacity_contracts WHERE organization_id=$1)`, org).Scan(&configured)
		if err == nil && (required || configured) {
			return cycleError("A abertura requer contrato de capacidade vigente.")
		}
		// Existing local demonstration tenants have no commercial ledger.
		return err
	}
	if err != nil {
		return err
	}
	var used int64
	debit := eligible
	if basis == "headcount" {
		if eligible > registered {
			return cycleError("A população do ciclo supera o cadastro ativo do contrato.")
		}
		used = int64(registered)
		debit = 0
	} else {
		err = tx.QueryRow(ctx, `SELECT COALESCE(sum(debited),0) FROM rumo.capacity_entries WHERE contract_id=$1`, contract).Scan(&used)
		if err != nil {
			return err
		}
		used += int64(eligible)
	}
	if used > int64(limit) && overage != "authorized" {
		return cycleError("A nova abertura requer capacidade adicional ou autorização contratual de excedente.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.capacity_entries(organization_id,cycle_id,contract_id,revision,eligible,debited) VALUES($1,$2,$3,$4,$5,$6)`,
		org, cycle, contract, revision, eligible, debit)
	if err != nil {
		return err
	}
	return capacityAlerts(ctx, tx, contract, revision, limit, used)
}
