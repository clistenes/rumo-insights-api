package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type reportRevision struct {
	Revision  int
	Version   int
	State     string
	Narrative editorialContent
	Snapshot  reportContent
	Releases  []pgtype.UUID
}

const validReportCredential = ` FROM rumo.report_credentials c WHERE organization_id=$1 AND account_id=$2 AND valid_from<=statement_timestamp()
    AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>statement_timestamp())`

func (api assessmentHTTP) reportDesk(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		return tx.QueryRow(r.Context(), `SELECT jsonb_build_object('canSign',EXISTS(SELECT 1`+validReportCredential+`),
            'reports',COALESCE((SELECT jsonb_agg(jsonb_build_object('kind',rr.kind,'version',rr.version,'revision',rr.revision,'state',rr.state,
            'narrative',rr.narrative,'preview',rr.snapshot,'author',p.name,'at',rr.recorded_at,'document',rr.document_id,
            'publicationRevision',COALESCE(pub.revision,0),'published',COALESCE(pub.published,false)) ORDER BY rr.kind,rr.revision DESC)
            FROM rumo.report_revisions rr JOIN rumo.accounts a ON a.id=rr.author_id JOIN rumo.people p ON p.id=a.person_id
            LEFT JOIN LATERAL (SELECT revision,published FROM rumo.report_publications WHERE cycle_id=rr.cycle_id AND document_id=rr.document_id ORDER BY revision DESC LIMIT 1) pub ON true
            WHERE rr.cycle_id=$3),'[]'))`, ac.org, ac.actor, ac.cycle).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func activeReportSources(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, releases []pgtype.UUID) error {
	var all bool
	err := tx.QueryRow(ctx, `SELECT count(*)=cardinality($2::uuid[]) FROM rumo.cycle_releases WHERE cycle_id=$1 AND id=ANY($2) AND revoked_at IS NULL`, cycle, releases).Scan(&all)
	if err == nil && !all {
		return cycleError("Uma liberação da base mudou. Atualize a redação antes de prosseguir.")
	}
	return err
}

func signReport(ctx context.Context, tx pgx.Tx, ac assessmentAccess, kind string, rev reportRevision) (pgtype.UUID, pgtype.UUID, error) {
	var credential, id pgtype.UUID
	var name, label, at, editor, analyst string
	err := tx.QueryRow(ctx, `SELECT c.id,c.label,(SELECT p.name FROM rumo.people p JOIN rumo.accounts a ON a.person_id=p.id WHERE a.id=$2),
        gen_random_uuid(),to_char(statement_timestamp() AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI'),
        (SELECT p.name FROM rumo.report_revisions r JOIN rumo.accounts a ON a.id=r.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE r.cycle_id=$3 AND r.kind=$4 AND r.version=$5 AND r.state='draft' ORDER BY r.revision DESC LIMIT 1),
        (SELECT p.name FROM rumo.report_revisions r JOIN rumo.accounts a ON a.id=r.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE r.cycle_id=$3 AND r.kind=$4 AND r.version=$5 AND r.state='approved' ORDER BY r.revision DESC LIMIT 1)`+validReportCredential+` ORDER BY valid_from DESC,c.id LIMIT 1 FOR SHARE OF c`,
		ac.org, ac.actor, ac.cycle, kind, rev.Version).Scan(&credential, &label, &name, &id, &at, &editor, &analyst)
	if err != nil {
		return credential, id, err
	}
	var images []reportImage
	if rev.Snapshot.Brand != nil {
		images, err = rev.Snapshot.Brand.images(ctx, tx, rev.Snapshot.Organization)
		if err != nil {
			return credential, id, err
		}
	}
	formats, err := renderReport(rev.Snapshot, rev.Version, name, label, at, editor, analyst, images)
	if err != nil {
		return credential, id, err
	}
	details := map[string]any{"report": rev.Snapshot, "signer": name, "editor": editor, "analyst": analyst, "credential": label, "signedAt": at, "state": "signed"}
	err = saveDocument(ctx, tx, ac, id, kind, reportTitles[kind], 0, nil, details, formats)
	if err != nil {
		return credential, id, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.document_release_dependencies(cycle_id,document_id,release_id) SELECT $1,$2,unnest($3::uuid[])`, ac.cycle, id, rev.Releases)
	return credential, id, err
}

func (api assessmentHTTP) changeReport(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	var in struct {
		Revision  int
		Operation string
		Narrative editorialContent
	}
	if reportTitles[kind] == "" {
		http.NotFound(w, r)
		return
	}
	if !readLimitedJSON(w, r, &in, 256<<10) {
		return
	}
	for _, v := range []string{in.Narrative.Analysis, in.Narrative.Priorities, in.Narrative.Next, in.Narrative.Listening} {
		if v != "" && !validReviewText(strings.TrimSpace(v), 12000) {
			http.Error(w, "Revise o texto da seção.", 400)
			return
		}
	}
	ctx := r.Context()
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		var rev reportRevision
		err := tx.QueryRow(ctx, `SELECT revision,version,state,narrative,snapshot,release_ids FROM rumo.report_revisions WHERE cycle_id=$1 AND kind=$2 ORDER BY revision DESC LIMIT 1`, ac.cycle, kind).
			Scan(&rev.Revision, &rev.Version, &rev.State, &rev.Narrative, &rev.Snapshot, &rev.Releases)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if rev.Revision != in.Revision {
			return cycleError("A redação foi alterada. Consulte a revisão atual.")
		}
		var credential, document pgtype.UUID
		switch in.Operation {
		case "save":
			if rev.State == "" || rev.State == "signed" {
				rev.Version++
			}
			rev.Narrative = in.Narrative
			rev.Snapshot, rev.Releases, err = makeReportContent(ctx, tx, ac, kind, rev.Narrative)
			if err != nil {
				return err
			}
			rev.State = "draft"
		case "review", "approve", "sign":
			expected := map[string]string{"review": "draft", "approve": "review", "sign": "approved"}
			if expected[in.Operation] != rev.State {
				return cycleError("A etapa editorial foi alterada. Confira o histórico.")
			}
			if err = activeReportSources(ctx, tx, ac.cycle, rev.Releases); err != nil {
				return err
			}
			rev.State = map[string]string{"review": "review", "approve": "approved", "sign": "signed"}[in.Operation]
			if in.Operation == "sign" {
				credential, document, err = signReport(ctx, tx, ac, kind, rev)
				if err != nil {
					return err
				}
			}
		default:
			return cycleError("Etapa editorial desconhecida.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.report_revisions(organization_id,cycle_id,kind,revision,version,state,narrative,snapshot,release_ids,author_id,credential_id,document_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, ac.org, ac.cycle, kind, rev.Revision+1, rev.Version, rev.State, rev.Narrative, rev.Snapshot, rev.Releases, ac.actor, credential, document)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "report."+rev.State, map[string]any{"kind": kind, "version": rev.Version, "revision": rev.Revision + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api assessmentHTTP) publishReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Document pgtype.UUID
		Revision int
		Publish  bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		var revision int
		var last bool
		var releases []pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT rr.release_ids,COALESCE(p.revision,0),COALESCE(p.published,false) FROM rumo.report_revisions rr LEFT JOIN LATERAL
            (SELECT revision,published FROM rumo.report_publications WHERE cycle_id=rr.cycle_id AND document_id=rr.document_id ORDER BY revision DESC LIMIT 1)p ON true
            WHERE rr.cycle_id=$1 AND rr.document_id=$2 AND rr.state='signed'`, ac.cycle, in.Document).Scan(&releases, &revision, &last)
		if err != nil {
			return err
		}
		if in.Revision != revision {
			return cycleError("A disponibilização mudou. Confira a versão.")
		}
		if last == in.Publish {
			return nil
		}
		if in.Publish {
			if err = activeReportSources(ctx, tx, ac.cycle, releases); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.report_publications(cycle_id,document_id,revision,published,actor_id) VALUES($1,$2,$3,$4,$5)`,
			ac.cycle, in.Document, revision+1, in.Publish, ac.actor)
		if err != nil {
			return err
		}
		if in.Publish {
			if err = enqueueNotice(ctx, tx, ac.org, "relatorio", in.Document.String(), "Um relatório assinado foi disponibilizado aos perfis autorizados.", nil); err != nil {
				return err
			}
		}
		return recordAssessmentEvent(ctx, tx, ac, "report.publication", map[string]any{"id": in.Document, "published": in.Publish, "revision": revision + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api assessmentHTTP) reportRoutes(r chi.Router) {
	const path = "/organizations/{id}/cycles/{cycleID}"
	r.Get(path+"/reports", api.reportDesk)
	r.Post(path+"/reports/publication", api.publishReport)
	r.Post(path+"/reports/{kind}", api.changeReport)
	r.Get(path+"/feedback", api.feedbackOptions)
	r.Post(path+"/feedback", api.editFeedback)
}
