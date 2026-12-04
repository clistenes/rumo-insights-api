package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Resolve each seat against the particular assignment when a client has several partners.
const requestAssignments = `SELECT a.id,p.name,a.client_id FROM rumo.portfolio_assignments a JOIN rumo.organizations p ON p.id=a.partner_id
    WHERE a.client_id=$2 AND a.revoked_at IS NULL AND p.archived_at IS NULL AND (EXISTS(` + clientScope + `)
    OR p.id IN (` + partnerManagers + `) OR EXISTS(SELECT FROM grants g JOIN rumo.current_portfolio_seats s ON s.account_id=$1
        WHERE g.organization_id=p.id AND g.role_code='partner_consultant' AND s.assignment_id=a.id AND s.access_mode='edit'))`

func (api accountDesk) cycleRequests(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, assignments AS (`+requestAssignments+`), owner AS (`+clientScope+`)
        SELECT jsonb_build_object('assignments',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'name',name) ORDER BY name,id) FROM assignments),'[]'),
        'requests',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',r.id,'state',r.state,'at',r.requested_at,'decision',r.decided_at)
        ORDER BY r.requested_at DESC,r.id) FROM rumo.cycle_requests r WHERE r.client_id=$2 AND ($4 OR EXISTS(SELECT FROM rumo.accounts a WHERE a.id=r.requested_by AND a.identity_issuer=$3)) AND (EXISTS(SELECT FROM owner) OR r.assignment_id IN (SELECT id FROM assignments))),'[]'))
        WHERE EXISTS(SELECT FROM owner) OR EXISTS(SELECT FROM assignments)`, actor, org, api.issuer, api.demo).Scan(&view)
	})
	writeOne(w, 200, view, err)
}

func (api accountDesk) newCycleRequest(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct{ ID, Assignment pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Identificador de pedido inválido.", 400)
		return
	}
	ctx := r.Context()
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var lock pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+`, assignments AS (`+requestAssignments+`) SELECT o.id FROM rumo.organizations o WHERE o.id=$2 AND
            ((EXISTS(`+clientScope+`) AND $3::uuid IS NULL AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.client_id=$2 AND a.revoked_at IS NULL))
            OR $3 IN (SELECT id FROM assignments)) FOR UPDATE OF o`, actor, org, in.Assignment).Scan(&lock)
		if err != nil {
			return err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT client_id=$1 AND requested_by=$2 AND assignment_id IS NOT DISTINCT FROM $3 FROM rumo.cycle_requests WHERE id=$4`, org, actor, in.Assignment, in.ID).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O protocolo já corresponde a outro pedido.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_requests(id,client_id,assignment_id,requested_by) VALUES($1,$2,$3,$4)`, in.ID, org, in.Assignment, actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id) VALUES($1,$2,'cycle.requested','cycle_request',$3)`, org, actor, in.ID)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	writeOne(w, 202, map[string]any{"id": in.ID}, nil)
}

func (api accountDesk) commercialCycleRequests(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',r.id,'state',r.state,'at',r.requested_at,
        'decision',r.decided_at,'origin',COALESCE(r.partner_name,r.client_name),'partner',r.partner_id IS NOT NULL) ORDER BY r.requested_at DESC,r.id),'[]')
        FROM rumo.current_cycle_requests r WHERE ($3 OR EXISTS(SELECT FROM rumo.accounts a WHERE a.id=r.requested_by AND a.identity_issuer=$2)) HAVING EXISTS(SELECT FROM administrator) OR `+commercialActor, actor, api.issuer, api.demo).Scan(&view)
	})
	writeOne(w, 200, view, err)
}

func (api accountDesk) decideCycleRequest(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "request")) != nil {
		http.Error(w, "Protocolo inválido.", 400)
		return
	}
	var org pgtype.UUID
	central := chi.URLParam(r, "id") == ""
	if !central {
		var ok bool
		org, ok = routeID(w, r)
		if !ok {
			return
		}
	}
	state := "withdrawn"
	scope := `r.client_id=$2 AND (EXISTS(` + clientScope + `) OR r.assignment_id IN (SELECT id FROM (` + requestAssignments + `) assignments))`
	if central {
		state = "received"
		scope = `$2::uuid IS NULL AND EXISTS(SELECT FROM rumo.current_cycle_requests now WHERE now.id=r.id) AND (EXISTS(SELECT FROM administrator) OR ` + commercialActor + `)`
	}
	ctx := r.Context()
	decide := func(tx pgx.Tx, actor pgtype.UUID) error {
		var previous string
		var client, author pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+` SELECT r.state,r.client_id,r.decided_by FROM rumo.cycle_requests r WHERE r.id=$3 AND ($5 OR EXISTS(SELECT FROM rumo.accounts a WHERE a.id=r.requested_by AND a.identity_issuer=$4)) AND `+scope+` FOR UPDATE OF r`,
			actor, org, id, api.issuer, api.demo).Scan(&previous, &client, &author)
		if err != nil {
			return err
		}
		if previous == state && author == actor {
			return nil
		}
		if previous != "requested" {
			return cycleError("O pedido já teve uma decisão. Consulte o protocolo.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.cycle_requests SET state=$2,decided_at=clock_timestamp(),decided_by=$3 WHERE id=$1`, id, state, actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id) VALUES($1,$2,$3,'cycle_request',$4)`, client, actor, "cycle.request_"+state, id)
		return err
	}
	var err error
	if central {
		err = api.run(r, decide)
	} else {
		err = api.clientOperation(r, org, decide)
	}
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) cycleRequestRoutes(r chi.Router) {
	r.Get("/organizations/{id}/cycle-requests", api.cycleRequests)
	r.Post("/organizations/{id}/cycle-requests", api.newCycleRequest)
	r.Post("/organizations/{id}/cycle-requests/{request}/withdraw", api.decideCycleRequest)
	r.Get("/commercial/cycle-requests", api.commercialCycleRequests)
	r.Post("/commercial/cycle-requests/{request}/receive", api.decideCycleRequest)
}
