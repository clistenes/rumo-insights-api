package main

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
)

// Partners are also tutorial targets. Return only aggregate information about
// the portfolio and staff. Contract data belongs to the partner itself.
func (api accountDesk) helpPartners(w http.ResponseWriter, r *http.Request) {
	var rows json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, partners AS (
            SELECT o.id,o.name,o.kind,o.document_number FROM rumo.organizations o
            WHERE EXISTS(SELECT FROM administrator) AND o.kind='partner' AND o.archived_at IS NULL AND rumo.organization_in_issuer(o.id,$2)
          ), portfolio AS (
            SELECT a.id,a.partner_id,a.white_label FROM partners p JOIN rumo.portfolio_assignments a ON a.partner_id=p.id
            JOIN rumo.organizations c ON c.id=a.client_id AND c.kind='client' AND c.archived_at IS NULL
            WHERE a.revoked_at IS NULL AND rumo.organization_in_issuer(c.id,$2)
          ), staff AS (`+partnerStaff+`), team AS (
            SELECT s.organization_id,s.id,EXISTS(SELECT FROM portfolio p JOIN rumo.current_portfolio_seats seat ON seat.assignment_id=p.id
                WHERE p.partner_id=s.organization_id AND seat.account_id=s.id AND seat.access_mode<>'revoked') AS assigned
            FROM staff s JOIN partners p ON p.id=s.organization_id WHERE s.identity_issuer=$2
          )
          SELECT COALESCE(jsonb_agg(jsonb_build_object('id',o.id,'kind',o.kind,'name',o.name,'document',o.document_number,
            'portfolio',(SELECT jsonb_build_object('clients',count(*),'private',count(*) FILTER (WHERE white_label))
                         FROM portfolio WHERE partner_id=o.id),
            'team',(SELECT jsonb_build_object('consultants',count(*),'assigned',count(*) FILTER (WHERE assigned))
                    FROM team WHERE organization_id=o.id),
            'brand',(SELECT jsonb_build_object('reference',b.reference,'starts',b.starts_on,'ends',b.ends_on,
                     'showRumo',b.show_rumo,'showPrivate',b.show_private,'revision',b.revision)
                     FROM rumo.method_brand_terms b WHERE b.contracting_party=o.id ORDER BY b.revision DESC LIMIT 1),
            'contracts',ARRAY(SELECT jsonb_build_object('reference',c.reference,'starts',t.starts_on,'ends',t.ends_on,'plan',p.label)
                     FROM rumo.capacity_contracts c LEFT JOIN rumo.current_capacity_terms t ON t.contract_id=c.id
                     LEFT JOIN rumo.commercial_plans p ON p.id=t.plan_id
                     WHERE c.organization_id=o.id ORDER BY c.reference,c.id)
          ) ORDER BY o.name,o.id),'[]') FROM partners o
          HAVING EXISTS(SELECT FROM administrator)`, actor, api.issuer).Scan(&rows)
	})
	writeOne(w, 200, rows, err)
}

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
