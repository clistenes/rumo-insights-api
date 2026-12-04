package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const commercialActor = `EXISTS(SELECT FROM grants g JOIN rumo.organizations h ON h.id=g.organization_id
    WHERE h.kind='rumo' AND h.archived_at IS NULL AND g.role_code IN ('commercial','finance'))`

// A restored contract can refer to a plan imported before individual accounts existed.
func planVisible(issuer string) string {
	return `(EXISTS(SELECT FROM rumo.accounts a WHERE a.id=p.created_by AND a.identity_issuer=` + issuer + `) OR EXISTS(
        SELECT FROM rumo.capacity_terms t JOIN rumo.capacity_contracts c ON c.id=t.contract_id
        WHERE t.plan_id=p.id AND rumo.organization_in_issuer(c.organization_id,` + issuer + `)))`
}

const directContractScope = `SELECT o.id FROM rumo.organizations o WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL
    AND (EXISTS (SELECT FROM administrator) OR ` + commercialActor + `) AND NOT EXISTS (SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=o.id AND p.revoked_at IS NULL)`

func (api accountDesk) commercialPlans(w http.ResponseWriter, r *http.Request) {
	var plans json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'label',label) ORDER BY label),'[]')
        FROM rumo.commercial_plans p WHERE ($3 OR `+planVisible("$2")+`) HAVING EXISTS(SELECT FROM administrator) OR `+commercialActor, actor, api.issuer, api.demo).Scan(&plans)
	})
	writeOne(w, 200, plans, err)
}

func (api accountDesk) addCommercialPlan(w http.ResponseWriter, r *http.Request) {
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
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` INSERT INTO rumo.commercial_plans(label,created_by)
        SELECT $2,$1 WHERE EXISTS(SELECT FROM administrator) OR `+commercialActor+` RETURNING id::text`, actor, in.Label).Scan(&id)
	})
	writeOne(w, 201, map[string]string{"id": id}, err)
}

func (api accountDesk) capacityDesk(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+directContractScope+` UNION `+clientScope+`)
        SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'reference',c.reference,'basis',c.basis,'terms',(
            SELECT jsonb_agg(jsonb_build_object('revision',t.revision,'plan',p.id,'label',p.label,'starts',t.starts_on,
                'ends',t.ends_on,'limit',t.eligible_limit,'registered',t.registered,'overage',t.overage,'reason',t.reason,'at',t.recorded_at)
                ORDER BY t.revision DESC) FROM rumo.capacity_terms t JOIN rumo.commercial_plans p ON p.id=t.plan_id WHERE t.contract_id=c.id),
            'used',CASE WHEN c.basis='headcount' THEN v.registered ELSE (SELECT COALESCE(sum(debited),0) FROM rumo.capacity_entries WHERE contract_id=c.id) END,
            'alerts',(SELECT COALESCE(jsonb_agg(jsonb_build_object('threshold',threshold,'used',eligible_used,'limit',eligible_limit,'at',recorded_at)
                ORDER BY recorded_at,threshold),'[]') FROM rumo.capacity_alerts WHERE contract_id=c.id))
            ORDER BY v.starts_on DESC,c.id),'[]') FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms v ON v.contract_id=c.id
            WHERE c.organization_id=$2 HAVING EXISTS(SELECT FROM allowed) AND (EXISTS(`+directContractScope+`) OR rumo.contract_access($2) IN ('active','warning','read_only','export'))`, actor, org).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) saveCapacity(w http.ResponseWriter, r *http.Request) {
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
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		// Transfers and openings lock the organization too. Recheck the assignment after waiting.
		var locked pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+directContractScope+`) FOR UPDATE OF o`, actor, org).Scan(&locked); err != nil {
			return err
		}
		var allowed bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+directContractScope+`)`, actor, org).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		var replay bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms t ON t.contract_id=c.id
            WHERE c.id=$1 AND c.organization_id=$2 AND c.basis=$3 AND c.reference=$4 AND t.revision=$5 AND t.plan_id=$6 AND t.starts_on=$7 AND t.ends_on=$8
               AND t.eligible_limit=$9 AND t.registered=$10 AND t.overage=$11 AND t.reason=$12 AND t.author_id=$13)`,
			in.ID, org, in.Basis, in.Reference, in.Revision+1, in.Plan, starts, ends, in.Limit, in.Registered, in.Overage, in.Reason, actor).Scan(&replay); err != nil {
			return err
		}
		if replay {
			return nil
		}
		var exists, overlap bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.commercial_plans p WHERE p.id=$1 AND ($7 OR `+planVisible("$6")+`)),
            EXISTS(SELECT FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms v ON v.contract_id=c.id
                WHERE c.organization_id=$2 AND c.id<>$3 AND daterange(v.starts_on,v.ends_on,'[]') && daterange($4,$5,'[]'))`,
			in.Plan, org, in.ID, starts, ends, api.issuer, api.demo).Scan(&exists, &overlap)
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
			_, err = tx.Exec(ctx, `INSERT INTO rumo.capacity_contracts(id,organization_id,reference,basis,created_by) VALUES($1,$2,$3,$4,$5)`, in.ID, org, in.Reference, in.Basis, actor)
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
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, in.ID, in.Revision+1, in.Plan, starts, ends, in.Limit, in.Registered, in.Overage, in.Reason, actor)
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
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) commercialRoutes(r chi.Router) {
	r.Get("/commercial/plans", api.commercialPlans)
	r.Post("/commercial/plans", api.addCommercialPlan)
	r.Get("/organizations/{id}/report-logo", api.reportLogo)
	r.Post("/organizations/{id}/report-logo", api.saveReportLogo)
	r.Get("/organizations/{id}/channel", api.channelDesk)
	r.Post("/organizations/{id}/channel", api.saveChannel)
	r.Post("/organizations/{id}/channel/terms", api.channelTerms)
	r.Get("/organizations/{id}/capacity", api.capacityDesk)
	r.Post("/organizations/{id}/capacity", api.saveCapacity)
	r.Get("/organizations/{id}/contract-access", api.contractAccess)
	r.Post("/organizations/{id}/contract-access", api.changeContractAccess)
	r.Get("/organizations/{id}/signed-documents", api.signedDocuments)
	r.Get("/organizations/{id}/signed-documents/{cycleID}/{docID}/{format}", api.signedOriginal)
}
