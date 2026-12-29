package main

import (
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const visibleClient = `SELECT FROM rumo.organizations o WHERE o.kind='client' AND o.id=$2 AND ` + visibleOrganization

func (api accountDesk) effectiveMenu(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var out json.RawMessage
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('code',m.code,'section',m.section,'label',m.label,'renamed',m.label<>catalog.label)
        ORDER BY m.ordinality),'[]') FROM rumo.company_menu($2,`+publishedMenu+`) WITH ORDINALITY m JOIN rumo.menu_modules catalog ON catalog.code=m.code
        WHERE m.available HAVING EXISTS(`+visibleClient+`) OR EXISTS(SELECT FROM grants WHERE organization_id=$2 AND role_code='effect_reviewer')`, actor, org).Scan(&out)
	})
	writeOne(w, 200, out, err)
}

func (api accountDesk) moduleDesk(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT jsonb_build_object('revision',v.revision,'state',v.state,'rules',COALESCE((SELECT jsonb_object_agg(q.key,q.value) FROM jsonb_each(v.rules) q
            WHERE (COALESCE(q.value->>'company','')='' OR EXISTS(SELECT FROM rumo.organizations o WHERE o.id::text=q.value->>'company' AND ($3 OR rumo.organization_in_issuer(o.id,$2)) AND `+visibleOrganization+`))
              AND ($3 OR COALESCE(q.value->>'plan','')='' OR EXISTS(SELECT FROM rumo.commercial_plans p WHERE p.id::text=q.value->>'plan' AND `+planVisible("$2")+`))),'{}'),
        'modules',(SELECT jsonb_agg(jsonb_build_object('code',m.code,'section',m.section,'label',m.label,'position',m.position,
            'essential',m.essential,'parent',m.parent_code) ORDER BY m.section_order,m.position) FROM rumo.menu_modules m),
        'published',(SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'at',h.recorded_at,'restoredFrom',h.restored_from) ORDER BY h.revision DESC)
            FROM rumo.active_menu_revisions h WHERE h.state='published')) FROM rumo.active_menu_revisions v
        WHERE EXISTS(SELECT FROM administrator) ORDER BY v.revision DESC LIMIT 1`, actor, api.issuer, api.demo).Scan(&view)
	})
	writeOne(w, 200, view, err)
}

type menuRule struct {
	Label    string `json:"label,omitempty"`
	Position *int   `json:"position,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Company  string `json:"company,omitempty"`
}

func (api accountDesk) validateMenu(ctx context.Context, tx pgx.Tx, actor pgtype.UUID, rules map[string]menuRule) error {
	if rules == nil || len(rules) > 100 {
		return cycleError("Confira a lista de módulos.")
	}
	for code, rule := range rules {
		if rule.Label != "" && !validReviewText(rule.Label, 100) || rule.Position != nil && (*rule.Position < 0 || *rule.Position > 999) {
			return cycleError("Confira o nome e a ordem de exibição.")
		}
		var known, essential, plan, company bool
		err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM rumo.menu_modules WHERE code=$2),
            EXISTS(SELECT FROM rumo.menu_modules WHERE code=$2 AND essential),
            $3::text='' OR EXISTS(SELECT FROM rumo.commercial_plans p WHERE p.id::text=$3 AND ($6 OR `+planVisible("$5")+`)),
            $4::text='' OR EXISTS(SELECT FROM rumo.organizations o WHERE o.id::text=$4 AND o.kind='client' AND ($6 OR rumo.organization_in_issuer(o.id,$5)) AND `+visibleOrganization+`)`,
			actor, code, rule.Plan, rule.Company, api.issuer, api.demo).Scan(&known, &essential, &plan, &company)
		if err != nil {
			return err
		}
		if !known || !plan || !company {
			return cycleError("Selecione um módulo, plano e empresa disponíveis.")
		}
		if essential && (rule.Hidden || rule.Plan != "" || rule.Company != "") {
			return cycleError("Os módulos essenciais devem permanecer disponíveis.")
		}
	}
	return nil
}

func (api accountDesk) changeMenu(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision, Restore int
		Operation         string
		Company           pgtype.UUID
		Rules             map[string]menuRule
	}
	if !readLimitedJSON(w, r, &in, 64<<10) {
		return
	}
	ctx := r.Context()
	var preview json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var admin bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM administrator)`, actor).Scan(&admin); err != nil {
			return err
		}
		if !admin {
			return pgx.ErrNoRows
		}
		if api.demo {
			if _, err := tx.Exec(ctx, `LOCK TABLE rumo.menu_revisions IN SHARE ROW EXCLUSIVE MODE`); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,6533))`, api.issuer); err != nil {
			return err
		}
		var rev int
		var state string
		var rules map[string]menuRule
		err := tx.QueryRow(ctx, `SELECT revision,state,rules FROM rumo.active_menu_revisions ORDER BY revision DESC LIMIT 1`).Scan(&rev, &state, &rules)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("A configuração mudou. Atualize a edição.")
		}
		var source *int
		switch in.Operation {
		case "draft":
			if err = api.validateMenu(ctx, tx, actor, in.Rules); err != nil {
				return err
			}
			// Preserve the private targets omitted from the administrator's projection.
			for code, rule := range rules {
				if rule.Company == "" && rule.Plan == "" {
					continue
				}
				var visible bool
				if err = tx.QueryRow(ctx, accessSQL+` SELECT ($2::text='' OR EXISTS(SELECT FROM rumo.organizations o WHERE o.id::text=$2 AND ($5 OR rumo.organization_in_issuer(o.id,$4)) AND `+visibleOrganization+`))
                AND ($5 OR $3::text='' OR EXISTS(SELECT FROM rumo.commercial_plans p WHERE p.id::text=$3 AND `+planVisible("$4")+`))`, actor, rule.Company, rule.Plan, api.issuer, api.demo).Scan(&visible); err != nil {
					return err
				}
				if !visible {
					in.Rules[code] = rule
				}
			}
			rules = in.Rules
			state = "draft"
		case "publish":
			if state != "draft" {
				return cycleError("Salve o rascunho antes da publicação.")
			}
			state = "published"
		case "restore":
			if in.Restore >= rev {
				return cycleError("Selecione uma publicação anterior.")
			}
			err = tx.QueryRow(ctx, `SELECT rules FROM rumo.active_menu_revisions WHERE revision=$1 AND state='published'`, in.Restore).Scan(&rules)
			if err != nil {
				return err
			}
			state = "published"
			source = &in.Restore
		case "preview":
			var allowed bool
			err = tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+visibleClient+` AND ($4 OR rumo.organization_in_issuer(o.id,$3)))`, actor, in.Company, api.issuer, api.demo).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
			return tx.QueryRow(ctx, `SELECT jsonb_agg(jsonb_build_object('code',m.code,'label',CASE WHEN m.available THEN m.label ELSE catalog.label END,'section',m.section,
                'available',m.available,'parent',m.parent_code) ORDER BY m.ordinality) FROM rumo.company_menu($1,$2) WITH ORDINALITY m JOIN rumo.menu_modules catalog ON catalog.code=m.code`, in.Company, rules).Scan(&preview)
		default:
			return cycleError("Escolha salvar, conferir, publicar ou restaurar.")
		}
		if !api.demo {
			_, err = tx.Exec(ctx, `INSERT INTO rumo.individual_menu_revisions(issuer,revision,state,rules,restored_from,author_id) VALUES($1,$2,$3,$4,$5,$6)`, api.issuer, rev+1, state, rules, source, actor)
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.menu_revisions(revision,state,rules,restored_from,author_id) VALUES($1,$2,$3,$4,$5)`, rev+1, state, rules, source, actor)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	if preview != nil {
		writeOne(w, 200, preview, nil)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) moduleRoutes(r chi.Router) {
	r.Get("/commercial/modules", api.moduleDesk)
	r.Post("/commercial/modules", api.changeMenu)
	r.Get("/organizations/{id}/modules", api.effectiveMenu)
}
