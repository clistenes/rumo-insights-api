package main

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
)

func (api accountDesk) directCompanies(w http.ResponseWriter, r *http.Request) {
	var rows json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',o.id,'kind',o.kind,'name',o.name) ORDER BY o.name,o.id),'[]')
            FROM rumo.organizations o WHERE o.kind='client' AND o.archived_at IS NULL AND rumo.organization_in_issuer(o.id,$2)
                AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments pa WHERE pa.client_id=o.id AND pa.revoked_at IS NULL)
            HAVING EXISTS(SELECT FROM administrator) OR `+commercialActor, actor, api.issuer).Scan(&rows)
	})
	writeOne(w, 200, rows, err)
}

func (api accountDesk) addDirectOrganization(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID         pgtype.UUID
		Name, Kind string
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !in.ID.Valid || !validReviewText(in.Name, 200) || in.Kind != "client" && in.Kind != "partner" {
		http.Error(w, "Informe o identificador, nome e tipo da empresa.", 400)
		return
	}
	ctx := r.Context()
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var permitted bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(SELECT FROM administrator)`, actor).Scan(&permitted); err != nil {
			return err
		}
		if !permitted {
			return pgx.ErrNoRows
		}
		var created pgtype.UUID
		err := tx.QueryRow(ctx, `INSERT INTO rumo.organizations(id,kind,name) VALUES($1,$2,$3) ON CONFLICT (id) DO NOTHING RETURNING id`, in.ID, in.Kind, in.Name).Scan(&created)
		if errors.Is(err, pgx.ErrNoRows) {
			var same bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.organizations o JOIN rumo.audit_events e ON e.resource_id=o.id
                WHERE o.id=$1 AND o.kind=$2 AND o.name=$3 AND o.archived_at IS NULL AND e.actor_id=$4 AND e.action='organization.created' AND e.resource_type='organization')`, in.ID, in.Kind, in.Name, actor).Scan(&same); err != nil {
				return err
			}
			if !same {
				return cycleError("O identificador já pertence a outro cadastro.")
			}
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id) VALUES($1,$2,'organization.created','organization',$1)`, in.ID, actor)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 201, map[string]any{"id": in.ID, "kind": in.Kind, "name": in.Name}, nil)
}
