package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The participation role never receives assessmentView. In particular, the
// score snapshot also contains risks, referral data and report origins.
type individualParticipationView struct {
	participationDashboard
	Published *monitorPublications `json:"published,omitempty"`
}

type monitorPublications struct {
	Protected bool `json:"protected"`
	Scopes    []struct {
		ID         string      `json:"id,omitempty"`
		Name       string      `json:"name"`
		Base       int         `json:"base"`
		Indicators []indicator `json:"indicators"`
	} `json:"scopes,omitempty"`
	Reports []struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Version int    `json:"version"`
		Name    string `json:"name"`
	} `json:"reports,omitempty"`
}

// Both requests run inside participation's session, contract and module check.
// Require the current assignment and the exact native edition again on download.
const monitoredCycle = accessSQL + `, monitored AS (
    SELECT c.id,c.organization_id ` + assessmentCycle + ` AND c.id=$5
    AND EXISTS(SELECT FROM rumo.cycle_monitors m JOIN grants g ON g.organization_id=m.organization_id
        WHERE m.organization_id=c.organization_id AND m.cycle_id=c.id AND m.account_id=$1
        AND g.role_code='client_monitor' AND m.revoked_at IS NULL)
)`

// Visibility includes the latest publication decision, the contracted report
// module and revocation of any release used to sign this particular version.
const monitorReportSource = ` FROM monitored m
    JOIN rumo.cycle_documents d ON d.organization_id=m.organization_id AND d.cycle_id=m.id
    JOIN rumo.document_originals f ON f.cycle_id=d.cycle_id AND f.document_id=d.id
    WHERE d.kind IN ('executive_report','technical_report') AND f.format='pdf' AND f.media_type='application/pdf'
    AND EXISTS(SELECT FROM rumo.report_revisions rr WHERE rr.cycle_id=d.cycle_id AND rr.document_id=d.id
        AND rr.kind=d.kind AND rr.state='signed')
    AND ` + individualDocumentVisible

func loadMonitorPublications(ctx context.Context, tx pgx.Tx, ac assessmentAccess, issuer string, view *individualParticipationView) error {
	var published monitorPublications
	err := tx.QueryRow(ctx, monitoredCycle+`
        SELECT COALESCE(jsonb_array_length(a.result->'scopes'),0)=0,
            CASE WHEN EXISTS(SELECT FROM rumo.cycle_releases r WHERE r.organization_id=m.organization_id
                AND r.cycle_id=m.id AND r.kind='survey_results' AND r.revoked_at IS NULL) THEN a.result->'scopes' END,
            (SELECT jsonb_agg(jsonb_build_object('id',d.id,'title',d.title,'version',d.version,'name',f.name)
                ORDER BY d.created_at DESC,d.id)`+monitorReportSource+`)
        FROM monitored m JOIN rumo.cycle_assessments a ON a.cycle_id=m.id AND a.organization_id=m.organization_id`,
		ac.actor, ac.org, issuer, nativeMethodVersion, ac.cycle).Scan(&published.Protected, &published.Scopes, &published.Reports)
	if errors.Is(err, pgx.ErrNoRows) {
		// The administrator sees the regular participation view and uses the
		// assessment and document workspaces under their own permissions.
		return nil
	}
	if err != nil {
		return err
	}
	view.Published = &published
	return nil
}

func loadMonitorReport(ctx context.Context, tx pgx.Tx, ac assessmentAccess, issuer string, doc pgtype.UUID, file *documentFormat) error {
	return tx.QueryRow(ctx, monitoredCycle+` SELECT f.name,f.content`+monitorReportSource+` AND d.id=$6`,
		ac.actor, ac.org, issuer, nativeMethodVersion, ac.cycle, doc).Scan(&file.Name, &file.Bytes)
}
