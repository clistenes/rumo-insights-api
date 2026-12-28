package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

var listeningSources = []string{"Respostas abertas", "Entrevista", "Observação", "Grupo de discussão", "Análise documental"}

func loadListening(ctx context.Context, tx pgx.Tx, ac assessmentAccess) ([]listeningTheme, error) {
	assessment, err := ensureAssessment(ctx, tx, ac.cycle)
	if err != nil || len(assessment.Scopes) == 0 {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT COALESCE(sector_id::text,''),optional_answers->'open' FROM rumo_survey.submissions
        WHERE cycle_id=$1 AND organization_id=$2`, ac.cycle, ac.org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var company listeningBase
	sectors := map[string]*listeningBase{}
	for rows.Next() {
		var sector string
		var open map[string]string
		if err := rows.Scan(&sector, &open); err != nil {
			return nil, err
		}
		themes := topics(open)
		company.add(themes)
		if sector != "" {
			if sectors[sector] == nil {
				sectors[sector] = &listeningBase{}
			}
			sectors[sector].add(themes)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	themes := listeningThemes(company, sectors, assessment.Scopes)
	field, err := fieldworkThemes(ctx, tx, ac)
	if err != nil {
		return nil, err
	}
	themes = append(themes, field...)
	index := map[[3]string]*listeningTheme{}
	for i := range themes {
		index[[3]string{themes[i].Basis, themes[i].Sector, themes[i].Theme}] = &themes[i]
	}
	revisions, err := tx.Query(ctx, `SELECT DISTINCT ON (basis,sector_id,theme) basis,COALESCE(fieldwork_version,0),COALESCE(sector_id::text,''),theme,revision,synthesis,sources,released_at IS NOT NULL
        FROM rumo.listening_reviews WHERE organization_id=$1 AND cycle_id=$2 ORDER BY basis,sector_id,theme,revision DESC`, ac.org, ac.cycle)
	if err != nil {
		return nil, err
	}
	defer revisions.Close()
	for revisions.Next() {
		var saved listeningTheme
		if err := revisions.Scan(&saved.Basis, &saved.FieldVersion, &saved.Sector, &saved.Theme, &saved.Revision, &saved.Synthesis, &saved.Sources, &saved.Released); err != nil {
			return nil, err
		}
		if t := index[[3]string{saved.Basis, saved.Sector, saved.Theme}]; t != nil {
			t.Revision, t.Synthesis = saved.Revision, saved.Synthesis
			if t.Basis == "survey" {
				t.Sources = saved.Sources
			}
			t.NeedsReview = t.FieldVersion != saved.FieldVersion
			t.Released = saved.Released && !t.NeedsReview
		}
	}
	return themes, revisions.Err()
}

func (api assessmentHTTP) listening(w http.ResponseWriter, r *http.Request) {
	view := []listeningTheme{}
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		themes, err := loadListening(r.Context(), tx, ac)
		if err != nil {
			return err
		}
		for _, t := range themes {
			if ac.reviewer || t.Released {
				t.CanDraft = ac.reviewer && api.draftListening != nil && t.Sector == ""
				if !ac.reviewer && t.Basis == "fieldwork" {
					t.FieldVersion, t.People, t.FieldParticipants = 0, 0, 0
				}
				view = append(view, t)
			}
		}
		return nil
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, view, nil)
}

func (api assessmentHTTP) changeListening(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Basis, Sector, Theme, Action, Synthesis string
		FieldVersion                            int
		Revision                                int
		Sources                                 []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Basis == "" {
		in.Basis = "survey"
	}
	in.Synthesis = strings.TrimSpace(in.Synthesis)
	sources := []string{"Respostas abertas"}
	switch in.Action {
	case "review":
		if in.Synthesis == "" || utf8.RuneCountInString(in.Synthesis) > 2000 || strings.ContainsRune(in.Synthesis, 0) {
			http.Error(w, "Escreva a síntese revisada em até 2.000 caracteres.", 400)
			return
		}
		for _, source := range in.Sources {
			if !slices.Contains(listeningSources, source) {
				http.Error(w, "Fonte desconhecida.", 400)
				return
			}
			if !slices.Contains(sources, source) {
				sources = append(sources, source)
			}
		}
	case "release", "withhold":
	default:
		http.Error(w, "Operação de escuta desconhecida.", 400)
		return
	}
	ctx := r.Context()
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		themes, err := loadListening(ctx, tx, ac)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(themes, func(t listeningTheme) bool {
			return t.Basis == in.Basis && t.Sector == in.Sector && t.Theme == in.Theme
		})
		if i < 0 {
			return pgx.ErrNoRows
		}
		t := themes[i]
		if in.Revision != t.Revision || in.FieldVersion != t.FieldVersion {
			return cycleError("A síntese mudou. Atualize antes de continuar.")
		}
		if t.Basis == "fieldwork" {
			sources = t.Sources
		}
		if in.Action == "review" {
			_, err = tx.Exec(ctx, `INSERT INTO rumo.listening_reviews
                (organization_id,cycle_id,sector_id,theme,revision,synthesis,sources,author_id,basis,fieldwork_version)
                VALUES ($1,$2,NULLIF($3::text,'')::uuid,$4,$5,$6,$7,$8,$9,NULLIF($10::bigint,0))`, ac.org, ac.cycle, t.Sector, t.Theme, t.Revision+1, in.Synthesis, sources, ac.actor, t.Basis, t.FieldVersion)
			t.Revision++
		} else {
			if t.Revision == 0 || t.NeedsReview {
				return cycleError("Revise a síntese antes da liberação.")
			}
			release := in.Action == "release"
			if release == t.Released {
				return nil
			}
			_, err = tx.Exec(ctx, `UPDATE rumo.listening_reviews SET
                released_at=CASE WHEN $5 THEN clock_timestamp() END, released_by=CASE WHEN $5 THEN $6::uuid END
                WHERE cycle_id=$1 AND sector_id IS NOT DISTINCT FROM NULLIF($2::text,'')::uuid AND theme=$3 AND revision=$4 AND basis=$7`,
				ac.cycle, t.Sector, t.Theme, t.Revision, release, ac.actor, t.Basis)
		}
		if err != nil {
			return err
		}
		// The cycle timeline is also visible to the client. Keep theme, text
		// and sector out of it, including for rare or unreleased themes.
		return recordAssessmentEvent(ctx, tx, ac, "listening."+in.Action, map[string]int{"revision": t.Revision})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api assessmentHTTP) listeningRoutes(r chi.Router) {
	const path = "/organizations/{id}/cycles/{cycleID}/assessment/listening"
	r.Get(path, api.listening)
	if api.draftListening != nil {
		r.Post(path+"/draft", api.draftListening)
	}
	r.Post(path, api.changeListening)
	r.Get(path+"/fieldwork", api.fieldwork)
	r.Post(path+"/fieldwork", api.addFieldwork)
	if api.suggestFieldTheme != nil {
		r.Post(path+"/fieldwork/suggest", api.suggestFieldTheme)
	}
}
