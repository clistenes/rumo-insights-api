package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (api accountDesk) contactRoutes(r chi.Router) {
	r.Get("/organizations/{id}/people", api.people)
	r.Post("/organizations/{id}/people", api.createPerson)
}

func (api accountDesk) people(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',p.id,'name',p.name,'email',p.email) || CASE WHEN $4 THEN '{}'::jsonb ELSE jsonb_build_object('account',EXISTS(SELECT FROM rumo.accounts a WHERE a.person_id=p.id AND a.disabled_at IS NULL AND a.identity_issuer=$3)) END ORDER BY p.name,p.id),'[]')
        FROM rumo.people p WHERE p.organization_id=$2 AND p.archived_at IS NULL HAVING EXISTS(`+clientScope+`)`, actor, org, api.issuer, api.demo).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) createPerson(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		ID          pgtype.UUID
		Name, Email string
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	if !validReviewText(in.Name, 200) || len(in.Email) > 254 || !api.demo && (!in.ID.Valid || in.Email != "" && !inviteAddress(in.Email)) {
		http.Error(w, "Revise a identificação, o nome e o e-mail do contato.", 400)
		return
	}
	var saved json.RawMessage
	ctx := r.Context()
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var permitted bool
		if err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`)`, actor, org).Scan(&permitted); err != nil {
			return err
		}
		if !permitted {
			return pgx.ErrNoRows
		}
		var id pgtype.UUID
		err := tx.QueryRow(ctx, `INSERT INTO rumo.people(id,organization_id,name,email) VALUES(COALESCE($1,gen_random_uuid()),$2,$3,NULLIF($4,'')) ON CONFLICT DO NOTHING RETURNING id`, in.ID, org, in.Name, in.Email).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			var same bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.people p JOIN rumo.audit_events e ON e.resource_id=p.id
            WHERE p.id=$1 AND p.organization_id=$2 AND p.name=$3 AND lower(COALESCE(p.email,''))=lower($4) AND p.archived_at IS NULL AND e.actor_id=$5 AND e.action='person.created')`, in.ID, org, in.Name, in.Email, actor).Scan(&same); err != nil {
				return err
			}
			if !same {
				return cycleError("Já existe um contato com este identificador ou e-mail.")
			}
			id = in.ID
		} else if err != nil {
			return err
		} else {
			if _, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id) VALUES($1,$2,'person.created','person',$3)`, org, actor, id); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT jsonb_build_object('id',id,'name',name,'email',email) FROM rumo.people WHERE id=$1 AND organization_id=$2`, id, org).Scan(&saved)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 201, saved, nil)
}
