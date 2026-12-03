//go:build rumo_demo

package main

import (
	"encoding/json"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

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
	in, ok := readPathwayRecord(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return storePathway(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) uploadAEP(w http.ResponseWriter, r *http.Request) {
	in, ok := readAEPOriginal(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return storeAEP(ctx, tx, ac, in)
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
