//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// Only completed local analyses have receipts. Partner identities and contract
// references stay in the database. The opaque labels are stable within a report.
func (api demoAPI) modelUsage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	start, errStart := time.Parse(time.DateOnly, query.Get("start"))
	end, errEnd := time.Parse(time.DateOnly, query.Get("end"))
	if errStart != nil || errEnd != nil || end.Before(start) {
		http.Error(w, "Confira as datas inicial e final.", 400)
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, receipts AS (
        SELECT e.organization_id, o.name, e.action, e.details->>'provider' AS provider,
            e.details->>'model' AS model,e.details->>'modelDigest' AS digest,
            COALESCE(e.details->>'method','generate') AS method,e.details->>'promptVersion' AS version,
            (e.details->>'inputTokens')::bigint AS inputs,(e.details->>'outputTokens')::bigint AS outputs,
            e.details->>'contract' AS contract, c.reference,
            EXISTS(SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=o.id
                AND (p.revoked_at IS NULL OR p.revoked_at>=e.occurred_at)) AS private
        FROM rumo.audit_events e JOIN rumo.organizations o ON o.id=e.organization_id
        LEFT JOIN rumo.capacity_contracts c ON c.organization_id=e.organization_id AND c.id::text=e.details->>'contract'
        JOIN rumo.accounts a ON a.id=e.actor_id
        WHERE e.action IN ('listening.theme_suggested','listening.draft_requested','method.source_analyzed')
          AND e.occurred_at >= ($2::date::timestamp AT TIME ZONE 'America/Fortaleza')
          AND e.occurred_at < (($3::date+1)::timestamp AT TIME ZONE 'America/Fortaleza')
          AND a.identity_issuer='rumo-local-demo'
    ), scoped AS (
        SELECT *,bool_or(private) OVER (PARTITION BY organization_id) AS hide_identity FROM receipts
    ), totals AS (
        SELECT organization_id,contract,action,provider,model,digest,method,version,
            CASE WHEN hide_identity THEN 'Empresa parceira ' || dense_rank() OVER (ORDER BY organization_id)
                 ELSE min(name) END AS company,
            CASE WHEN contract IS NULL THEN 'Sem contrato vinculado'
                 WHEN hide_identity OR min(reference) IS NULL THEN 'Contrato ' || dense_rank() OVER (ORDER BY contract)
                 ELSE min(reference) END AS label,
            dense_rank() OVER (ORDER BY organization_id,contract) AS series,
            count(*) AS operations,sum(inputs) AS inputs,sum(outputs) AS outputs
        FROM scoped GROUP BY organization_id,hide_identity,contract,action,provider,model,digest,method,version
    )
    SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('company',company,'contract',label,'series',series,
        'action',action,'provider',provider,'model',model,'digest',digest,'method',method,'version',version,
        'operations',operations,'inputs',inputs,'outputs',outputs) ORDER BY series,model,action,digest) FROM totals),'[]')
    WHERE EXISTS(SELECT FROM administrator) OR EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
        WHERE o.kind='rumo' AND o.archived_at IS NULL AND g.role_code='finance')`, actorID(r), start, end).Scan(&result)
	w.Header().Set("Cache-Control", "no-store")
	writeOne(w, 200, result, err)
}
