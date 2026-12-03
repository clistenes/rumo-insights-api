//go:build rumo_demo

package main

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func validReviewText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}

type riskReview struct {
	ScopeName     string    `json:"scopeName" db:"-"`
	Sector        string    `json:"sector"`
	Hazard        string    `json:"hazard"`
	Revision      int       `json:"revision"`
	Level         string    `json:"level"`
	Source        string    `json:"source"`
	Justification string    `json:"justification"`
	Evidence      string    `json:"evidence"`
	Author        string    `json:"author"`
	At            time.Time `json:"at"`
}

func loadReviews(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, history bool) ([]riskReview, error) {
	rows, err := tx.Query(ctx, `SELECT COALESCE(r.sector_id::text,''),r.hazard,r.revision,r.level,r.source,
        r.justification,r.evidence_ref,p.name,r.reviewed_at FROM rumo.risk_reviews r
        JOIN rumo.accounts a ON a.id=r.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE r.cycle_id=$1 AND ($2 OR NOT EXISTS (
            SELECT 1 FROM rumo.risk_reviews newer WHERE newer.cycle_id=r.cycle_id
            AND newer.sector_id IS NOT DISTINCT FROM r.sector_id AND newer.hazard=r.hazard AND newer.revision>r.revision
        )) ORDER BY r.id DESC`, cycle, history)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[riskReview])
}

func (api demoAPI) reviewRisk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sector, Hazard, Level, Source, Justification, Evidence string
		Revision                                               int
	}
	if !readLimitedJSON(w, r, &in, 32768) {
		return
	}
	levels := []string{"Baixo", "Moderado", "Alto", "Crítico"}
	to := slices.Index(levels, in.Level)
	if to < 0 || in.Revision < 0 || !slices.Contains([]string{"Observação direta", "Entrevista", "Análise documental", "Outra fonte técnica"}, in.Source) ||
		!validReviewText(in.Justification, 2000) || !validReviewText(in.Evidence, 2000) {
		http.Error(w, "Informe nível, fonte, justificativa e referência da evidência.", 400)
		return
	}
	ctx := r.Context()
	err := api.withAssessment(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		calc, err := ensureAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		var target *risk
		for _, s := range calc.Scopes {
			if s.ID == in.Sector {
				for i := range s.Risks {
					if s.Risks[i].Name == in.Hazard {
						target = &s.Risks[i]
						break
					}
				}
			}
		}
		if target == nil {
			return pgx.ErrNoRows
		}
		from := slices.Index(levels, target.Level)
		if to < from && (target.UnderReview || from-to > 1 || (in.Source != "Observação direta" && in.Source != "Entrevista")) {
			return cycleError("Redução incompatível com o cálculo original, a fonte ou o encaminhamento obrigatório.")
		}
		var current int
		err = tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.risk_reviews WHERE cycle_id=$1
            AND sector_id IS NOT DISTINCT FROM NULLIF($2::text,'')::uuid AND hazard=$3`, ac.cycle, in.Sector, in.Hazard).Scan(&current)
		if err != nil {
			return err
		}
		if current != in.Revision {
			return cycleError("A revisão mudou. Consulte novamente antes de salvar.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.risk_reviews(cycle_id,sector_id,hazard,revision,level,source,justification,evidence_ref,author_id)
            VALUES($1,NULLIF($2::text,'')::uuid,$3,$4,$5,$6,$7,$8,$9)`, ac.cycle, in.Sector, in.Hazard, current+1, in.Level, in.Source, in.Justification, in.Evidence, ac.actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycle_releases SET revoked_at=clock_timestamp() WHERE cycle_id=$1 AND kind='risk_matrix' AND revoked_at IS NULL`, ac.cycle)
		if err != nil {
			return err
		}
		// The client can read generic cycle history before a matrix is released.
		return recordAssessmentEvent(ctx, tx, ac, "matrix.reviewed", json.RawMessage("{}"))
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func actionID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "actionID")) != nil {
		http.Error(w, "Identificador de ação inválido.", 400)
		return id, false
	}
	return id, true
}

func (api demoAPI) updateReportAction(w http.ResponseWriter, r *http.Request) {
	id, ok := actionID(w, r)
	if !ok {
		return
	}
	var in struct {
		Responsible, Measure string
		Revision             int
		Complete             bool
		Evidence             *struct {
			Name string
			Data []byte
		}
	}
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return
	}
	in.Responsible = strings.TrimSpace(in.Responsible)
	in.Measure = strings.TrimSpace(in.Measure)
	if in.Revision < 1 || !validReviewText(in.Responsible, 200) || !validReviewText(in.Measure, 2000) || in.Complete != (in.Evidence != nil) {
		http.Error(w, "Informe responsável e medida. Para concluir, anexe uma evidência.", 400)
		return
	}
	var data []byte
	var name *string
	if file := in.Evidence; file != nil {
		if len(file.Data) == 0 || len(file.Data) > 4<<20 || !validReviewText(file.Name, 200) || strings.ContainsAny(file.Name, "/\\\r\n") || filepath.Base(file.Name) != file.Name {
			http.Error(w, "Informe uma evidência com nome válido e até 4 MiB.", 400)
			return
		}
		data = file.Data
		name = &file.Name
	}
	ctx := r.Context()
	err := api.withAssessment(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.client {
			return pgx.ErrNoRows
		}
		var revision int
		var prior json.RawMessage
		var done bool
		err := tx.QueryRow(ctx, `SELECT revision,completed_at IS NOT NULL,jsonb_build_object('responsible',responsible,'measure',measure) FROM rumo.report_actions
            WHERE id=$1 AND organization_id=$2 AND cycle_id=$3 FOR UPDATE`, id, ac.org, ac.cycle).Scan(&revision, &done, &prior)
		if err != nil {
			return err
		}
		if done || revision != in.Revision {
			return cycleError("A ação já foi concluída ou alterada. Atualize a consulta.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.report_actions SET responsible=$2,measure=$3,evidence_name=$4,evidence=$5,
            completed_at=CASE WHEN $6 THEN clock_timestamp() END, completed_by=CASE WHEN $6 THEN $7::uuid END,
            revision=revision+1 WHERE id=$1`, id, in.Responsible, in.Measure, name, data, in.Complete, ac.actor)
		if err != nil {
			return err
		}
		event := "report_action.updated"
		if in.Complete {
			event = "report_action.completed"
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,$3,'report_action',$4,jsonb_build_object('previous',$5::jsonb,'current',$6::jsonb,'revision',$7::integer))`,
			ac.org, ac.actor, event, id, prior, map[string]any{"responsible": in.Responsible, "measure": in.Measure, "evidence": name}, revision+1)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, event, map[string]string{"actionId": id.String()})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) actionEvidence(w http.ResponseWriter, r *http.Request) {
	id, ok := actionID(w, r)
	if !ok {
		return
	}
	var name string
	var data []byte
	err := api.withAssessment(w, r, func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT evidence_name,evidence FROM rumo.report_actions WHERE
            id=$1 AND organization_id=$2 AND cycle_id=$3 AND completed_at IS NOT NULL`, id, ac.org, ac.cycle).Scan(&name, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
