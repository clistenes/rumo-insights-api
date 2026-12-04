package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
)

type organizationElement struct {
	ID          pgtype.UUID   `json:"id"`
	Kind        string        `json:"kind"`
	Name        string        `json:"name"`
	Archived    bool          `json:"archived"`
	Unit        pgtype.UUID   `json:"unit"`
	Sectors     []pgtype.UUID `json:"sectors"`
	Conditions  string        `json:"conditions"`
	Eligible    *int32        `json:"eligible"`
	Responsible string        `json:"responsible"`
	Revision    int           `json:"revision"`
}

func (api accountDesk) structureRoutes(r chi.Router) {
	r.Get("/organizations/{id}/structure", api.structureDesk)
	r.Get("/organizations/{id}/structure/{elementID}", api.structureHistory)
	r.Post("/organizations/{id}/structure", api.changeStructure)
	r.Post("/organizations/{id}/cycles/{cycleID}/scope", api.setCycleScope)
}

func (api accountDesk) structureDesk(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.clientModule(r, org, "empresa", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT jsonb_build_object(
        'items',ARRAY(SELECT to_jsonb(s)-'organization_id' FROM rumo.structure_catalog s WHERE s.organization_id=$2 ORDER BY s.archived,s.kind,s.name,s.id),
        'overlaps',ARRAY(SELECT jsonb_build_object('left',l.id,'right',r.id,'sectors',ARRAY(SELECT id FROM rumo.sectors ss
            WHERE ss.archived_at IS NULL AND ss.id=ANY(l.sectors) AND ss.id=ANY(r.sectors) ORDER BY id)) FROM rumo.structure_catalog l
            JOIN rumo.structure_catalog r ON r.organization_id=l.organization_id AND l.id<r.id WHERE l.organization_id=$2
            AND l.kind='group' AND r.kind='group' AND NOT l.archived AND NOT r.archived AND l.sectors && r.sectors ORDER BY l.id,r.id))
        WHERE EXISTS(SELECT FROM allowed)`, actor, org).Scan(&view)
	})
	writeOne(w, 200, view, err)
}
func (api accountDesk) structureHistory(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	id, ok := structureRouteID(w, r)
	if !ok {
		return
	}
	var history json.RawMessage
	err := api.clientModule(r, org, "empresa", func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT COALESCE(jsonb_agg(jsonb_build_object(
        'revision',h.revision,'record',h.record,'at',h.recorded_at,'author',p.name) ORDER BY h.revision DESC),'[]')
        FROM rumo.structure_changes h LEFT JOIN rumo.accounts a ON a.id=h.actor_id LEFT JOIN rumo.people p ON p.id=a.person_id
        WHERE h.organization_id=$2 AND h.entity_id=$3 HAVING EXISTS(SELECT FROM allowed) AND EXISTS(SELECT FROM rumo.structure_catalog WHERE organization_id=$2 AND id=$3)`,
			actor, org, id).Scan(&history)
	})
	writeOne(w, 200, history, err)
}
func structureRouteID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "elementID")) != nil {
		http.Error(w, "Identificador inválido.", 400)
		return id, false
	}
	return id, true
}

func (api accountDesk) changeStructure(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in organizationElement
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !in.ID.Valid || !validReviewText(in.Name, 200) || in.Revision < 0 || in.Eligible != nil && *in.Eligible < 0 ||
		in.Responsible != "" && !validReviewText(in.Responsible, 200) || (in.Kind != "sector" && in.Unit.Valid) ||
		(in.Kind != "group" && (len(in.Sectors) > 0 || in.Conditions != "")) || (in.Kind == "group" && (!validReviewText(in.Conditions, 2000) || len(in.Sectors) == 0)) {
		http.Error(w, "Confira o tipo, o nome, a população e os vínculos informados.", 400)
		return
	}
	tables := map[string]string{"unit": "units", "sector": "sectors", "job": "job_functions", "group": "exposure_groups"}
	table := tables[in.Kind]
	if table == "" {
		http.Error(w, "Tipo de cadastro inválido.", 400)
		return
	}
	ctx := r.Context()
	err := api.clientModule(r, org, "empresa", func(tx pgx.Tx, actor pgtype.UUID) error {
		var locked pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+clientScope+`) FOR UPDATE OF o`, actor, org).Scan(&locked); err != nil {
			return err
		}
		var rev int
		var old json.RawMessage
		err := tx.QueryRow(ctx, `SELECT revision,to_jsonb(s)-'revision'-'organization_id' FROM rumo.structure_catalog s WHERE organization_id=$1 AND id=$2 AND kind=$3`, org, in.ID, in.Kind).Scan(&rev, &old)
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if exists && rev == in.Revision+1 {
			var replay bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.structure_changes WHERE organization_id=$1 AND entity_id=$2 AND revision=$3 AND actor_id=$4 AND record-'revision'=$5::jsonb-'revision')`, org, in.ID, rev, actor, in).Scan(&replay); err != nil {
				return err
			}
			if replay {
				return nil
			}
		}

		if in.Revision != rev || !exists && in.Archived {
			return cycleError("O cadastro mudou. Confira a revisão vigente.")
		}
		if !exists {
			var taken bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.structure_catalog WHERE id=$1)`, in.ID).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return pgx.ErrNoRows
			}
		}
		if exists && rev == 0 {
			// Seeds applied after migration and older integrations start with no revision.
			_, err = tx.Exec(ctx, `INSERT INTO rumo.structure_changes(organization_id,kind,entity_id,revision,record) VALUES($1,$2,$3,1,$4)`, org, in.Kind, in.ID, old)
			if err != nil {
				return err
			}
			rev++
		}
		if err = validateStructureLinks(ctx, tx, org, in); err != nil {
			return err
		}
		// The table and optional columns come only from the four enumerated types.
		cols, values, updates := "", "", ""
		args := []any{org, in.ID, in.Name, in.Archived}
		switch in.Kind {
		case "sector":
			cols = ",unit_id"
			values = ",$5"
			updates = ",unit_id=excluded.unit_id"
			args = append(args, in.Unit)
		case "group":
			cols = ",conditions"
			values = ",$5"
			updates = ",conditions=excluded.conditions"
			args = append(args, in.Conditions)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.`+table+` AS dest(organization_id,id,name,archived_at`+cols+`) VALUES($1,$2,$3,CASE WHEN $4 THEN statement_timestamp() END`+values+`)
            ON CONFLICT(id) DO UPDATE SET name=excluded.name,archived_at=CASE WHEN excluded.archived_at IS NOT NULL THEN COALESCE(dest.archived_at,excluded.archived_at) END`+updates+` WHERE dest.organization_id=excluded.organization_id`, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		if in.Kind == "group" {
			if _, err = tx.Exec(ctx, `DELETE FROM rumo.exposure_group_sectors WHERE organization_id=$1 AND group_id=$2`, org, in.ID); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO rumo.exposure_group_sectors(organization_id,group_id,sector_id) SELECT $1,$2,unnest($3::uuid[])`, org, in.ID, in.Sectors); err != nil {
				return err
			}
		}
		in.Revision = rev + 1
		_, err = tx.Exec(ctx, `INSERT INTO rumo.structure_changes(organization_id,kind,entity_id,revision,record,actor_id) VALUES($1,$2,$3,$4,$5,$6)`, org, in.Kind, in.ID, in.Revision, in, actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'structure.changed',$3,$4,jsonb_build_object('previous',$5::jsonb,'current',$6::jsonb))`, org, actor, in.Kind, in.ID, old, in)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func validateStructureLinks(ctx context.Context, tx pgx.Tx, org pgtype.UUID, in organizationElement) error {
	var valid bool
	err := tx.QueryRow(ctx, `SELECT ($2::uuid IS NULL OR EXISTS(SELECT FROM rumo.units WHERE organization_id=$1 AND id=$2 AND (archived_at IS NULL OR $4))) AND
        (SELECT count(*) FROM rumo.sectors WHERE organization_id=$1 AND id=ANY($3::uuid[]) AND (archived_at IS NULL OR $4))=COALESCE(cardinality($3::uuid[]),0)`, org, in.Unit, in.Sectors, in.Archived).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return pgx.ErrNoRows
	}
	if !in.Archived {
		return nil
	}
	var linked bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.sectors WHERE organization_id=$1 AND unit_id=$2 AND archived_at IS NULL)
        OR EXISTS(SELECT FROM rumo.exposure_group_sectors gs JOIN rumo.exposure_groups g ON g.id=gs.group_id WHERE gs.organization_id=$1 AND gs.sector_id=$2 AND g.archived_at IS NULL)
        OR EXISTS(SELECT FROM rumo.cycle_sectors s JOIN rumo.cycles c ON c.id=s.cycle_id WHERE s.organization_id=$1 AND s.sector_id=$2 AND c.status IN ('draft','scheduled'))`,
		org, in.ID).Scan(&linked)
	if err != nil {
		return err
	}
	if linked {
		return cycleError("O item está vinculado a um cadastro ativo ou a um ciclo em preparação. Revise a abrangência antes de desativar.")
	}
	return nil
}
