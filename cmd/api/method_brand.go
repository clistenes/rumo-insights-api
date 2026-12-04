package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const brandParties = `SELECT o.id,o.name,o.kind FROM rumo.organizations o WHERE EXISTS(SELECT FROM administrator)
    AND o.archived_at IS NULL AND (o.kind='partner' OR (o.kind='client' AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.client_id=o.id AND a.revoked_at IS NULL)))`

func (api accountDesk) brandContracts(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, parties AS (`+brandParties+`) SELECT COALESCE(jsonb_agg(jsonb_build_object('id',p.id,'name',p.name,'kind',p.kind,
        'history',COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',t.revision,'reference',t.reference,'starts',t.starts_on,'ends',t.ends_on,
            'showRumo',t.show_rumo,'showPrivate',t.show_private,'at',t.recorded_at) ORDER BY t.revision DESC) FROM rumo.method_brand_terms t WHERE t.contracting_party=p.id),'[]'))
        ORDER BY p.name,p.id),'[]') FROM parties p WHERE ($3 OR rumo.organization_in_issuer(p.id,$2)) HAVING EXISTS(SELECT FROM administrator)`, actor, api.issuer, api.demo).Scan(&data)
	})
	writeOne(w, 200, data, err)
}

func (api accountDesk) saveBrandContract(w http.ResponseWriter, r *http.Request) {
	party, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision                int
		Reference, Starts, Ends string
		ShowRumo, ShowPrivate   bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Reference = strings.TrimSpace(in.Reference)
	starts, err := time.Parse(time.DateOnly, in.Starts)
	ends, endErr := time.Parse(time.DateOnly, in.Ends)
	if err != nil || endErr != nil || ends.Before(starts) || in.Revision < 0 || !validReviewText(in.Reference, 150) {
		http.Error(w, "Informe a referência e a vigência do contrato.", 400)
		return
	}
	ctx := r.Context()
	err = api.organization(r, party, func(tx pgx.Tx, actor pgtype.UUID) error {
		var lock pgtype.UUID
		var kind string
		if err := tx.QueryRow(ctx, `SELECT id FROM rumo.organizations WHERE id=$1 FOR UPDATE`, party).Scan(&lock); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, accessSQL+`, parties AS (`+brandParties+`) SELECT kind FROM parties WHERE id=$2`, actor, party).Scan(&kind)
		if err != nil {
			return err
		}
		if kind != "partner" && in.ShowPrivate {
			return cycleError("A condição de marca própria se aplica aos contratos de parceira.")
		}
		var revision int
		if err = tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.method_brand_terms WHERE contracting_party=$1`, party).Scan(&revision); err != nil {
			return err
		}
		if revision != in.Revision {
			return cycleError("A configuração contratual mudou. Consulte a edição atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.method_brand_terms(contracting_party,revision,reference,starts_on,ends_on,show_rumo,show_private,author_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			party, revision+1, in.Reference, starts, ends, in.ShowRumo, in.ShowPrivate, actor)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'commercial.method_brand_saved','organization',$1,jsonb_build_object('revision',$3::int))`, party, actor, revision+1)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

func (api accountDesk) brandRoutes(r chi.Router) {
	r.Get("/commercial/method-brand", api.brandContracts)
	r.Post("/commercial/method-brand/{id}", api.saveBrandContract)
}
