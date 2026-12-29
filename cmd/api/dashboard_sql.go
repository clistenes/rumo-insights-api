package main

// Re-read grants and assignments for every operation, including requests using an existing token.
const accessSQL = `
	WITH grants AS (
		SELECT g.organization_id, g.role_code
		FROM rumo.access_grants g
		JOIN rumo.accounts a ON a.id = g.account_id
		JOIN rumo.people p ON p.id = a.person_id
		JOIN rumo.organizations home ON home.id = p.organization_id
		WHERE g.account_id = $1 AND g.revoked_at IS NULL
			AND (g.expires_at IS NULL OR g.expires_at > statement_timestamp())
			AND a.disabled_at IS NULL AND p.archived_at IS NULL AND home.archived_at IS NULL
	), partner_scope AS (
        SELECT DISTINCT pa.client_id, CASE WHEN g.role_code='partner_admin' THEN 'directory' ELSE s.access_mode END AS access_mode
        FROM grants g JOIN rumo.organizations p ON p.id=g.organization_id AND p.kind='partner' AND p.archived_at IS NULL
        JOIN rumo.portfolio_assignments pa ON pa.partner_id=p.id AND pa.revoked_at IS NULL
        JOIN rumo.organizations client ON client.id=pa.client_id AND client.archived_at IS NULL
        LEFT JOIN rumo.current_portfolio_seats s ON s.assignment_id=pa.id AND s.account_id=$1
        WHERE g.role_code='partner_admin' OR (g.role_code='partner_consultant' AND s.access_mode IN ('directory','read','edit'))
    ), administrator AS (
		SELECT 1 FROM grants g JOIN rumo.organizations o ON o.id = g.organization_id
		WHERE g.role_code = 'rumo_admin' AND o.kind = 'rumo' AND o.archived_at IS NULL
	)
`

const clientScope = `
	SELECT o.id FROM rumo.organizations o JOIN grants g ON g.organization_id = o.id
	WHERE o.id = $2 AND o.kind = 'client' AND o.archived_at IS NULL AND g.role_code = 'client_admin'
`

const publishedMenu = `(SELECT rules FROM rumo.active_menu_revisions WHERE state='published' ORDER BY revision DESC LIMIT 1)`

const planSummaryJSON = `jsonb_build_object('measures',ps.measures,'executions',ps.executions,'completed',ps.completed,'overdue',ps.overdue,'pendingProof',ps.pending_proof)`

const dashboardListSQL = accessSQL + ` SELECT COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name)
        ORDER BY c.created_at DESC,c.id) FROM rumo.cycles c WHERE c.organization_id=$2 AND c.mode='official'),'[]') WHERE EXISTS(` + clientScope + `)`

const dashboardCycleSQL = accessSQL + `, menu AS (SELECT code FROM rumo.company_menu($2,` + publishedMenu + `) WHERE available)
        SELECT jsonb_build_object('id',c.id,'name',c.name,'status',CASE WHEN c.status='open' AND c.response_deadline_at<=statement_timestamp() THEN 'expired' ELSE c.status END,
            'collection',CASE WHEN EXISTS(SELECT FROM menu WHERE code='ciclo') THEN jsonb_build_object(
                'deadline',c.response_deadline_at,'closedAt',c.closed_at,'eligible',c.eligible_count,
                'completed',(SELECT count(*) FROM rumo_survey.submissions s WHERE s.organization_id=c.organization_id AND s.cycle_id=c.id)) END,
            'instrument',CASE WHEN EXISTS(SELECT FROM menu WHERE code='instrumento') THEN
                (SELECT jsonb_build_object('name',i.name,'version',v.version,'matrix',c.matrix_size,
                    'items',jsonb_array_length(v.definition->'itens'),'scales',v.definition->'escalas',
                    'method',EXISTS(SELECT FROM menu WHERE code='metodo'))
                 FROM rumo.instrument_versions v JOIN rumo.instruments i ON i.id=v.instrument_id
                 WHERE v.id=c.instrument_version_id AND jsonb_typeof(v.definition->'itens')='array'
                   AND jsonb_typeof(v.definition->'escalas')='object'
                   AND ((i.code='copsoq-ii-br-demo' AND v.version='V8.1.12-demo' AND NULLIF(current_setting('rumo.identity_issuer',true),'') IS NULL)
                     OR EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=v.id AND e.issuer=current_setting('rumo.identity_issuer',true)))) END,
            'cycleHistoryAvailable',EXISTS(SELECT FROM menu WHERE code='auditoria') AND EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id AND e.issuer=current_setting('rumo.identity_issuer',true)),'documentsAvailable',EXISTS(SELECT FROM menu WHERE code='fiscal'),'preliminaryAvailable',EXISTS(SELECT FROM menu WHERE code='inventario'),'canWrite',rumo.contract_access(c.organization_id) IN ('active','warning'),
            'journeyAvailable',EXISTS(SELECT FROM menu WHERE code='v7journey'),
            'evidenceAvailable',EXISTS(SELECT FROM menu WHERE code='evidencias'),
            'journey',CASE WHEN EXISTS(SELECT FROM menu WHERE code='v7journey') THEN
                (SELECT jsonb_build_object('done',j.done,'total',j.total,'next',j.next,'coordinator',r.coordinator,'coordinationRevision',r.coordination_revision,
                     'assignedToMe',EXISTS(SELECT FROM rumo.journey_assignments a WHERE a.cycle_id=j.cycle_id AND a.activity=j.next->>'id' AND a.account_id=$1))
                 FROM rumo.journey_summaries j JOIN rumo.journeys r ON r.cycle_id=j.cycle_id WHERE j.cycle_id=c.id) END,
            'plan',(SELECT ` + planSummaryJSON + ` FROM rumo.plan_summaries ps WHERE ps.cycle_id=c.id AND EXISTS(SELECT FROM menu WHERE code='plano')),
            'hasReport',c.status='closed' AND EXISTS(
                SELECT 1 FROM rumo.cycle_assessments ca JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
                WHERE ca.organization_id=c.organization_id AND ca.cycle_id=c.id AND ca.result->>'notice'='` + companyAlert + `'
                AND e.issuer=current_setting('rumo.identity_issuer',true) AND e.package_digest=c.scope_snapshot->'instrument'->>'packageDigest'),
            'resultsReleased',EXISTS(SELECT FROM rumo.cycle_releases rel WHERE rel.cycle_id=c.id AND rel.kind='survey_results' AND rel.revoked_at IS NULL),
            'matrixLinkAvailable',(SELECT count(*)=2 FROM menu WHERE code IN ('resultados','inventario'))
                AND c.status='closed' AND c.scope_snapshot->>'method'='` + nativeMethodVersion + `'
                AND EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id
                    AND e.issuer=current_setting('rumo.identity_issuer',true) AND e.package_digest=c.scope_snapshot->'instrument'->>'packageDigest'),
            'matrixReleased',EXISTS(SELECT FROM rumo.cycle_releases rel WHERE rel.cycle_id=c.id AND rel.kind='risk_matrix' AND rel.revoked_at IS NULL))
        FROM rumo.cycles c WHERE c.organization_id=$2 AND c.id=$3 AND c.mode='official' AND EXISTS(` + clientScope + `)`
