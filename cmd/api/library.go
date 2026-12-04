package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const libraryTerms = "Autorizo o compartilhamento da medida e dos resultados observados, sem identificação ou associação à minha empresa"

type contributionText struct {
	Title        string `json:"title,omitempty"`
	Risk         string `json:"risk,omitempty"`
	Experience   string `json:"experience,omitempty"`
	Measure      string `json:"measure"`
	Difficulties string `json:"difficulties"`
	Learning     string `json:"learning"`
	Observed     string `json:"observed"`
}

func (t contributionText) valid() bool {
	if !validReviewText(t.Measure, 2000) {
		return false
	}
	for _, s := range []string{t.Title, t.Risk, t.Experience, t.Difficulties, t.Learning, t.Observed} {
		if s != "" && !validReviewText(s, 4000) {
			return false
		}
	}
	return true
}
func (t contributionText) all() string {
	return strings.Join([]string{t.Title, t.Risk, t.Measure, t.Experience, t.Difficulties, t.Learning, t.Observed}, "\n")
}

const latestContribution = ` JOIN LATERAL (SELECT * FROM rumo.library_contribution_revisions WHERE contribution_id=c.id ORDER BY revision DESC LIMIT 1) v ON true`

const curatorAccess = `EXISTS(SELECT FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
    WHERE g.role_code='library_curator' AND o.kind='rumo' AND o.archived_at IS NULL)`

func (api accountDesk) libraryRoutes(r chi.Router) {
	r.Get("/library/catalog", api.libraryCatalog)
	r.Get("/library/curation", api.libraryDesk)
	r.Post("/library/curation/{contributionID}", api.reviewContribution)
	r.Get("/organizations/{id}/library/catalog", api.libraryCatalog)
	r.Get("/organizations/{id}/library", api.libraryDesk)
	r.Post("/organizations/{id}/library", api.offerContribution)
	r.Post("/organizations/{id}/library/{contributionID}", api.reviewContribution)
}

func (api accountDesk) libraryAccess(w http.ResponseWriter, r *http.Request, company bool, fn func(pgx.Tx, pgtype.UUID, pgtype.UUID) error) error {
	if company {
		org, ok := routeID(w, r)
		if !ok {
			return errRouteWritten
		}
		return api.clientModule(r, org, "v8library", func(tx pgx.Tx, actor pgtype.UUID) error {
			var allowed bool
			if err := tx.QueryRow(r.Context(), accessSQL+` SELECT EXISTS(`+clientScope+`)`, actor, org).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
			return fn(tx, org, actor)
		})
	}
	return api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var allowed bool
		if err := tx.QueryRow(r.Context(), accessSQL+` SELECT `+curatorAccess, actor).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		return fn(tx, pgtype.UUID{}, actor)
	})
}

func (api accountDesk) libraryCatalog(w http.ResponseWriter, r *http.Request) {
	var catalog json.RawMessage
	var company pgtype.UUID
	if chi.URLParam(r, "id") != "" {
		var ok bool
		company, ok = routeID(w, r)
		if !ok {
			return
		}
	}
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.public_id,'content',v.candidate)
            ORDER BY v.candidate->>'measure',c.public_id),'[]') FROM rumo.library_contributions c
            JOIN rumo.accounts a ON a.id=c.representative_id `+latestContribution+` WHERE a.identity_issuer=$3 AND v.state='published'
            HAVING ($2::uuid IS NULL AND `+curatorAccess+`) OR EXISTS(SELECT FROM rumo.organizations o WHERE o.kind='client'
                AND ($2::uuid IS NULL OR o.id=$2) AND (`+visibleOrganization+` OR (o.archived_at IS NULL AND EXISTS(SELECT FROM grants g WHERE g.organization_id=o.id AND g.role_code='effect_reviewer')))
                AND ($4 OR rumo.organization_in_issuer(o.id,$3)) AND rumo.contract_access(o.id) IN ('active','warning','read_only','export')
                AND EXISTS(SELECT FROM rumo.company_menu(o.id,`+publishedMenu+`) WHERE code='v8library' AND available))`, actor, company, api.issuer, api.demo).Scan(&catalog)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, catalog, nil)
}
func (api accountDesk) libraryDesk(w http.ResponseWriter, r *http.Request) {
	company := chi.URLParam(r, "id") != ""
	var view json.RawMessage
	err := api.libraryAccess(w, r, company, func(tx pgx.Tx, org, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'measure',c.measure_id,'source',c.source_content,
            'terms',c.reuse_terms,'representative',p.name,'authorizedAt',c.authorized_at,'candidate',v.candidate,'state',v.state,'revision',v.revision,
            'material',v.material_change,'history',(SELECT jsonb_agg(jsonb_build_object('state',h.state,'revision',h.revision,'at',h.recorded_at,'author',hp.name) ORDER BY h.revision DESC)
                FROM rumo.library_contribution_revisions h JOIN rumo.accounts ha ON ha.id=h.actor_id JOIN rumo.people hp ON hp.id=ha.person_id WHERE h.contribution_id=c.id))
            ORDER BY c.authorized_at DESC),'[]') FROM rumo.library_contributions c JOIN rumo.accounts a ON a.id=c.representative_id JOIN rumo.people p ON p.id=a.person_id
            `+latestContribution+` WHERE ($1::uuid IS NULL OR c.organization_id=$1) AND a.identity_issuer=$2`, org, api.issuer).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}
func (api accountDesk) offerContribution(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Measure pgtype.UUID
		Terms       string
		Content     contributionText
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	if !in.ID.Valid || in.Terms != libraryTerms || !in.Content.valid() {
		http.Error(w, "Confira o conteúdo e a autorização de reutilização.", 400)
		return
	}
	ctx := r.Context()
	err := api.libraryAccess(w, r, true, func(tx pgx.Tx, org, actor pgtype.UUID) error {
		if in.Measure.Valid {
			var locked pgtype.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM rumo.prevention_measures WHERE organization_id=$1 AND id=$2 FOR UPDATE`, org, in.Measure).Scan(&locked)
			if err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.library_contributions(id,organization_id,measure_id,source_content,reuse_terms,representative_id)
            VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(id) DO NOTHING`, in.ID, org, in.Measure, in.Content, in.Terms, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.library_contributions WHERE id=$1 AND organization_id=$2 AND measure_id IS NOT DISTINCT FROM $3::uuid AND source_content=$4::jsonb AND representative_id=$5)`,
				in.ID, org, in.Measure, in.Content, actor).Scan(&same)
			if err != nil || same {
				return err
			}
			return cycleError("O identificador já foi usado para outro conteúdo.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.library_contribution_revisions(contribution_id,revision,state,actor_id) VALUES($1,1,'offered',$2)`, in.ID, actor)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

var identifyingText = regexp.MustCompile(`(?i)[[:alnum:]._%+-]+@[[:alnum:].-]+\.[[:alpha:]]{2,}|https?://|\b[0-9]{2}\.?[0-9]{3}\.?[0-9]{3}/?[0-9]{4}-?[0-9]{2}\b|\b[0-9]{3}\.?[0-9]{3}\.?[0-9]{3}-?[0-9]{2}\b`)

func checkPublicText(ctx context.Context, tx pgx.Tx, org pgtype.UUID, t contributionText) error {
	if !t.valid() || identifyingText.MatchString(t.all()) {
		return cycleError("Revise identificadores e contatos na versão para publicação.")
	}
	var found bool
	err := tx.QueryRow(ctx, `WITH identifiers AS (
        SELECT name FROM rumo.organizations WHERE id=$1 OR id IN (SELECT partner_id FROM rumo.portfolio_assignments WHERE client_id=$1)
        UNION SELECT document_number FROM rumo.organizations WHERE id=$1
        UNION SELECT name FROM rumo.people WHERE organization_id=$1
    ) SELECT EXISTS(SELECT FROM identifiers WHERE length(btrim(name))>=3 AND strpos(lower($2),lower(btrim(name)))>0)`, org, t.all()).Scan(&found)
	if err == nil && found {
		return cycleError("Remova a identificação da empresa, da consultoria ou de uma pessoa na versão pública.")
	}
	return err
}
func (api accountDesk) reviewContribution(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "contributionID")) != nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Revision  int
		Operation string
		Candidate contributionText
		Material  *bool
		Reviewed  bool
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	ctx := r.Context()
	company := chi.URLParam(r, "id") != ""
	err := api.libraryAccess(w, r, company, func(tx pgx.Tx, own, actor pgtype.UUID) error {
		var org pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT c.organization_id FROM rumo.library_contributions c JOIN rumo.accounts a ON a.id=c.representative_id WHERE c.id=$1 AND ($2::uuid IS NULL OR c.organization_id=$2) AND a.identity_issuer=$3 FOR UPDATE OF c`, id, own, api.issuer).Scan(&org)
		if err != nil {
			return err
		}
		var state string
		var revision int
		var candidate *contributionText
		var material bool
		err = tx.QueryRow(ctx, `SELECT state,revision,candidate,material_change FROM rumo.library_contribution_revisions WHERE contribution_id=$1 ORDER BY revision DESC LIMIT 1`, id).
			Scan(&state, &revision, &candidate, &material)
		if err != nil {
			return err
		}
		if revision != in.Revision {
			return cycleError("A contribuição mudou. Confira a revisão antes de continuar.")
		}
		pending := state == "offered" || state == "prepared" || state == "authorized"
		switch {
		case company && in.Operation == "withdraw" && pending:
			state = "withdrawn"
		case company && in.Operation == "authorize" && state == "prepared":
			state = "authorized"
		case company && in.Operation == "request_removal" && state == "published":
			state = "removal_requested"
		case !company && in.Operation == "prepare" && pending && in.Material != nil:
			if err = checkPublicText(ctx, tx, org, in.Candidate); err != nil {
				return err
			}
			state, candidate, material = "prepared", &in.Candidate, *in.Material
		case !company && in.Operation == "publish" && (state == "authorized" || (state == "prepared" && !material)) && in.Reviewed:
			if err = checkPublicText(ctx, tx, org, *candidate); err != nil {
				return err
			}
			state = "published"
		case !company && in.Operation == "decline" && pending:
			state = "declined"
		case !company && in.Operation == "remove" && (state == "removal_requested" || state == "published"):
			state = "removed"
		default:
			return cycleError("Esta operação não está disponível nesta etapa da contribuição.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.library_contribution_revisions(contribution_id,revision,state,candidate,material_change,actor_id)
            VALUES($1,$2,$3,$4,$5,$6)`, id, revision+1, state, candidate, material, actor)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
