package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type helpContent struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Transcript  string `json:"transcript"`
	Language    string `json:"language"`
	Version     string `json:"version"`
	Duration    string `json:"duration"`
	URL         string `json:"url"`
	Embed       string `json:"embed,omitempty"`
}

var videoIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func helpVideo(raw string, technical bool) (string, string, bool) {
	if raw == "" {
		return "", "", true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || len(raw) > 1200 {
		return "", "", false
	}
	host := strings.ToLower(u.Hostname())
	if technical {
		// Host is provisioned by the operator for media with its own access controls.
		if host != "" && strings.EqualFold(host, os.Getenv("RUMO_PRIVATE_MEDIA_HOST")) && u.Host == host && u.RawQuery == "" && len(u.EscapedPath()) > 1 {
			return u.String(), "", true
		}
		return "", "", false
	}
	var id string
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		}
	case "youtu.be":
		id = strings.TrimPrefix(u.Path, "/")
	}
	if !videoIdentifier.MatchString(id) {
		return "", "", false
	}
	return "https://www.youtube.com/watch?v=" + id, "https://www.youtube-nocookie.com/embed/" + id, true
}

const helpItemJSON = `jsonb_build_object('id',h.article_id,'revision',h.revision,'state',h.state,'category',h.category,'plan',h.plan_id,
    'module',h.module_code,'stage',h.stage,'audience',h.audience,'partner',h.partner_id,'content',h.content,'at',h.recorded_at)`

func (api accountDesk) helpDesk(w http.ResponseWriter, r *http.Request) {
	var result json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(`+helpItemJSON+` || jsonb_build_object('history',(
        SELECT jsonb_agg(jsonb_build_object('revision',v.revision,'state',v.state,'at',v.recorded_at,'title',v.content->>'title','author',p.name) ORDER BY v.revision DESC)
        FROM rumo.help_revisions v JOIN rumo.accounts a ON a.id=v.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE v.article_id=h.article_id)) ORDER BY h.content->>'title',h.article_id),'[]') FROM
        (SELECT DISTINCT ON(v.article_id) v.* FROM rumo.help_revisions v
            JOIN rumo.help_articles item ON item.id=v.article_id JOIN rumo.accounts creator ON creator.id=item.created_by
            WHERE creator.identity_issuer=$2 ORDER BY v.article_id,v.revision DESC) h
        HAVING EXISTS(SELECT FROM administrator)`, actor, api.issuer).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) companyHelp(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.clientModule(r, org, "v7help", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, portfolio AS (
        SELECT p.* FROM rumo.portfolio_assignments p JOIN rumo.organizations o ON o.id=p.partner_id
        WHERE p.client_id=$2 AND p.revoked_at IS NULL AND o.archived_at IS NULL),
        roles AS (SELECT role_code FROM grants WHERE organization_id=$2 UNION
            SELECT g.role_code FROM grants g JOIN portfolio p ON p.partner_id=g.organization_id WHERE g.role_code='partner_consultant' AND EXISTS(SELECT FROM rumo.current_portfolio_seats s WHERE s.assignment_id=p.id AND s.account_id=$1 AND s.access_mode<>'revoked')),
        modules AS (SELECT * FROM rumo.company_menu($2,`+publishedMenu+`))
        SELECT COALESCE(jsonb_agg(jsonb_build_object('id',h.article_id,'revision',h.revision,'category',h.category,'module',h.module_code,
            'stage',h.stage,'content',h.content) ORDER BY h.content->>'title',h.article_id),'[]')
        FROM rumo.published_help h JOIN rumo.help_articles item ON item.id=h.article_id
            JOIN rumo.accounts creator ON creator.id=item.created_by AND creator.identity_issuer=$3 JOIN modules m ON m.code=h.module_code AND m.available
        WHERE (h.audience='all' OR EXISTS(SELECT FROM roles WHERE role_code=h.audience))
        AND (h.category='operational' OR EXISTS(SELECT FROM grants WHERE organization_id=$2 AND role_code IN
            ('client_admin','client_monitor','cycle_reviewer','effect_reviewer','journey_member','plan_member'))
            OR EXISTS(SELECT FROM partner_scope WHERE client_id=$2 AND access_mode IN ('read','edit'))
            OR (EXISTS(SELECT FROM administrator) AND NOT EXISTS(SELECT FROM portfolio WHERE white_label)))
        AND (h.partner_id IS NULL OR EXISTS(SELECT FROM portfolio p WHERE p.partner_id=h.partner_id))
        AND (h.plan_id IS NULL OR EXISTS(SELECT FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms t ON t.contract_id=c.id
            WHERE c.organization_id=$2 AND t.plan_id=h.plan_id AND `+commercialDay+` BETWEEN t.starts_on AND t.ends_on))
        HAVING EXISTS(`+visibleClient+`) OR EXISTS(SELECT FROM grants WHERE organization_id=$2 AND role_code='effect_reviewer')`, actor, org, api.issuer).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) editHelp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Plan, Partner                     pgtype.UUID
		Operation, Category, Module, Audience string
		Revision                              int
		Stage                                 *int
		Content                               helpContent
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	ctx := r.Context()
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var admin bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM administrator)`, actor).Scan(&admin); err != nil {
			return err
		}
		if !admin {
			return pgx.ErrNoRows
		}
		if !in.ID.Valid || in.Revision < 0 {
			return cycleError("Confira a identificação e a versão do material.")
		}
		if in.Revision == 0 && in.Operation == "save" {
			_, err := tx.Exec(ctx, `INSERT INTO rumo.help_articles(id,created_by) VALUES($1,$2) ON CONFLICT DO NOTHING`, in.ID, actor)
			if err != nil {
				return err
			}
		}
		var id pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT h.id FROM rumo.help_articles h JOIN rumo.accounts a ON a.id=h.created_by WHERE h.id=$1 AND a.identity_issuer=$2 FOR UPDATE OF h`, in.ID, api.issuer).Scan(&id); err != nil {
			return err
		}
		var rev int
		var state string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0),COALESCE((array_agg(state ORDER BY revision DESC))[1],'') FROM rumo.help_revisions WHERE article_id=$1`, in.ID).Scan(&rev, &state); err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("O material mudou. Confira a versão atual.")
		}
		switch in.Operation {
		case "save":
			c := in.Content
			if !validReviewText(c.Title, 160) || !validReviewText(c.Description, 2000) || !validReviewText(c.Transcript, 16000) ||
				!validReviewText(c.Language, 32) || !validReviewText(c.Version, 100) || (c.Duration != "" && !validReviewText(c.Duration, 32)) ||
				(in.Stage != nil && (*in.Stage < 1 || *in.Stage > 8)) || (in.Category != "technical" && in.Category != "operational") ||
				(in.Category == "technical") != in.Plan.Valid {
				return cycleError("Confira o conteúdo, o plano, a etapa e a transcrição de acesso alternativo.")
			}
			switch in.Audience {
			case "all", "client_admin", "client_monitor", "cycle_reviewer", "journey_member", "partner_consultant":
			default:
				return cycleError("Escolha um público disponível.")
			}
			var valid bool
			c.URL, c.Embed, valid = helpVideo(c.URL, in.Category == "technical")
			if !valid {
				return cycleError("Use um provedor autorizado para esta categoria ou publique o texto de acesso alternativo.")
			}
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.menu_modules WHERE code=$1)
                AND ($2::uuid IS NULL OR EXISTS(SELECT FROM rumo.commercial_plans p WHERE p.id=$2 AND ($5 OR `+planVisible("$4")+`)))
                AND ($3::uuid IS NULL OR EXISTS(SELECT FROM rumo.organizations o WHERE o.id=$3 AND o.kind='partner' AND o.archived_at IS NULL AND ($5 OR rumo.organization_in_issuer(o.id,$4))))`, in.Module, in.Plan, in.Partner, api.issuer, api.demo).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return cycleError("Confira o módulo, o plano e a marca selecionados.")
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.help_revisions(article_id,revision,state,category,plan_id,module_code,stage,audience,partner_id,content,author_id)
                VALUES($1,$2,'draft',$3,$4,$5,$6,$7,$8,$9,$10)`, in.ID, rev+1, in.Category, in.Plan, in.Module, in.Stage, in.Audience, in.Partner, c, actor)
			return err
		case "publish", "retire":
			next := "published"
			if in.Operation == "publish" && state != "draft" {
				return cycleError("Salve o rascunho antes da publicação.")
			}
			if in.Operation == "retire" {
				if state == "retired" {
					return cycleError("O material já foi retirado.")
				}
				next = "retired"
			}
			_, err := tx.Exec(ctx, `INSERT INTO rumo.help_revisions(article_id,revision,state,category,plan_id,module_code,stage,audience,partner_id,content,author_id)
                SELECT article_id,revision+1,$3,category,plan_id,module_code,stage,audience,partner_id,content,$4 FROM rumo.help_revisions WHERE article_id=$1 AND revision=$2`, in.ID, rev, next, actor)
			return err
		default:
			return cycleError("Escolha salvar, publicar ou retirar o material.")
		}
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) helpRoutes(r chi.Router) {
	r.Get("/commercial/help", api.helpDesk)
	r.Post("/commercial/help", api.editHelp)
	r.Get("/organizations/{id}/help", api.companyHelp)
}
