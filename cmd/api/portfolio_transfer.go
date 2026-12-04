package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"slices"
)

const transferProjection = `jsonb_build_object('id',t.id,'company',c.name,'organization',t.organization_id,
    'destination',t.destination,'destinationName',COALESCE(p.name,'Contratação direta'),'whiteLabel',t.white_label,
    'basis',t.basis,'file',t.file_name,'sha256',t.sha256,'at',t.requested_at,'status',t.status,'reason',t.decision_reason)`
const transferTables = ` FROM rumo.portfolio_transfers t JOIN rumo.organizations c ON c.id=t.organization_id LEFT JOIN rumo.organizations p ON p.id=t.destination`
const transferReviewer = `(t.destination IN (` + partnerManagers + `) OR (t.destination IS NULL AND EXISTS(SELECT FROM administrator)))`
const transferIssuer = `COALESCE((SELECT identity_issuer FROM rumo.accounts WHERE id=t.requested_by),'')`
const transferOwner = `EXISTS(SELECT FROM grants g WHERE g.organization_id=t.organization_id AND g.role_code='client_admin')`

func (api accountDesk) transferDesk(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT jsonb_build_object(
        'current',ARRAY(SELECT jsonb_build_object('id',a.id,'name',p.name) FROM rumo.portfolio_assignments a JOIN rumo.organizations p ON p.id=a.partner_id
            WHERE a.client_id=$2 AND a.revoked_at IS NULL ORDER BY a.id),
        'requests',ARRAY(SELECT `+transferProjection+transferTables+` WHERE t.organization_id=$2 AND `+transferIssuer+`=$3 ORDER BY t.requested_at DESC))
        WHERE EXISTS(SELECT FROM allowed) AND rumo.contract_access($2) NOT IN ('expired','signed_only')`, actor, org, api.issuer).Scan(&data)
	})
	writeOne(w, 200, data, err)
}
func (api accountDesk) incomingTransfers(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT COALESCE(jsonb_agg(`+transferProjection+` ORDER BY t.requested_at DESC),'[]')`+transferTables+
			` WHERE t.status='pending' AND `+transferIssuer+`=$2 AND `+transferReviewer+` HAVING EXISTS(SELECT FROM administrator) OR EXISTS(`+partnerManagers+`)`, actor, api.issuer).Scan(&data)
	})
	writeOne(w, 200, data, err)
}
func (api accountDesk) transferAuthorization(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "transferID")) != nil {
		http.Error(w, "Pedido inválido.", 400)
		return
	}
	var file privateAttachment
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT file_name,authorization_file FROM rumo.portfolio_transfers t WHERE t.id=$2 AND `+transferIssuer+`=$3 AND
        ((`+transferOwner+` AND rumo.contract_access(t.organization_id) NOT IN ('expired','signed_only')) OR (t.status='pending' AND `+transferReviewer+`))`, actor, id, api.issuer).Scan(&file.Name, &file.Data)
	})
	if err != nil {
		apiError(w, err)
		return
	}
	downloadPrivate(w, file.Name, file.Data)
}

const activeAssignments = `ARRAY(SELECT id FROM rumo.portfolio_assignments WHERE client_id=$1 AND revoked_at IS NULL ORDER BY id)`

func (api accountDesk) requestTransfer(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		ID, Destination pgtype.UUID
		WhiteLabel      bool
		Previous        []pgtype.UUID
		Basis           string
		File            privateAttachment
	}
	if !readLimitedJSON(w, r, &in, 6<<20) {
		return
	}
	if !in.ID.Valid || !in.File.valid() || !validReviewText(in.Basis, 2000) || (!in.Destination.Valid && in.WhiteLabel) {
		http.Error(w, "Informe o destino, o fundamento contratual e o original da autorização.", 400)
		return
	}
	slices.SortFunc(in.Previous, func(a, b pgtype.UUID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) })
	ctx := r.Context()
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var locked pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+clientScope+`) AND rumo.contract_access(o.id) IN ('active','warning') FOR UPDATE OF o`, actor, org).Scan(&locked); err != nil {
			return err
		}
		var same bool
		err := tx.QueryRow(ctx, `SELECT requested_by=$3 AND destination IS NOT DISTINCT FROM $4 AND basis=$5 AND white_label=$6 AND file_name=$7 AND sha256=$8
            AND previous_assignments=COALESCE($9::uuid[],'{}') FROM rumo.portfolio_transfers WHERE id=$1 AND organization_id=$2`, in.ID, org, actor, in.Destination, in.Basis, in.WhiteLabel, in.File.Name, digest(in.File.Data), in.Previous).Scan(&same)
		if err == nil {
			if same {
				return nil
			}
			return cycleError("O identificador já pertence a outro pedido.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var previous []pgtype.UUID
		var valid, already bool
		err = tx.QueryRow(ctx, `SELECT `+activeAssignments+`,$2::uuid IS NULL OR EXISTS(SELECT FROM rumo.organizations WHERE id=$2 AND kind='partner' AND archived_at IS NULL),
            EXISTS(SELECT FROM rumo.portfolio_assignments WHERE partner_id=$2 AND client_id=$1 AND revoked_at IS NULL)`, org, in.Destination).Scan(&previous, &valid, &already)
		if err != nil {
			return err
		}
		if !valid {
			return pgx.ErrNoRows
		}
		if !slices.Equal(previous, in.Previous) || already || (!in.Destination.Valid && len(previous) == 0) {
			return cycleError("Confira a carteira atual e escolha um destino diferente.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.portfolio_transfers(id,organization_id,previous_assignments,destination,white_label,basis,file_name,authorization_file,requested_by)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, in.ID, org, previous, in.Destination, in.WhiteLabel, in.Basis, in.File.Name, in.File.Data, actor)
		if err != nil {
			return err
		}
		return transferAudit(ctx, tx, org, actor, in.ID, "requested")
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func transferAudit(ctx context.Context, tx pgx.Tx, org, actor, id pgtype.UUID, event string) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,resource_type,resource_id,action) VALUES($1,$2,'portfolio_transfer',$3,$4)`, org, actor, id, "portfolio.transfer_"+event)
	return err
}
func (api accountDesk) decideTransfer(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "transferID")) != nil {
		http.Error(w, "Pedido inválido.", 400)
		return
	}
	var in struct{ Decision, Reason string }
	if !readJSON(w, r, &in) {
		return
	}
	if (in.Decision != "completed" && in.Decision != "declined" && in.Decision != "cancelled") || !validReviewText(in.Reason, 2000) {
		http.Error(w, "Informe a decisão e seu fundamento.", 400)
		return
	}
	ctx := r.Context()
	err := api.run(r, func(tx pgx.Tx, actor pgtype.UUID) error {
		var org, dest, requester, decider pgtype.UUID
		var status string
		var previous []pgtype.UUID
		var brand bool
		err := tx.QueryRow(ctx, accessSQL+` SELECT t.organization_id,t.destination,t.requested_by,t.decided_by,t.status,t.previous_assignments,t.white_label
            FROM rumo.portfolio_transfers t JOIN rumo.organizations o ON o.id=t.organization_id
            WHERE t.id=$2 AND `+transferIssuer+`=$4 AND o.archived_at IS NULL AND (($3='cancelled' AND `+transferOwner+`) OR ($3<>'cancelled' AND `+transferReviewer+`))
            FOR UPDATE OF o,t`, actor, id, in.Decision, api.issuer).Scan(&org, &dest, &requester, &decider, &status, &previous, &brand)
		if err != nil {
			return err
		}
		if status != "pending" {
			if status == in.Decision && decider == actor {
				return nil
			}
			return cycleError("O pedido já recebeu uma decisão.")
		}
		if requester == actor && in.Decision != "cancelled" {
			return cycleError("A validação do destino exige outra pessoa autorizada.")
		}
		var edge pgtype.UUID
		if in.Decision == "completed" {
			var matches, authorized bool
			err = tx.QueryRow(ctx, accessSQL+` SELECT ARRAY(SELECT id FROM rumo.portfolio_assignments WHERE client_id=$2 AND revoked_at IS NULL ORDER BY id)=$3::uuid[],EXISTS(`+clientScope+`)`, requester, org, previous).Scan(&matches, &authorized)
			if err != nil {
				return err
			}
			if !matches || !authorized {
				return cycleError("A carteira ou a autorização de origem mudou. Solicite uma nova análise.")
			}
			if err = revokeTransferredAccess(ctx, tx, org, previous); err != nil {
				return err
			}
			if dest.Valid {
				err = tx.QueryRow(ctx, `INSERT INTO rumo.portfolio_assignments(client_id,partner_id,white_label)
                    SELECT $1,id,$3 FROM rumo.organizations WHERE id=$2 AND kind='partner' AND archived_at IS NULL RETURNING id`, org, dest, brand).Scan(&edge)
				if err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.portfolio_transfers SET status=$2,decided_by=$3,decided_at=clock_timestamp(),decision_reason=$4,new_assignment=$5 WHERE id=$1`,
			id, in.Decision, actor, in.Reason, edge)
		if err != nil {
			return err
		}
		return transferAudit(ctx, tx, org, actor, id, in.Decision)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func revokeTransferredAccess(ctx context.Context, tx pgx.Tx, org pgtype.UUID, previous []pgtype.UUID) error {
	_, err := tx.Exec(ctx, `WITH prior AS (UPDATE rumo.portfolio_assignments SET revoked_at=clock_timestamp()
            WHERE client_id=$1 AND id=ANY($2::uuid[]) AND revoked_at IS NULL RETURNING partner_id),
        staff AS (SELECT p.id,p.email FROM rumo.people p JOIN prior ON prior.partner_id=p.organization_id),
        grants AS (UPDATE rumo.access_grants g SET revoked_at=clock_timestamp() FROM rumo.accounts a JOIN staff s ON s.id=a.person_id
            WHERE a.id=g.account_id AND g.organization_id=$1 AND g.revoked_at IS NULL)
        UPDATE rumo.document_invitations i SET revoked_at=clock_timestamp(),code_hash=NULL FROM rumo.cycles c
            WHERE i.cycle_id=c.id AND c.organization_id=$1 AND i.revoked_at IS NULL AND EXISTS(SELECT FROM staff WHERE lower(email)=lower(i.recipient))`, org, previous)
	return err
}

func (api accountDesk) transferRoutes(r chi.Router) {
	r.Get("/organizations/{id}/transfers", api.transferDesk)
	r.Post("/organizations/{id}/transfers", api.requestTransfer)
	r.Get("/portfolio/transfers", api.incomingTransfers)
	r.Get("/portfolio/transfers/{transferID}/authorization", api.transferAuthorization)
	r.Post("/portfolio/transfers/{transferID}/decision", api.decideTransfer)
}
