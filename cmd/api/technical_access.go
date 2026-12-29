package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// No grant is copied to the customer. The requester is bound to the original
// Rumo grant, an explicit customer decision and a single official cycle.
type technicalDecision struct {
	ID, Cycle                pgtype.UUID
	Operation, Scope, Reason string
	Days                     int
}

func (api accountDesk) technicalAccess(w http.ResponseWriter, r *http.Request) {
	var org pgtype.UUID
	if org.Scan(chi.URLParam(r, "id")) != nil {
		http.NotFound(w, r)
		return
	}
	var in technicalDecision
	writing := r.Method == http.MethodPost
	if writing && !readLimitedJSON(w, r, &in, 4096) {
		return
	}
	var result json.RawMessage
	ctx := r.Context()
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var client bool
		var grant pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`),
          (SELECT g.id FROM rumo.access_grants g JOIN rumo.organizations o ON o.id=g.organization_id
            WHERE g.account_id=$1 AND g.role_code='rumo_admin' AND o.kind='rumo' AND o.archived_at IS NULL
              AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
              AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=$2 AND p.revoked_at IS NULL)
            ORDER BY g.granted_at DESC,g.id LIMIT 1)
          FROM rumo.organizations WHERE id=$2 AND kind='client' AND archived_at IS NULL`, actor, org).Scan(&client, &grant)
		if err != nil {
			return err
		}
		if !client && !grant.Valid {
			return pgx.ErrNoRows
		}
		if !writing {
			return tx.QueryRow(ctx, `SELECT jsonb_build_object('client',$3::boolean,
                'cycles',CASE WHEN $3 THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name) ORDER BY c.created_at DESC,c.id)
                    FROM rumo.cycles c JOIN rumo.native_method_editions m ON m.published_version=c.instrument_version_id
                    WHERE c.organization_id=$1 AND c.mode='official' AND m.issuer=$4),'[]') ELSE '[]'::jsonb END,
                'requests',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',t.id,'area',t.scope,'reason',t.reason,'requested',t.requested_at,
                   'person',t.person,'state',t.state,'until',t.expires_at,'at',t.decided_at,'revoked',t.revoked_at,
                   'cycle',CASE WHEN $3 OR t.state='approved' THEN c.name END,
                   'mine',t.requester=$2) ORDER BY t.requested_at DESC)
                   FROM rumo.current_technical_access t LEFT JOIN rumo.cycles c ON c.id=t.cycle_id WHERE t.organization_id=$1 AND t.issuer=$4 AND ($3 OR t.requester=$2)),'[]'))`,
				org, actor, client, api.issuer).Scan(&result)
		}
		if !in.ID.Valid {
			return cycleError("Informe a solicitação.")
		}
		var previous, current, area, reason string
		switch in.Operation {
		case "request":
			if !grant.Valid || client {
				return pgx.ErrNoRows
			}
			area, reason = in.Scope, strings.TrimSpace(in.Reason)
			if !validReviewText(reason, 500) || area != "plano" && area != "fiscal" && area != "evidencias" {
				return cycleError("Informe a área e a finalidade da consulta.")
			}
			current = "pending"
			tag, err := tx.Exec(ctx, `INSERT INTO rumo.technical_access_requests(id,organization_id,requester_grant,scope,reason)
              SELECT $1,$2,$3,$4,$5 WHERE NOT EXISTS(SELECT FROM rumo.current_technical_access WHERE organization_id=$2 AND requester_grant=$3 AND scope=$4 AND state='pending')
              ON CONFLICT DO NOTHING`, in.ID, org, grant, area, reason)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return cycleError("Já existe uma solicitação aguardando decisão.")
			}
		case "approve", "reject", "revoke":
			if !client {
				return pgx.ErrNoRows
			}
			if err := tx.QueryRow(ctx, `SELECT state,scope,reason FROM rumo.current_technical_access
                WHERE organization_id=$1 AND id=$2 AND requester<>$3 AND issuer=$4`, org, in.ID, actor, api.issuer).Scan(&previous, &area, &reason); err != nil {
				return err
			}
			if in.Operation == "revoke" {
				if previous != "approved" {
					return cycleError("A autorização não está ativa.")
				}
				current = "revoked"
				_, err = tx.Exec(ctx, `UPDATE rumo.technical_access_requests SET revoked_by=$2,revoked_at=statement_timestamp() WHERE id=$1`, in.ID, actor)
			} else {
				if previous != "pending" {
					return cycleError("A solicitação já foi decidida ou perdeu a validade.")
				}
				current = "rejected"
				if in.Operation == "approve" {
					if !in.Cycle.Valid || in.Days < 1 || in.Days > 30 {
						return cycleError("Escolha um ciclo e um prazo de 1 a 30 dias.")
					}
					var allowed bool
					err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.cycles c JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
                        WHERE c.id=$1 AND c.organization_id=$2 AND c.mode='official' AND e.issuer=$3)`, in.Cycle, org, api.issuer).Scan(&allowed)
					if err != nil {
						return err
					}
					if !allowed {
						return pgx.ErrNoRows
					}
					if err = requireCompanyModule(ctx, tx, org, accessModule(area)); err != nil {
						return err
					}
					current = "approved"
				} else {
					in.Cycle = pgtype.UUID{}
				}
				_, err = tx.Exec(ctx, `UPDATE rumo.technical_access_requests SET decision=$2,decided_by=$3,decided_at=statement_timestamp(),cycle_id=$4,
                  expires_at=CASE WHEN $2='approved' THEN statement_timestamp()+$5::int*interval '1 day' END WHERE id=$1`, in.ID, current, actor, in.Cycle, in.Days)
			}
			if err != nil {
				return err
			}
		default:
			return cycleError("Escolha a operação.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
          SELECT $1,$2,'technical_access.'||$3::text,'technical_access',id,jsonb_build_object('reason',$4::text,'previous',nullif($5::text,''),
            'current',jsonb_build_object('area',scope,'status',$3::text,'cycle',cycle_id,'expires',expires_at))
          FROM rumo.technical_access_requests WHERE id=$6`, org, actor, current, reason, previous, in.ID)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if writing {
		w.WriteHeader(204)
		return
	}
	writeOne(w, 200, result, nil)
}

func accessModule(area string) string {
	if area == "evidencias" {
		return "v7journey"
	}
	return area
}

// The technical reader receives an explicit projection. No raw questionnaire,
// account directory, private drafts, file bytes or administrative commands.
const actionPlanRead = `SELECT COALESCE(jsonb_agg(jsonb_build_object('title',d.title,'scope',e.scope_name,'status',u.status,'date',u.due_date,
    'responsible',ARRAY(SELECT p.name FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE a.id=ANY(u.responsible_ids) ORDER BY p.name))
    ORDER BY u.due_date,d.title),'[]')
    FROM rumo.prevention_cycle_executions l JOIN rumo.prevention_executions e ON (e.organization_id,e.measure_id,e.id)=(l.organization_id,l.measure_id,l.execution_id)
    JOIN rumo.current_executions u ON (u.organization_id,u.measure_id,u.execution_id)=(l.organization_id,l.measure_id,l.execution_id)
    JOIN LATERAL (SELECT title FROM rumo.prevention_decisions WHERE organization_id=l.organization_id AND measure_id=l.measure_id ORDER BY revision DESC LIMIT 1) d ON true
    WHERE l.organization_id=$1 AND l.cycle_id=$2`

const evidenceSummaryRead = `SELECT COALESCE(jsonb_agg(jsonb_build_object('title',f.name,'date',f.uploaded_at,
    'activities',ARRAY(SELECT activity FROM rumo.journey_evidence_links WHERE cycle_id=f.cycle_id AND evidence_id=f.id ORDER BY activity)) ORDER BY f.uploaded_at DESC),'[]')
    FROM rumo.journey_evidence f JOIN rumo.cycles c ON f.cycle_id=c.id WHERE c.organization_id=$1 AND c.id=$2`

const documentSummaryRead = `SELECT COALESCE(jsonb_agg(jsonb_build_object('title',d.title,'date',d.created_at,'version',d.version) ORDER BY d.created_at DESC),'[]')
    FROM rumo.cycle_documents d WHERE d.organization_id=$1 AND d.cycle_id=$2 AND ` + documentVisible

func (api accountDesk) technicalView(w http.ResponseWriter, r *http.Request) {
	var org, id pgtype.UUID
	if org.Scan(chi.URLParam(r, "id")) != nil || id.Scan(chi.URLParam(r, "requestID")) != nil {
		http.NotFound(w, r)
		return
	}
	var result json.RawMessage
	ctx := r.Context()
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var area string
		var cycle pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT t.scope,t.cycle_id FROM rumo.current_technical_access t JOIN rumo.cycles c ON c.id=t.cycle_id
            JOIN rumo.native_method_editions m ON m.published_version=c.instrument_version_id AND m.issuer=t.issuer
            WHERE t.organization_id=$1 AND t.requester=$2 AND t.id=$3 AND t.state='approved' AND t.issuer=$4 AND c.mode='official'
              AND rumo.contract_access($1) IN ('active','warning') FOR SHARE OF c`, org, actor, id, api.issuer).Scan(&area, &cycle); err != nil {
			return err
		}
		if err := requireCompanyModule(ctx, tx, org, accessModule(area)); err != nil {
			return err
		}
		projection := map[string]string{"plano": actionPlanRead, "evidencias": evidenceSummaryRead, "fiscal": documentSummaryRead}[area]
		if err := tx.QueryRow(ctx, projection, org, cycle).Scan(&result); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id)
              VALUES($1,$2,'technical_access.read','technical_access',$3)`, org, actor, id)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, result, nil)
}
