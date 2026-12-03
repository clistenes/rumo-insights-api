//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const sellerScope = `SELECT DISTINCT o.id,o.name,o.kind FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id
    WHERE o.archived_at IS NULL AND ((o.kind='rumo' AND g.role_code IN ('rumo_admin','commercial','finance'))
       OR (o.kind='partner' AND g.role_code='partner_admin'))`

func (api demoAPI) sellers(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, seller AS (`+sellerScope+`) SELECT jsonb_agg(to_jsonb(seller) ORDER BY name,id)
        FROM seller HAVING count(*)>0`, actorID(r)).Scan(&data)
	writeOne(w, 200, data, err)
}

const offerFields = `jsonb_build_object('revision',v.revision,'label',v.label,'description',v.description,'kind',v.kind,'unit',v.unit,
    'plan',v.plan_id,'cents',v.amount_cents,'starts',v.starts_on,'ends',v.ends_on,'available',v.available,'at',v.recorded_at)`

func (api demoAPI) sellerCatalog(w http.ResponseWriter, r *http.Request) {
	id, ok := routeID(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, sellers AS (`+sellerScope+`) SELECT jsonb_build_object('name',s.name,'kind',s.kind,
        'plans',CASE WHEN s.kind='rumo' THEN (SELECT COALESCE(jsonb_agg(jsonb_build_object('id',p.id,'label',p.label) ORDER BY p.label),'[]') FROM rumo.commercial_plans p) ELSE '[]'::jsonb END,
        'offers',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',o.id,'current',a.revision,'history',
            (SELECT jsonb_agg(`+offerFields+` ORDER BY v.revision DESC) FROM rumo.commercial_offer_revisions v WHERE v.offer_id=o.id))
            ORDER BY newest.label,o.id) FROM rumo.commercial_offers o LEFT JOIN rumo.available_offers a ON a.offer_id=o.id
            JOIN LATERAL (SELECT label FROM rumo.commercial_offer_revisions v WHERE v.offer_id=o.id ORDER BY revision DESC LIMIT 1) newest ON true
            WHERE o.seller_id=s.id),'[]')) FROM sellers s WHERE s.id=$2`, actorID(r), id).Scan(&data)
	writeOne(w, 200, data, err)
}

type sellerOffer struct {
	ID, Plan                                     pgtype.UUID
	Revision                                     int
	Label, Description, Kind, Unit, Starts, Ends string
	Cents                                        *int64
	Available                                    bool
}

func (api demoAPI) saveOffer(w http.ResponseWriter, r *http.Request) {
	seller, ok := routeID(w, r)
	if !ok {
		return
	}
	var in sellerOffer
	if !readLimitedJSON(w, r, &in, 20<<10) {
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	in.Description = strings.TrimSpace(in.Description)
	starts, err := time.Parse(time.DateOnly, in.Starts)
	ends, endErr := time.Parse(time.DateOnly, in.Ends)
	if !in.ID.Valid || in.Revision < 0 || !validReviewText(in.Label, 150) || !validReviewText(in.Description, 2000) ||
		!slices.Contains([]string{"evaluation", "subscription", "addon", "service"}, in.Kind) ||
		!slices.Contains([]string{"evaluation", "month", "eligible", "organization", "service", "unit"}, in.Unit) ||
		err != nil || in.Ends != "" && (endErr != nil || ends.Before(starts)) ||
		in.Cents != nil && (*in.Cents < 0 || *in.Cents > 999999999999) {
		http.Error(w, "Confira a oferta, a unidade, o preço em centavos e a vigência.", 400)
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, accessSQL+` SELECT o.kind FROM rumo.organizations o WHERE o.id=$2 AND o.id IN (SELECT id FROM (`+sellerScope+`) s) FOR UPDATE OF o`, actorID(r), seller).Scan(&kind)
		if err != nil {
			return err
		}
		if in.Plan.Valid {
			if kind != "rumo" || in.Kind != "subscription" && in.Kind != "evaluation" {
				return cycleError("O vínculo com o plano se aplica às licenças da Rumo.")
			}
			var exists bool
			if err = tx.QueryRow(ctx, `SELECT true FROM rumo.commercial_plans WHERE id=$1`, in.Plan).Scan(&exists); err != nil {
				return err
			}
		}
		var rev int
		err = tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.commercial_offer_revisions WHERE seller_id=$1 AND offer_id=$2`, seller, in.ID).Scan(&rev)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("A oferta mudou. Consulte a revisão atual.")
		}
		if rev == 0 {
			tag, err := tx.Exec(ctx, `INSERT INTO rumo.commercial_offers(seller_id,id) VALUES($1,$2) ON CONFLICT(id) DO NOTHING`, seller, in.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return cycleError("Escolha outro identificador para a oferta.")
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.commercial_offer_revisions(seller_id,offer_id,revision,label,description,kind,unit,plan_id,amount_cents,starts_on,ends_on,available,author_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text::date,NULLIF($11,'')::date,$12,$13)`, seller, in.ID, rev+1, in.Label, in.Description, in.Kind, in.Unit, in.Plan, in.Cents, in.Starts, in.Ends, in.Available, actorID(r))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'commercial.offer_saved','offer',$3,jsonb_build_object('revision',$4::int))`, seller, actorID(r), in.ID, rev+1)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
