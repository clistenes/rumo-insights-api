//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const commercialDay = "(clock_timestamp() AT TIME ZONE 'America/Fortaleza')::date"
const directContractScope = `SELECT o.id FROM rumo.organizations o WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL
    AND (EXISTS (SELECT FROM administrator) OR ` + commercialActor + `) AND NOT EXISTS (SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=o.id AND p.revoked_at IS NULL)`

func (api demoAPI) commercialPlans(w http.ResponseWriter, r *http.Request) {
	var plans json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'label',label) ORDER BY label),'[]')
        FROM rumo.commercial_plans HAVING EXISTS(SELECT FROM administrator) OR `+commercialActor, actorID(r)).Scan(&plans)
	writeOne(w, 200, plans, err)
}

func (api demoAPI) addCommercialPlan(w http.ResponseWriter, r *http.Request) {
	var in struct{ Label string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	if !validReviewText(in.Label, 150) {
		http.Error(w, "Informe o nome do plano.", 400)
		return
	}
	var id string
	err := api.db.QueryRow(r.Context(), accessSQL+` INSERT INTO rumo.commercial_plans(label,created_by)
        SELECT $2,$1 WHERE EXISTS(SELECT FROM administrator) OR `+commercialActor+` RETURNING id::text`, actorID(r), in.Label).Scan(&id)
	writeOne(w, 201, map[string]string{"id": id}, err)
}

func (api demoAPI) capacityDesk(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+directContractScope+` UNION `+clientScope+`)
        SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'reference',c.reference,'basis',c.basis,'terms',(
            SELECT jsonb_agg(jsonb_build_object('revision',t.revision,'plan',p.id,'label',p.label,'starts',t.starts_on,
                'ends',t.ends_on,'limit',t.eligible_limit,'registered',t.registered,'overage',t.overage,'reason',t.reason,'at',t.recorded_at)
                ORDER BY t.revision DESC) FROM rumo.capacity_terms t JOIN rumo.commercial_plans p ON p.id=t.plan_id WHERE t.contract_id=c.id),
            'used',CASE WHEN c.basis='headcount' THEN v.registered ELSE (SELECT COALESCE(sum(debited),0) FROM rumo.capacity_entries WHERE contract_id=c.id) END,
            'alerts',(SELECT COALESCE(jsonb_agg(jsonb_build_object('threshold',threshold,'used',eligible_used,'limit',eligible_limit,'at',recorded_at)
                ORDER BY recorded_at,threshold),'[]') FROM rumo.capacity_alerts WHERE contract_id=c.id))
            ORDER BY v.starts_on DESC,c.id),'[]') FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms v ON v.contract_id=c.id
            WHERE c.organization_id=$2 HAVING EXISTS(SELECT FROM allowed)`, actorID(r), org).Scan(&result)
	writeOne(w, 200, result, err)
}

func (api demoAPI) saveCapacity(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		ID, Plan                                        pgtype.UUID
		Revision, Limit, Registered                     int32
		Basis, Reference, Starts, Ends, Overage, Reason string
	}
	if !readJSON(w, r, &in) {
		return
	}
	starts, e1 := time.Parse(time.DateOnly, in.Starts)
	ends, e2 := time.Parse(time.DateOnly, in.Ends)
	if !in.ID.Valid || !in.Plan.Valid || in.Revision < 0 || in.Limit < 1 || in.Registered < 0 || e1 != nil || e2 != nil || ends.Before(starts) ||
		!validReviewText(in.Reference, 150) || !validReviewText(in.Reason, 1000) ||
		(in.Basis != "per_opening" && in.Basis != "headcount") || (in.Basis == "per_opening" && in.Registered != 0) ||
		(in.Overage != "prepurchase" && in.Overage != "upgrade" && in.Overage != "authorized") {
		http.Error(w, "Confira a identificação, a vigência, a capacidade e a condição de excedente.", 400)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var allowed bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+directContractScope+`)`, actorID(r), org).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		// New contracts and official openings acquire the same organization lock.
		if _, err := tx.Exec(ctx, `SELECT id FROM rumo.organizations WHERE id=$1 FOR UPDATE`, org); err != nil {
			return err
		}
		var exists, overlap bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.commercial_plans WHERE id=$1),
            EXISTS(SELECT FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms v ON v.contract_id=c.id
                WHERE c.organization_id=$2 AND c.id<>$3 AND daterange(v.starts_on,v.ends_on,'[]') && daterange($4,$5,'[]'))`,
			in.Plan, org, in.ID, starts, ends).Scan(&exists, &overlap)
		if err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if overlap {
			return cycleError("Já há um contrato de capacidade para este período.")
		}
		if in.Revision == 0 {
			_, err = tx.Exec(ctx, `INSERT INTO rumo.capacity_contracts(id,organization_id,reference,basis,created_by) VALUES($1,$2,$3,$4,$5)`, in.ID, org, in.Reference, in.Basis, actorID(r))
			if err != nil {
				return err
			}
		} else {
			var rev int32
			var basis, reference string
			err = tx.QueryRow(ctx, `SELECT v.revision,c.basis,c.reference FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms v ON v.contract_id=c.id
                WHERE c.organization_id=$1 AND c.id=$2`, org, in.ID).Scan(&rev, &basis, &reference)
			if err != nil {
				return err
			}
			if rev != in.Revision || basis != in.Basis || reference != in.Reference {
				return cycleError("Confira a revisão vigente, a referência e a unidade de consumo.")
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.capacity_terms(contract_id,revision,plan_id,starts_on,ends_on,eligible_limit,registered,overage,reason,author_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, in.ID, in.Revision+1, in.Plan, starts, ends, in.Limit, in.Registered, in.Overage, in.Reason, actorID(r))
		if err != nil {
			return err
		}
		var used int64
		if in.Basis == "headcount" {
			used = int64(in.Registered)
		} else if err = tx.QueryRow(ctx, `SELECT COALESCE(sum(debited),0) FROM rumo.capacity_entries WHERE contract_id=$1`, in.ID).Scan(&used); err != nil {
			return err
		}
		return capacityAlerts(ctx, tx, in.ID, in.Revision+1, in.Limit, used)
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func capacityAlerts(ctx context.Context, tx pgx.Tx, contract pgtype.UUID, revision, limit int32, used int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.capacity_alerts(contract_id,revision,eligible_limit,threshold,eligible_used)
        SELECT $1,$2,$3,t,$4 FROM unnest(ARRAY[80,90,100]) t WHERE $4::bigint*100 >= $3::integer::bigint*t
        ON CONFLICT(contract_id,eligible_limit,threshold) DO NOTHING`, contract, revision, limit, used)
	return err
}

func reserveCycleCapacity(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID) error {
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
		if err == nil && configured {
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
