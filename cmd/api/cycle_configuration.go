package main

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
	"unicode/utf8"
)

func (api accountDesk) cycleDraftAccess(r *http.Request, org, cycle pgtype.UUID, revision int, fn func(pgx.Tx, pgtype.UUID) error) error {
	ctx := r.Context()
	return api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var rev int
		var status string
		err := tx.QueryRow(ctx, accessSQL+` SELECT COALESCE((c.settings->>'revision')::int,1),c.status
            FROM rumo.cycles c WHERE c.organization_id IN (`+clientScope+`) AND c.id=$3 AND c.mode='official' AND ($5 OR `+nativeCycleInIssuer("$4")+`) FOR UPDATE OF c`, actor, org, cycle, api.issuer, api.demo).Scan(&rev, &status)
		if err != nil {
			return err
		}
		if status != "draft" || rev != revision {
			return cycleError("O ciclo mudou ou já saiu da preparação. Confira a revisão atual.")
		}
		if _, err = tx.Exec(ctx, `SELECT id FROM rumo.organizations WHERE id=$1 FOR UPDATE`, org); err != nil {
			return err
		}
		if err = requireCompanyModule(ctx, tx, org, "v7config"); err != nil {
			return err
		}
		if !api.demo {
			if err = authorizeCyclePreparation(ctx, tx, actor, org); err != nil {
				return err
			}
		}
		return fn(tx, actor)
	})
}
func (api accountDesk) configureCycle(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision            int
		ParticipationTarget *int
		ClearTarget         bool
		ClosingMessage      string
		AdditionalQuestions []string
	}
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	in.ClosingMessage = strings.TrimSpace(in.ClosingMessage)
	if in.ParticipationTarget != nil && (*in.ParticipationTarget < 1 || *in.ParticipationTarget > 100 || in.ClearTarget) {
		http.Error(w, "A meta deve ficar entre 1% e 100%.", 400)
		return
	}
	if in.Revision < 1 || utf8.RuneCountInString(in.ClosingMessage) > 2000 || strings.ContainsRune(in.ClosingMessage, 0) {
		http.Error(w, "Revise a mensagem final e a versão do rascunho.", http.StatusBadRequest)
		return
	}
	questions, err := cycleQuestions(in.AdditionalQuestions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	err = api.cycleDraftAccess(r, org, id, in.Revision, func(tx pgx.Tx, actor pgtype.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE rumo.cycles SET settings=(CASE WHEN $2 THEN settings-'participationTarget' ELSE settings END)
            ||jsonb_strip_nulls(jsonb_build_object('participationTarget',$3::integer))
            ||jsonb_build_object('revision',$4::integer,'closingMessage',$5::text,'additionalQuestions',$6::jsonb) WHERE id=$1`,
			id, in.ClearTarget, in.ParticipationTarget, in.Revision+1, in.ClosingMessage, questions)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, assessmentAccess{org: org, cycle: id, actor: actor}, "configured", map[string]int{"revision": in.Revision + 1})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api accountDesk) cycleConfigurationRoutes(r chi.Router) {
	r.Post("/organizations/{id}/cycles/{cycleID}/configure", api.configureCycle)
	r.Get("/organizations/{id}/cycles/{cycleID}/history", api.cycleHistory)
}
