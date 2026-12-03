//go:build rumo_demo

package main

import (
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"
	"time"
)

func (api demoAPI) contractAccessGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/v1/organizations/{id}"
		pattern := chi.RouteContext(r.Context()).RoutePattern()
		if !strings.HasPrefix(pattern, prefix) {
			next.ServeHTTP(w, r)
			return
		}
		route := strings.TrimPrefix(pattern, prefix)
		// Contract administration has its own commercial and client scopes.
		if route == "/contract-access" || route == "/notifications/inbox" {
			next.ServeHTTP(w, r)
			return
		}
		org, ok := routeID(w, r)
		if !ok {
			return
		}
		var mode string
		if err := api.db.QueryRow(r.Context(), `SELECT rumo.contract_access($1)`, org).Scan(&mode); err != nil {
			apiError(w, err)
			return
		}
		read := r.Method == http.MethodGet
		if mode == "active" || mode == "warning" || ((mode == "export" || mode == "read_only") && (read || route == "/portability")) ||
			(mode == "signed_only" && read && (route == "/signed-documents" || route == "/signed-documents/{cycleID}/{docID}/{format}")) {
			next.ServeHTTP(w, r)
			return
		}
		if route == "/capacity" {
			var allowed bool
			if err := api.db.QueryRow(r.Context(), accessSQL+` SELECT EXISTS(`+directContractScope+`)`, actorID(r), org).Scan(&allowed); err != nil {
				apiError(w, err)
				return
			}
			if allowed {
				next.ServeHTTP(w, r)
				return
			}
		}
		apiError(w, pgx.ErrNoRows)
	})
}

func (api demoAPI) contractAccess(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, manager AS (`+directContractScope+`), allowed AS (SELECT id FROM manager UNION `+clientScope+`)
      SELECT jsonb_build_object('access',rumo.contract_access($2),'manager',EXISTS(SELECT FROM manager),
      'revision',COALESCE((SELECT max(revision) FROM rumo.contract_access_changes WHERE organization_id=$2),0),
      'history',ARRAY(SELECT jsonb_build_object('contract',contract_id,'revision',revision,'state',state,'effective',effective_on,
        'through',export_through,'reason',reason,'at',recorded_at) FROM rumo.contract_access_changes WHERE organization_id=$2 ORDER BY revision DESC))
      WHERE EXISTS(SELECT FROM allowed)`, actorID(r), org).Scan(&data)
	writeOne(w, 200, data, err)
}

func (api demoAPI) changeContractAccess(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		Contract                          pgtype.UUID
		Revision                          int
		State, Effective, Through, Reason string
	}
	if !readJSON(w, r, &in) {
		return
	}
	start, err := time.Parse(time.DateOnly, in.Effective)
	if err != nil || !in.Contract.Valid || in.Revision < 0 || !validReviewText(in.Reason, 1000) ||
		(in.State != "ended" && in.State != "active" && in.State != "arrears") || (in.State != "ended" && in.Through != "") {
		http.Error(w, "Confira o contrato, a situação, a data e o motivo.", 400)
		return
	}
	var through *time.Time
	if in.State == "ended" {
		end := start.AddDate(0, 0, 14)
		if in.Through != "" {
			custom, err := time.Parse(time.DateOnly, in.Through)
			if err != nil || custom.Before(end) {
				http.Error(w, "Preserve pelo menos os 15 dias corridos de consulta.", 400)
				return
			}
			end = custom
		}
		through = &end
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var authorized pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+directContractScope+`) FOR UPDATE OF o`, actorID(r), org).Scan(&authorized); err != nil {
			return err
		}
		var exists, applicable bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.capacity_contracts WHERE id=$2 AND organization_id=$1),$3::date<=`+commercialDay, org, in.Contract, start).Scan(&exists, &applicable)
		if err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if !applicable {
			return cycleError("A data de efeito precisa ser hoje ou anterior.")
		}
		var rev int
		var previous string
		var previousStart, previousThrough *time.Time
		var previousContract pgtype.UUID
		err = tx.QueryRow(ctx, `SELECT revision,state,effective_on,export_through,contract_id FROM rumo.contract_access_changes WHERE organization_id=$1 ORDER BY revision DESC LIMIT 1`, org).Scan(&rev, &previous, &previousStart, &previousThrough, &previousContract)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if in.Revision != rev {
			return cycleError("A situação contratual mudou. Confira a revisão vigente.")
		}
		if previousStart != nil && start.Before(*previousStart) {
			return cycleError("A data antecede a ocorrência contratual vigente.")
		}
		if previous == in.State && (in.State != "ended" || previousContract != in.Contract || !start.Equal(*previousStart) || !through.After(*previousThrough)) {
			return cycleError("Para ampliar o prazo, mantenha o contrato e a data do encerramento e informe uma nova data final.")
		}
		if previous == "ended" && in.State == "arrears" {
			return cycleError("Registre a reativação antes de informar um atraso posterior.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.contract_access_changes(organization_id,revision,contract_id,state,effective_on,export_through,reason,author_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, org, rev+1, in.Contract, in.State, start, through, in.Reason, actorID(r))
		if err != nil {
			return err
		}
		if err = enqueueNotice(ctx, tx, org, "contract", fmt.Sprintf("%d:change", rev+1), contractNotice(in.State, through), nil); err != nil {
			return err
		}
		if previous == "" {
			previous = "active"
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            VALUES($1,$2,'contract.access_changed','contract',$3,jsonb_build_object('previous',$4::text,'current',$5::text,'reason',$6::text))`,
			org, actorID(r), in.Contract, previous, in.State, in.Reason)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

const signedOriginalScope = ` FROM rumo.cycle_documents d JOIN rumo.document_originals f ON (f.cycle_id,f.document_id)=(d.cycle_id,d.id)
    WHERE d.organization_id=$2 AND EXISTS(SELECT FROM allowed) AND d.kind IN ('technical_report','executive_report')
    AND EXISTS(SELECT FROM rumo.report_revisions rr WHERE rr.cycle_id=d.cycle_id AND rr.document_id=d.id AND rr.state='signed') AND ` + documentVisible

func (api demoAPI) signedDocuments(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT COALESCE(jsonb_agg(jsonb_build_object(
        'cycle',d.cycle_id,'document',d.id,'title',d.title,'version',d.version,'name',f.name,'format',f.format) ORDER BY d.created_at DESC,f.format),'[]')`+
		signedOriginalScope+` HAVING EXISTS(SELECT FROM allowed)`, actorID(r), org).Scan(&data)
	writeOne(w, 200, data, err)
}
func (api demoAPI) signedOriginal(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	cycle, ok := cycleRouteID(w, r)
	if !ok {
		return
	}
	var doc pgtype.UUID
	if doc.Scan(chi.URLParam(r, "docID")) != nil {
		http.Error(w, "Documento inválido.", 400)
		return
	}
	var filename string
	var data []byte
	err := api.db.QueryRow(r.Context(), accessSQL+`, allowed AS (`+clientScope+`) SELECT f.name,f.content`+signedOriginalScope+
		` AND d.cycle_id=$3 AND d.id=$4 AND f.format=$5`, actorID(r), org, cycle, doc, chi.URLParam(r, "format")).Scan(&filename, &data)
	if err != nil {
		apiError(w, err)
		return
	}
	downloadPrivate(w, filename, data)
}
