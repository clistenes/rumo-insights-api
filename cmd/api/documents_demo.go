//go:build rumo_demo

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Used in the directory, preview and original download. A previously issued
// matrix product inherits revocation of the specific release that authorized it.
const documentVisible = `(d.release_id IS NULL OR EXISTS(SELECT FROM rumo.cycle_releases cr
    WHERE cr.id=d.release_id AND cr.organization_id=d.organization_id AND cr.cycle_id=d.cycle_id AND cr.revoked_at IS NULL)) AND NOT EXISTS (SELECT FROM rumo.document_release_dependencies dep
    JOIN rumo.cycle_releases cr ON cr.id=dep.release_id WHERE dep.cycle_id=d.cycle_id AND dep.document_id=d.id
    AND (cr.revoked_at IS NOT NULL OR cr.cycle_id<>d.cycle_id OR cr.organization_id<>d.organization_id))
    AND (d.kind NOT IN ('technical_report','executive_report') OR COALESCE((SELECT pub.published FROM rumo.report_publications pub
       WHERE pub.cycle_id=d.cycle_id AND pub.document_id=d.id ORDER BY revision DESC LIMIT 1),false))`

func (api demoAPI) documents(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.withWorkingCycle(w, r, workRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `WITH paths AS (
            SELECT e.revision,e.pathway,e.grounds,p.name AS author,e.recorded_at AS at FROM rumo.document_pathways e
            JOIN rumo.accounts a ON a.id=e.actor_id JOIN rumo.people p ON p.id=a.person_id WHERE e.organization_id=$1 AND e.cycle_id=$2
        ) SELECT jsonb_build_object('pathway',(SELECT to_jsonb(p) FROM paths p ORDER BY revision DESC LIMIT 1),
            'history',COALESCE((SELECT jsonb_agg(to_jsonb(p) ORDER BY revision DESC) FROM paths p),'[]'),
            'documents',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',d.id,'title',d.title,'kind',d.kind,'version',d.version,
                'pathwayRevision',d.pathway_revision,'at',d.created_at,'author',p.name,'details',d.projection,
                'formats',(SELECT jsonb_agg(jsonb_build_object('format',f.format,'name',f.name,'sha256',f.sha256,'size',octet_length(f.content))
                    ORDER BY f.format) FROM rumo.document_originals f WHERE f.cycle_id=d.cycle_id AND f.document_id=d.id))
                ORDER BY d.created_at DESC,d.id) FROM rumo.cycle_documents d JOIN rumo.accounts a ON a.id=d.author_id
                JOIN rumo.people p ON p.id=a.person_id WHERE d.organization_id=$1 AND d.cycle_id=$2 AND `+documentVisible+`),'[]'),
            'matrixReleased',EXISTS(SELECT FROM rumo.cycle_releases cr WHERE cr.cycle_id=$2 AND cr.kind='risk_matrix' AND cr.revoked_at IS NULL))`,
			ac.org, ac.cycle).Scan(&data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, data, nil)
}

func (api demoAPI) documentPathway(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pathway, Grounds string
		Revision         int
	}
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	in.Grounds = strings.TrimSpace(in.Grounds)
	if in.Revision < 0 || (in.Pathway != "pgr" && in.Pathway != "dispensa") || (in.Pathway == "dispensa" && in.Grounds == "") ||
		(in.Grounds != "" && !validReviewText(in.Grounds, 2000)) {
		http.Error(w, "Informe o enquadramento e registre o fundamento quando houver dispensa.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var rev int
		err := tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.document_pathways WHERE cycle_id=$1`, ac.cycle).Scan(&rev)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("O enquadramento mudou. Confira a revisão atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_pathways(organization_id,cycle_id,revision,pathway,grounds,actor_id) VALUES($1,$2,$3,$4,$5,$6)`,
			ac.org, ac.cycle, rev+1, in.Pathway, in.Grounds, ac.actor)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "document.pathway_recorded", map[string]int{"revision": rev + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type documentFormat struct {
	Key, Name, Media string
	Bytes            []byte
}

func saveDocument(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID, kind, title string, pathRevision int, release *pgtype.UUID, projection any, formats []documentFormat) error {
	var version int
	err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM rumo.cycle_documents WHERE cycle_id=$1 AND kind=$2`, ac.cycle, kind).Scan(&version)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_documents(organization_id,cycle_id,id,kind,title,version,pathway_revision,release_id,projection,author_id)
        VALUES($1,$2,$3,$4,$5,$6,NULLIF($7::int,0),$8,$9,$10)`, ac.org, ac.cycle, id, kind, title, version, pathRevision, release, projection, ac.actor)
	if err != nil {
		return err
	}
	for _, f := range formats {
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_originals(cycle_id,document_id,format,name,media_type,content) VALUES ($1,$2,$3,$4,$5,$6)`, ac.cycle, id, f.Key, f.Name, f.Media, f.Bytes)
		if err != nil {
			return err
		}
	}
	return recordAssessmentEvent(ctx, tx, ac, "document.original_stored", map[string]any{"id": id.String(), "kind": kind, "version": version})
}

func linkDocumentSource(ctx context.Context, tx pgx.Tx, cycle, id, source pgtype.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.document_sources(cycle_id,document_id,source_id) VALUES($1,$2,$3)`, cycle, id, source)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.document_release_dependencies(cycle_id,document_id,release_id)
        SELECT cycle_id,$2,release_id FROM rumo.document_release_dependencies WHERE cycle_id=$1 AND document_id=$3`, cycle, id, source)
	return err
}

func checkPathVersion(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, requested int) (string, error) {
	var latest int
	var pathway string
	err := tx.QueryRow(ctx, `SELECT revision,pathway FROM rumo.document_pathways WHERE cycle_id=$1 ORDER BY revision DESC LIMIT 1`, cycle).Scan(&latest, &pathway)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", cycleError("Registre o enquadramento documental deste ciclo.")
	}
	if err != nil {
		return "", err
	}
	if requested != latest {
		return "", cycleError("O enquadramento foi alterado. Consulte a versão atual.")
	}
	return pathway, nil
}

func (api demoAPI) uploadAEP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID              pgtype.UUID
		PathwayRevision int
		Title           string
		File            privateAttachment
	}
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if !in.ID.Valid || !validReviewText(in.Title, 200) || !in.File.valid() {
		http.Error(w, "Informe o título e anexe o original da AEP com até 4 MiB.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var same bool
		hash := sha256.Sum256(in.File.Data)
		err := tx.QueryRow(ctx, `SELECT d.kind='aep' AND d.title=$3 AND d.pathway_revision=$4 AND d.author_id=$5
            AND EXISTS(SELECT FROM rumo.document_originals f WHERE f.document_id=d.id AND f.cycle_id=d.cycle_id AND f.name=$6 AND f.sha256=$7)
            FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.id=$2`,
			ac.cycle, in.ID, in.Title, in.PathwayRevision, ac.actor, in.File.Name, hex.EncodeToString(hash[:])).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O identificador já pertence a outro documento.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		pathway, err := checkPathVersion(ctx, tx, ac.cycle, in.PathwayRevision)
		if err != nil {
			return err
		}
		return saveDocument(ctx, tx, ac, in.ID, "aep", in.Title, in.PathwayRevision, nil, map[string]string{"pathway": pathway},
			[]documentFormat{{Key: "original", Name: in.File.Name, Media: "application/octet-stream", Bytes: in.File.Data}})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) documentOriginal(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "docID")) != nil {
		http.Error(w, "Identificador inválido.", 400)
		return
	}
	var f documentFormat
	err := api.withWorkingCycle(w, r, workRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT f.name,f.media_type,f.content FROM rumo.cycle_documents d JOIN rumo.document_originals f ON f.document_id=d.id AND f.cycle_id=d.cycle_id
            WHERE d.organization_id=$1 AND d.cycle_id=$2 AND d.id=$3 AND f.format=$4 AND `+documentVisible,
			ac.org, ac.cycle, id, chi.URLParam(r, "format")).Scan(&f.Name, &f.Media, &f.Bytes)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", f.Media)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(f.Bytes)
}
