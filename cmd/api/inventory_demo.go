//go:build rumo_demo

package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type characterization struct {
	Source        string `json:"source"`
	Circumstances string `json:"circumstances"`
	Activities    string `json:"activities"`
	Groups        string `json:"groups"`
	Harm          string `json:"harm"`
	Controls      string `json:"controls"`
	Evidence      string `json:"evidence"`
}

type inventoryEntry struct {
	Preliminary         string           `json:"preliminary,omitempty"`
	PreliminaryLocation string           `json:"preliminaryLocation,omitempty"`
	Sector              string           `json:"sector"`
	Hazard              string           `json:"hazard"`
	Revision            int              `json:"revision"`
	Fields              characterization `json:"fields"`
	Author              string           `json:"author"`
	At                  time.Time        `json:"at"`
}

func loadInventory(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, history bool) ([]inventoryEntry, error) {
	rows, err := tx.Query(ctx, `WITH versions AS (
        SELECT e.*,row_number() OVER (PARTITION BY sector_id,hazard ORDER BY revision DESC) AS position
        FROM rumo.inventory_entries e WHERE cycle_id=$1
    ) SELECT COALESCE(e.preliminary_id::text,''),COALESCE(h.location_activity,''),COALESCE(e.sector_id::text,''),e.hazard,e.revision,e.characterization,p.name,e.recorded_at
        FROM versions e LEFT JOIN rumo.preliminary_hazards h ON h.id=e.preliminary_id AND h.cycle_id=e.cycle_id JOIN rumo.accounts a ON a.id=e.author_id JOIN rumo.people p ON p.id=a.person_id
        WHERE $2 OR position=1 ORDER BY e.id DESC`, cycle, history)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[inventoryEntry])
}

func (a assessment) hazard(sector, name string) *risk {
	for _, s := range a.Scopes {
		if s.ID != sector {
			continue
		}
		for i := range s.Risks {
			if s.Risks[i].Name == name {
				return &s.Risks[i]
			}
		}
	}
	return nil
}

func (api demoAPI) saveInventory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Preliminary    *pgtype.UUID
		Sector, Hazard string
		Revision       int
		Fields         characterization
	}
	if !readLimitedJSON(w, r, &in, 65536) {
		return
	}
	f := in.Fields
	for _, v := range []string{f.Source, f.Circumstances, f.Activities, f.Groups, f.Harm, f.Controls, f.Evidence} {
		if !validReviewText(v, 2000) {
			http.Error(w, "Preencha cada campo da caracterização com até 2.000 caracteres.", 400)
			return
		}
	}
	ctx := r.Context()
	err := api.assessmentAccessFor(w, r, true, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer && !ac.partnerEdit {
			return pgx.ErrNoRows
		}
		calc, err := ensureAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if calc.hazard(in.Sector, in.Hazard) == nil {
			return pgx.ErrNoRows
		}
		var current int
		err = tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.inventory_entries WHERE cycle_id=$1
            AND sector_id IS NOT DISTINCT FROM NULLIF($2::text,'')::uuid AND hazard=$3`, ac.cycle, in.Sector, in.Hazard).Scan(&current)
		if err != nil {
			return err
		}
		if current != in.Revision {
			return cycleError("O inventário foi alterado. Consulte a nova revisão antes de salvar.")
		}
		if in.Preliminary != nil {
			var found bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rumo.preliminary_hazards WHERE cycle_id=$1 AND id=$2)`, ac.cycle, in.Preliminary).Scan(&found)
			if err != nil {
				return err
			}
			if !found {
				return pgx.ErrNoRows
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.inventory_entries(organization_id,cycle_id,sector_id,hazard,revision,characterization,author_id,preliminary_id)
            VALUES($1,$2,NULLIF($3::text,'')::uuid,$4,$5,$6,$7,$8)`, ac.org, ac.cycle, in.Sector, in.Hazard, current+1, f, ac.actor, in.Preliminary)
		if err != nil {
			return err
		}
		return withholdMatrix(ctx, tx, ac, "inventory.updated")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func withholdMatrix(ctx context.Context, tx pgx.Tx, ac assessmentAccess, event string) error {
	_, err := tx.Exec(ctx, `UPDATE rumo.cycle_releases SET revoked_at=clock_timestamp() WHERE cycle_id=$1 AND kind='risk_matrix' AND revoked_at IS NULL`, ac.cycle)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, event, map[string]string{})
}
