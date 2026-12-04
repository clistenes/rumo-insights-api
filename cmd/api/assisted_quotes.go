package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const quoteSellers = `SELECT s.id AS seller,s.name,a.id AS assignment FROM (` + sellerScope + `) s
    JOIN rumo.organizations c ON c.id=$2 AND c.kind='client' AND c.archived_at IS NULL
    LEFT JOIN rumo.portfolio_assignments a ON a.partner_id=s.id AND a.client_id=c.id AND a.revoked_at IS NULL
    WHERE (s.kind='partner' AND a.id IS NOT NULL) OR (s.kind='rumo' AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments p WHERE p.client_id=c.id AND p.revoked_at IS NULL))`
const quoteSellerMatch = `EXISTS(SELECT FROM sellers s WHERE s.seller=q.seller_id AND s.assignment IS NOT DISTINCT FROM q.assignment_id)`
const quoteRelationship = `((q.assignment_id IS NULL AND NOT EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.client_id=q.client_id AND a.revoked_at IS NULL)) OR EXISTS(SELECT FROM rumo.portfolio_assignments a WHERE a.id=q.assignment_id AND a.revoked_at IS NULL))`

func (api accountDesk) assistedQuotes(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, sellers AS (`+quoteSellers+`),owner AS (`+clientScope+`) SELECT jsonb_build_object(
        'owner',EXISTS(SELECT FROM owner),'offers',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',v.offer_id,'seller',s.seller,'sellerName',s.name,
            'revision',v.revision,'label',v.label,'unit',v.unit,'cents',v.amount_cents) ORDER BY s.name,v.label,v.offer_id)
            FROM sellers s JOIN rumo.available_offers v ON v.seller_id=s.seller WHERE ($4 OR `+offerVisible("v.offer_id", "$3")+`)),'[]'),
        'quotes',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',q.id,'reference',q.reference,'sellerName',issuer.name,'valid',q.valid_through,
            'state',q.state,'canDecide',q.state='offered' AND q.valid_through>=`+commercialDay+` AND `+quoteRelationship+`,
            'canWithdraw',q.state='offered' AND `+quoteSellerMatch+`,'at',q.created_at,'decision',q.decided_at,
            'lines',(SELECT jsonb_agg(jsonb_build_object('label',v.label,'kind',v.kind,'unit',v.unit,'revision',l.revision,
                'quantity',l.quantity,'cents',l.unit_cents,'discount',l.discount_cents,'total',l.quantity*l.unit_cents-l.discount_cents)
                ORDER BY l.position) FROM rumo.assisted_quote_lines l JOIN rumo.commercial_offer_revisions v ON (v.offer_id,v.revision)=(l.offer_id,l.revision)
                WHERE l.quote_id=q.id))
            ORDER BY q.created_at DESC,q.id) FROM rumo.assisted_quotes q JOIN rumo.organizations issuer ON issuer.id=q.seller_id
            WHERE q.client_id=$2 AND ($4 OR EXISTS(SELECT FROM rumo.accounts author WHERE author.id=q.actor_id AND author.identity_issuer=$3)) AND (EXISTS(SELECT FROM owner) OR `+quoteSellerMatch+`)),'[]'))
        WHERE EXISTS(SELECT FROM owner) OR EXISTS(SELECT FROM sellers)`, actor, org, api.issuer, api.demo).Scan(&view)
	})
	writeOne(w, 200, view, err)
}

type quoteLine struct {
	Offer    pgtype.UUID `json:"offer"`
	Revision int         `json:"revision"`
	Quantity int         `json:"quantity"`
	Cents    *int64      `json:"cents"`
	Discount int64       `json:"discount"`
}
type quoteInput struct {
	ID, Seller       pgtype.UUID
	Reference, Valid string
	Lines            []quoteLine
}

func (api accountDesk) makeQuote(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in quoteInput
	if !readLimitedJSON(w, r, &in, 32<<10) {
		return
	}
	in.Reference = strings.TrimSpace(in.Reference)
	valid, err := time.Parse(time.DateOnly, in.Valid)
	if !in.ID.Valid || !in.Seller.Valid || !validReviewText(in.Reference, 150) || err != nil || len(in.Lines) < 1 || len(in.Lines) > 50 {
		http.Error(w, "Confira o vendedor, a referência, a validade e os itens da proposta.", 400)
		return
	}
	var gross int64
	seen := map[pgtype.UUID]bool{}
	for _, l := range in.Lines {
		if !l.Offer.Valid || seen[l.Offer] || l.Revision < 1 || l.Quantity < 1 || l.Quantity > 1000000 || l.Cents == nil || *l.Cents < 0 || *l.Cents > 999999999999 ||
			l.Discount < 0 || l.Discount > int64(l.Quantity)*(*l.Cents) {
			http.Error(w, "Confira os preços, quantidades e descontos dos itens.", 400)
			return
		}
		seen[l.Offer] = true
		// Keep the entire quote within exact integer arithmetic in the web client.
		line := int64(l.Quantity) * (*l.Cents)
		if line > 9007199254740991-gross {
			http.Error(w, "O total da proposta excede o limite suportado.", 400)
			return
		}
		gross += line
	}
	ctx := r.Context()
	err = api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var lock, assignment pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+`, sellers AS (`+quoteSellers+`) SELECT c.id,s.assignment FROM rumo.organizations c JOIN sellers s ON s.seller=$3 WHERE c.id=$2 FOR UPDATE OF c`,
			actor, org, in.Seller).Scan(&lock, &assignment)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT id FROM rumo.organizations WHERE id=$1 FOR SHARE`, in.Seller).Scan(&lock); err != nil {
			return err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT q.client_id=$2 AND q.seller_id=$3 AND q.actor_id=$4 AND q.reference=$5 AND q.valid_through=$6 AND
            (SELECT jsonb_agg(jsonb_build_object('offer',l.offer_id,'revision',l.revision,'quantity',l.quantity,'cents',l.unit_cents,'discount',l.discount_cents) ORDER BY l.position)
            FROM rumo.assisted_quote_lines l WHERE l.quote_id=q.id)=$7::jsonb FROM rumo.assisted_quotes q WHERE q.id=$1`, in.ID, org, in.Seller, actor, in.Reference, valid, in.Lines).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O protocolo já corresponde a outra proposta.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.assisted_quotes(id,client_id,seller_id,assignment_id,reference,valid_through,actor_id)
            SELECT $1,$2,$3,$4,$5,$6::date,$7 WHERE $6::date>=`+commercialDay, in.ID, org, in.Seller, assignment, in.Reference, valid, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return cycleError("A proposta precisa de uma validade atual ou futura.")
		}
		for i, l := range in.Lines {
			tag, err = tx.Exec(ctx, `INSERT INTO rumo.assisted_quote_lines(quote_id,seller_id,position,offer_id,revision,quantity,unit_cents,discount_cents)
                SELECT $1,$2,$3,v.offer_id,v.revision,$6,$7,$8 FROM rumo.available_offers v WHERE v.offer_id=$4 AND v.revision=$5 AND v.seller_id=$2
                AND ($10 OR `+offerVisible("v.offer_id", "$9")+`) AND (v.amount_cents IS NULL OR v.amount_cents=$7)`, in.ID, in.Seller, i+1, l.Offer, l.Revision, l.Quantity, *l.Cents, l.Discount, api.issuer, api.demo)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return cycleError("Uma oferta ou seu preço mudou. Confira os itens vigentes.")
			}
		}
		return quoteAudit(ctx, tx, org, actor, in.ID, "offered")
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	writeOne(w, 201, map[string]any{"id": in.ID}, nil)
}

func quoteAudit(ctx context.Context, tx pgx.Tx, org, actor, id pgtype.UUID, state string) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id)
        VALUES($1,$2,$3,'assisted_quote',$4)`, org, actor, "commercial.quote_"+state, id)
	return err
}

func (api accountDesk) decideQuote(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var id pgtype.UUID
	var in struct{ State string }
	if id.Scan(chi.URLParam(r, "quote")) != nil {
		http.Error(w, "Protocolo inválido.", 400)
		return
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.State != "accepted" && in.State != "declined" && in.State != "withdrawn" {
		http.Error(w, "Escolha uma decisão.", 400)
		return
	}
	ctx := r.Context()
	err := api.clientOperation(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var previous string
		var decider pgtype.UUID
		var valid bool
		err := tx.QueryRow(ctx, accessSQL+`, sellers AS (`+quoteSellers+`) SELECT q.state,q.decided_by,
            q.valid_through>=`+commercialDay+` AND `+quoteRelationship+` FROM rumo.assisted_quotes q JOIN rumo.organizations c ON c.id=q.client_id
            WHERE q.id=$3 AND q.client_id=$2 AND ($6 OR EXISTS(SELECT FROM rumo.accounts author WHERE author.id=q.actor_id AND author.identity_issuer=$5)) AND CASE WHEN $4='withdrawn' THEN `+quoteSellerMatch+` ELSE EXISTS(`+clientScope+`) END FOR UPDATE OF c,q`,
			actor, org, id, in.State, api.issuer, api.demo).Scan(&previous, &decider, &valid)
		if err != nil {
			return err
		}
		if previous == in.State && decider == actor {
			return nil
		}
		if previous != "offered" || (in.State != "withdrawn" && !valid) {
			return cycleError("Esta proposta já teve uma decisão, venceu ou pertence a outra contratação.")
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.assisted_quotes SET state=$2,decided_by=$3,decided_at=clock_timestamp() WHERE id=$1`, id, in.State, actor)
		if err != nil {
			return err
		}
		return quoteAudit(ctx, tx, org, actor, id, in.State)
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
