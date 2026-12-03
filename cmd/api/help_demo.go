//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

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

func (api demoAPI) helpDesk(w http.ResponseWriter, r *http.Request) {
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(`+helpItemJSON+` || jsonb_build_object('history',(
        SELECT jsonb_agg(jsonb_build_object('revision',v.revision,'state',v.state,'at',v.recorded_at,'title',v.content->>'title','author',p.name) ORDER BY v.revision DESC)
        FROM rumo.help_revisions v JOIN rumo.accounts a ON a.id=v.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE v.article_id=h.article_id)) ORDER BY h.content->>'title',h.article_id),'[]') FROM
        (SELECT DISTINCT ON(article_id) * FROM rumo.help_revisions ORDER BY article_id,revision DESC) h
        HAVING EXISTS(SELECT FROM administrator)`, actorID(r)).Scan(&result)
	writeOne(w, 200, result, err)
}

func (api demoAPI) companyHelp(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, portfolio AS (
        SELECT p.* FROM rumo.portfolio_assignments p JOIN rumo.organizations o ON o.id=p.partner_id
        WHERE p.client_id=$2 AND p.revoked_at IS NULL AND o.archived_at IS NULL),
        roles AS (SELECT role_code FROM grants WHERE organization_id=$2 UNION
            SELECT g.role_code FROM grants g JOIN portfolio p ON p.partner_id=g.organization_id WHERE g.role_code='partner_consultant' AND EXISTS(SELECT FROM rumo.current_portfolio_seats s WHERE s.assignment_id=p.id AND s.account_id=$1 AND s.access_mode<>'revoked')),
        modules AS (SELECT * FROM rumo.company_menu($2,`+publishedMenu+`))
        SELECT COALESCE(jsonb_agg(jsonb_build_object('id',h.article_id,'revision',h.revision,'category',h.category,'module',h.module_code,
            'stage',h.stage,'content',h.content) ORDER BY h.content->>'title',h.article_id),'[]')
        FROM rumo.published_help h JOIN modules m ON m.code=h.module_code AND m.available
        WHERE (h.audience='all' OR EXISTS(SELECT FROM roles WHERE role_code=h.audience))
        AND (h.partner_id IS NULL OR EXISTS(SELECT FROM portfolio p WHERE p.partner_id=h.partner_id))
        AND (h.plan_id IS NULL OR EXISTS(SELECT FROM rumo.capacity_contracts c JOIN rumo.current_capacity_terms t ON t.contract_id=c.id
            WHERE c.organization_id=$2 AND t.plan_id=h.plan_id AND `+commercialDay+` BETWEEN t.starts_on AND t.ends_on))
        HAVING EXISTS(`+visibleClient+`)`, actorID(r), org).Scan(&result)
	writeOne(w, 200, result, err)
}

func (api demoAPI) editHelp(w http.ResponseWriter, r *http.Request) {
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
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var admin bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM administrator)`, actorID(r)).Scan(&admin); err != nil {
			return err
		}
		if !admin {
			return pgx.ErrNoRows
		}
		if !in.ID.Valid || in.Revision < 0 {
			return cycleError("Confira a identificação e a versão do material.")
		}
		if in.Revision == 0 && in.Operation == "save" {
			_, err := tx.Exec(ctx, `INSERT INTO rumo.help_articles(id,created_by) VALUES($1,$2) ON CONFLICT DO NOTHING`, in.ID, actorID(r))
			if err != nil {
				return err
			}
		}
		var id pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM rumo.help_articles WHERE id=$1 FOR UPDATE`, in.ID).Scan(&id); err != nil {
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
                AND ($2::uuid IS NULL OR EXISTS(SELECT FROM rumo.commercial_plans WHERE id=$2))
                AND ($3::uuid IS NULL OR EXISTS(SELECT FROM rumo.organizations WHERE id=$3 AND kind='partner' AND archived_at IS NULL))`, in.Module, in.Plan, in.Partner).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return cycleError("Confira o módulo, o plano e a marca selecionados.")
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.help_revisions(article_id,revision,state,category,plan_id,module_code,stage,audience,partner_id,content,author_id)
                VALUES($1,$2,'draft',$3,$4,$5,$6,$7,$8,$9,$10)`, in.ID, rev+1, in.Category, in.Plan, in.Module, in.Stage, in.Audience, in.Partner, c, actorID(r))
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
                SELECT article_id,revision+1,$3,category,plan_id,module_code,stage,audience,partner_id,content,$4 FROM rumo.help_revisions WHERE article_id=$1 AND revision=$2`, in.ID, rev, next, actorID(r))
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
