package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
)

// Selection is a union of sectors. A sector shared by exposure groups carries
// one denominator and every submission still belongs to one sector only.
func (api accountDesk) setCycleScope(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind     string
		IDs      []pgtype.UUID
		Sectors  []sectorPopulation
		Eligible int32
		Revision int
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	if in.Revision < 1 || in.Eligible < 1 || !validPopulation(in.Sectors, in.Eligible) ||
		(in.Kind != "company" && in.Kind != "sectors" && in.Kind != "units" && in.Kind != "groups") ||
		(in.Kind == "company" && (len(in.IDs) > 0 || len(in.Sectors) > 0)) || (in.Kind != "company" && len(in.Sectors) == 0) ||
		(in.Kind == "sectors" && len(in.IDs) > 0) || ((in.Kind == "units" || in.Kind == "groups") && len(in.IDs) == 0) {
		http.Error(w, "Confira a abrangência e conte a população de cada setor uma única vez.", 400)
		return
	}
	if in.Sectors == nil {
		in.Sectors = []sectorPopulation{}
	}
	if in.IDs == nil {
		in.IDs = []pgtype.UUID{}
	}
	ctx := r.Context()
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var rev int
		var status string
		err := tx.QueryRow(ctx, accessSQL+` SELECT COALESCE((c.settings->>'revision')::int,1),c.status
            FROM rumo.cycles c WHERE c.organization_id IN (`+clientScope+`) AND c.id=$3 AND c.mode='official' AND ($5 OR `+nativeCycleInIssuer("$4")+`) FOR UPDATE OF c`, actor, org, cycle, api.issuer, api.demo).Scan(&rev, &status)
		if err != nil {
			return err
		}
		if status != "draft" || rev != in.Revision {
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
		var valid bool
		err = tx.QueryRow(ctx, `WITH chosen AS (SELECT id FROM jsonb_to_recordset($4::jsonb) x(id uuid)),
            sources AS (SELECT id,kind,sectors FROM rumo.structure_catalog WHERE organization_id=$1 AND NOT archived AND id=ANY($3::uuid[])
                AND (($2='units' AND kind='unit') OR ($2='groups' AND kind='group'))),
            expected AS (SELECT s.id FROM rumo.sectors s WHERE s.organization_id=$1 AND s.archived_at IS NULL AND (
                ($2='sectors' AND s.id IN (SELECT id FROM chosen)) OR EXISTS(SELECT FROM sources src WHERE
                (src.kind='group' AND s.id=ANY(src.sectors)) OR (src.kind='unit' AND src.id=s.unit_id))))
            SELECT (SELECT count(*) FROM sources)=cardinality($3::uuid[])
                AND ARRAY(SELECT id FROM expected ORDER BY id)=ARRAY(SELECT id FROM chosen ORDER BY id)`, org, in.Kind, in.IDs, in.Sectors).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return cycleError("A estrutura ou a seleção de setores mudou. Confira os vínculos e a população.")
		}
		_, err = tx.Exec(ctx, `DELETE FROM rumo.cycle_sectors WHERE cycle_id=$1`, cycle)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count)
            SELECT $1,$2,x.id,x.eligible FROM jsonb_to_recordset($3::jsonb) x(id uuid,eligible integer)`, org, cycle, in.Sectors)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET eligible_count=$2,settings=settings||jsonb_build_object('revision',$3::integer,'scope',jsonb_build_object('kind',$4::text,'ids',$5::uuid[])) WHERE id=$1`, cycle, in.Eligible, rev+1, in.Kind, in.IDs)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, assessmentAccess{org: org, cycle: cycle, actor: actor}, "cycle.scope_changed", map[string]any{"revision": rev + 1, "kind": in.Kind, "eligible": in.Eligible})
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
