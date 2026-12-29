package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"path"
	"slices"
	"strconv"
	"strings"
)

const portableCycleSnapshot = `SELECT c.id::text,c.name,extract(year FROM c.created_at AT TIME ZONE 'America/Fortaleza')::int,
    jsonb_build_object('status',c.status,'created',c.created_at,'opened',c.opened_at,'closed',c.closed_at,
    'purpose',c.purpose,'instrumentId',v.id,'instrument',i.name,'instrumentVersion',v.version,
    'selection',COALESCE(c.scope_snapshot->'selection',c.settings->'scope'),'structure',CASE WHEN c.scope_snapshot IS NULL THEN rumo.cycle_structure(c.id) ELSE c.scope_snapshot->'structure' END,'matrixSize',c.matrix_size,'eligible',c.eligible_count,'sectors',COALESCE(c.scope_snapshot->'sectors',` + cycleSectorSnapshot + `),
    'method',COALESCE(a.method_version,c.scope_snapshot->>'method'),'journeyEdition',(SELECT revision FROM rumo.active_journey_editions WHERE edition_id=c.journey_edition),
    'participation',jsonb_build_object('completed',(SELECT count(*) FROM rumo_survey.submissions WHERE cycle_id=c.id AND organization_id=c.organization_id),
        'eligible',c.eligible_count),
    'plan',(SELECT to_jsonb(ps)-'organization_id'-'cycle_id' FROM rumo.plan_summaries ps WHERE ps.cycle_id=c.id),
    'decisions',ARRAY(SELECT jsonb_build_object('measure',measure_id,'revision',revision,'decision',decision,'title',title,'reason',justification,'at',recorded_at)
        FROM rumo.prevention_decisions WHERE recorded_cycle_id=c.id ORDER BY measure_id,revision),
    'planOpinions',ARRAY(SELECT jsonb_build_object('measure',measure_id,'revision',revision,'stage',stage,'title',title,'reason',rationale,
        'at',recorded_at,'decisionRevision',decision_revision,'hazards',hazards) FROM rumo.plan_opinions WHERE cycle_id=c.id ORDER BY measure_id,revision),
    'measureHazards',ARRAY(SELECT jsonb_build_object('measure',measure_id,'preliminary',preliminary_id,'revision',decision_revision)
        FROM rumo.prevention_hazard_links WHERE cycle_id=c.id ORDER BY measure_id,decision_revision,preliminary_id),
    'executions',ARRAY(SELECT jsonb_build_object('measure',u.measure_id,'execution',u.execution_id,'revision',u.revision,'scope',e.scope_name,'sector',e.sector_id,'status',u.status,
        'planned',u.planned_start,'due',u.due_date,'reason',u.reason,'resources',u.resources,'start',u.actual_start,'finish',u.actual_finish,'at',u.updated_at)
        FROM rumo.execution_updates u JOIN rumo.prevention_executions e ON (e.organization_id,e.measure_id,e.id)=(u.organization_id,u.measure_id,u.execution_id) WHERE u.cycle_id=c.id ORDER BY u.measure_id,u.execution_id,u.revision),
    'targets',ARRAY(SELECT jsonb_build_object('measure',measure_id,'revision',revision,'indicator',indicator,'baseline',baseline,'target',target,'due',due,'at',recorded_at)
        FROM rumo.measure_targets WHERE cycle_id=c.id ORDER BY measure_id,revision),
    'observations',ARRAY(SELECT jsonb_build_object('measure',measure_id,'id',id,'targetRevision',target_revision,'observed',observed,'quantitative',quantitative,
        'qualitative',qualitative,'participation',participation,'at',recorded_at) FROM rumo.measure_observations WHERE cycle_id=c.id ORDER BY measure_id,id),
    'reviews',ARRAY(SELECT jsonb_build_object('measure',measure_id,'observation',observation_id,'revision',revision,'outcome',outcome,'rationale',rationale,'at',recorded_at)
        FROM rumo.measure_effect_reviews WHERE cycle_id=c.id ORDER BY measure_id,observation_id,revision)),
    a.cycle_id IS NOT NULL AND EXISTS(SELECT FROM rumo.cycle_releases cr WHERE cr.cycle_id=c.id AND cr.revoked_at IS NULL)
    FROM rumo.cycles c JOIN rumo.instrument_versions v ON v.id=c.instrument_version_id JOIN rumo.instruments i ON i.id=v.instrument_id
    LEFT JOIN rumo.cycle_assessments a ON a.cycle_id=c.id WHERE c.organization_id=$1 AND c.id=$2 AND mode='official'`

// For generated documents the release and publication predicates match direct download.
// The remaining file kinds are operational evidence available to the client administrator.
func portableOriginals(visible string) string {
	return `SELECT d.kind,d.id::text,d.version,d.title,f.format,f.name,f.media_type,d.created_at,
    (SELECT p.name FROM rumo.accounts a JOIN rumo.people p ON p.id=a.person_id WHERE a.id=d.author_id),
    ARRAY(SELECT l.source_id::text FROM rumo.document_sources l JOIN rumo.cycle_documents sd ON (sd.id,sd.cycle_id)=(l.source_id,l.cycle_id)
          WHERE l.cycle_id=d.cycle_id AND l.document_id=d.id AND ` + strings.ReplaceAll(visible, "d.", "sd.") + ` ORDER BY l.source_id), f.content
    FROM rumo.cycle_documents d JOIN rumo.document_originals f ON (f.cycle_id,f.document_id)=(d.cycle_id,d.id)
    WHERE d.cycle_id=$1 AND ` + visible + `
    UNION ALL SELECT 'journey_evidence',e.id::text,1,e.name,'original',e.name,'application/octet-stream',e.uploaded_at,p.name,
        ARRAY(SELECT l.activity FROM rumo.journey_evidence_links l WHERE l.cycle_id=e.cycle_id AND l.evidence_id=e.id ORDER BY l.activity),e.content
        FROM rumo.journey_evidence e JOIN rumo.accounts a ON a.id=e.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE e.cycle_id=$1 AND EXISTS(SELECT FROM rumo.journey_evidence_links l WHERE l.cycle_id=e.cycle_id AND l.evidence_id=e.id)
    UNION ALL SELECT 'committee',s.id::text,1,'Resumo do programa','pdf','resumo-do-programa.pdf','application/pdf',s.generated_at,p.name,ARRAY[]::text[],s.pdf
        FROM rumo.program_summaries s JOIN rumo.accounts a ON a.id=s.generated_by JOIN rumo.people p ON p.id=a.person_id WHERE s.cycle_id=$1
    UNION ALL SELECT 'execution_evidence',u.execution_id::text,u.revision,u.proof_name,'original',u.proof_name,'application/octet-stream',u.updated_at,p.name,ARRAY[u.measure_id::text],u.proof
        FROM rumo.execution_updates u JOIN rumo.accounts a ON a.id=u.author_id JOIN rumo.people p ON p.id=a.person_id WHERE u.cycle_id=$1 AND u.proof IS NOT NULL
    UNION ALL SELECT 'monitoring_evidence',o.id::text,1,o.evidence_name,'original',o.evidence_name,'application/octet-stream',o.recorded_at,p.name,ARRAY[o.measure_id::text],o.evidence
        FROM rumo.measure_observations o JOIN rumo.accounts a ON a.id=o.author_id JOIN rumo.people p ON p.id=a.person_id WHERE o.cycle_id=$1 AND o.evidence IS NOT NULL
    UNION ALL SELECT 'action_evidence',ra.id::text,ra.revision,ra.evidence_name,'original',ra.evidence_name,'application/octet-stream',ra.completed_at,p.name,ARRAY[]::text[],ra.evidence
        FROM rumo.report_actions ra JOIN rumo.accounts a ON a.id=ra.completed_by JOIN rumo.people p ON p.id=a.person_id WHERE ra.cycle_id=$1 AND ra.evidence IS NOT NULL`
}

func exportPortableCycle(ctx context.Context, tx pgx.Tx, ac assessmentAccess, z *zip.Writer, total, count *int, modules []string) (portableCycle, error) {
	c := portableCycle{Files: []portableFile{}}
	var released bool
	err := tx.QueryRow(ctx, portableCycleSnapshot, ac.org, ac.cycle).Scan(&c.ID, &c.Name, &c.Year, &c.Snapshot, &released)
	if err != nil {
		return c, err
	}
	available := func(code string) bool { return modules == nil || slices.Contains(modules, code) }
	assessmentAllowed := available("resultados") && available("inventario")
	visible := documentVisible
	if modules != nil {
		visible = individualDocumentVisible
		var snapshot map[string]json.RawMessage
		if err = json.Unmarshal(c.Snapshot, &snapshot); err != nil {
			return c, err
		}
		for module, fields := range map[string][]string{"plano": {"plan", "decisions", "executions"}, "v7monitor": {"targets", "observations", "reviews"}, "ciclo": {"participation"}, "empresa": {"structure"}} {
			if !available(module) {
				for _, field := range fields {
					delete(snapshot, field)
				}
			}
		}
		c.Snapshot, err = json.Marshal(snapshot)
		if err != nil {
			return c, err
		}
	}
	if released && assessmentAllowed {
		c.Assessment = new(assessmentView)
		if err = loadAssessmentView(ctx, tx, ac, c.Assessment); err != nil {
			return c, err
		}
	}
	rows, err := tx.Query(ctx, portableOriginals(visible), ac.cycle)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var f portableFile
		var format string
		var data []byte
		if err = rows.Scan(&f.Kind, &f.ID, &f.Revision, &f.Title, &format, &f.Name, &f.Media, &f.At, &f.Author, &f.Links, &data); err != nil {
			return c, err
		}
		module := map[string]string{"journey_evidence": "v7journey", "committee": "v8dashboard", "execution_evidence": "plano", "monitoring_evidence": "v7monitor"}[f.Kind]
		if module != "" && !available(module) || f.Kind == "action_evidence" && !assessmentAllowed {
			continue
		}
		*total += len(data)
		*count++
		if *total > portableMaxBytes || *count > portableMaxFiles {
			return c, cycleError("O pacote excede o limite de arquivos ou de tamanho. Selecione menos ciclos.")
		}
		prefix := path.Join(strconv.Itoa(c.Year), c.ID, f.Kind)
		if f.Kind == "execution_evidence" || f.Kind == "monitoring_evidence" {
			prefix = path.Join(prefix, f.Links[0])
		}
		ext := strings.ToLower(path.Ext(f.Name))
		if len(ext) > 12 || strings.ContainsAny(ext, "/\\") {
			ext = ""
		}
		f.Entry = path.Join(prefix, f.ID, fmt.Sprintf("v%d-%s%s", f.Revision, format, ext))
		f.SHA256 = digest(data)
		f.Size = len(data)
		if err = zipEntry(z, f.Entry, data); err != nil {
			return c, err
		}
		c.Files = append(c.Files, f)
	}
	return c, rows.Err()
}
