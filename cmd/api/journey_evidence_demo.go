//go:build rumo_demo

package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type privateAttachment struct {
	Name string
	Data []byte
}

func (file privateAttachment) valid() bool {
	return len(file.Data) > 0 && len(file.Data) <= 4<<20 && validReviewText(file.Name, 200) && !strings.ContainsAny(file.Name, "/\\\r\n") && filepath.Base(file.Name) == file.Name
}
func downloadPrivate(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// Only disclose activity links the reader may open. Scope both the list and
// direct file access using the same query, including after a revocation.
const visibleJourneyLinks = `WITH visible_links AS (
    SELECT l.* FROM rumo.journey_evidence_links l JOIN rumo.journeys j ON j.cycle_id=l.cycle_id
    WHERE l.cycle_id=$1 AND ($3::boolean OR (EXISTS (
        SELECT FROM rumo.access_grants g WHERE g.account_id=$2 AND g.organization_id=j.organization_id
        AND g.role_code='journey_member' AND g.revoked_at IS NULL AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
    ) AND (j.edit_mode='all' OR EXISTS(SELECT FROM rumo.journey_assignments a
        WHERE a.cycle_id=l.cycle_id AND a.activity=l.activity AND a.account_id=$2))))
)`

func (api demoAPI) journeyFiles(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), visibleJourneyLinks+` SELECT COALESCE(jsonb_agg(jsonb_build_object(
            'id',e.id,'name',e.name,'size',octet_length(e.content),'author',p.name,'uploadedAt',e.uploaded_at,
            'activities',ARRAY(SELECT activity FROM visible_links WHERE evidence_id=e.id ORDER BY activity))
            ORDER BY e.uploaded_at DESC,e.id),'[]') FROM rumo.journey_evidence e
            JOIN rumo.accounts a ON a.id=e.author_id JOIN rumo.people p ON p.id=a.person_id
            WHERE e.cycle_id=$1 AND EXISTS(SELECT FROM visible_links l WHERE l.evidence_id=e.id)`,
			ac.cycle, ac.actor, ac.client).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, view, nil)
}

func (api demoAPI) linkJourneyFile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Activity string
		ID       pgtype.UUID
		File     *privateAttachment
	}
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return
	}
	if !in.ID.Valid || (in.File != nil && !in.File.valid()) {
		http.Error(w, "Selecione um arquivo de até 4 MiB, com nome válido, ou uma evidência existente.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, journeyWrite, in.Activity, func(tx pgx.Tx, ac assessmentAccess) error {
		if err := startJourney(ctx, tx, ac); err != nil {
			return err
		}
		if err := checkJourneyActivity(ctx, tx, ac.cycle, in.Activity); err != nil {
			return err
		}
		if in.File != nil {
			tag, err := tx.Exec(ctx, `INSERT INTO rumo.journey_evidence(cycle_id,id,name,content,author_id)
                VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, ac.cycle, in.ID, in.File.Name, in.File.Data, ac.actor)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var same bool
				err = tx.QueryRow(ctx, visibleJourneyLinks+` SELECT name=$5 AND content=$6 AND author_id=$2 FROM rumo.journey_evidence
                    WHERE cycle_id=$1 AND id=$4 AND EXISTS(SELECT FROM visible_links WHERE evidence_id=$4)`,
					ac.cycle, ac.actor, ac.client, in.ID, in.File.Name, in.File.Data).Scan(&same)
				if err != nil {
					return err
				}
				if !same {
					return cycleError("O arquivo já foi registrado com conteúdo diferente.")
				}
			}
		} else {
			var visible bool
			err := tx.QueryRow(ctx, visibleJourneyLinks+` SELECT EXISTS(SELECT FROM visible_links WHERE evidence_id=$4)`, ac.cycle, ac.actor, ac.client, in.ID).Scan(&visible)
			if err != nil {
				return err
			}
			if !visible {
				return pgx.ErrNoRows
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.journey_evidence_links(cycle_id,activity,evidence_id,linked_by)
            VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, ac.cycle, in.Activity, in.ID, ac.actor)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.evidence_linked", map[string]string{"activity": in.Activity, "evidence": in.ID.String()})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) journeyFile(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "fileID")) != nil {
		http.Error(w, "Identificador de arquivo inválido.", 400)
		return
	}
	var name string
	var data []byte
	err := api.withWorkingCycle(w, r, journeyRead, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), visibleJourneyLinks+` SELECT name,content FROM rumo.journey_evidence e
            WHERE e.cycle_id=$1 AND e.id=$4 AND EXISTS(SELECT FROM visible_links l WHERE l.evidence_id=e.id)`,
			ac.cycle, ac.actor, ac.client, id).Scan(&name, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, data)
}
