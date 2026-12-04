package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type portableFile struct {
	Entry    string    `json:"entry"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	ID       string    `json:"id"`
	Revision int       `json:"revision"`
	Author   string    `json:"author"`
	At       time.Time `json:"at"`
	Links    []string  `json:"links"`
	Title    string    `json:"title"`
	Media    string    `json:"media"`
	SHA256   string    `json:"sha256"`
	Size     int       `json:"size"`
}
type portableCycle struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Year       int             `json:"year"`
	Snapshot   json.RawMessage `json:"snapshot"`
	Assessment *assessmentView `json:"assessment,omitempty"`
	Files      []portableFile  `json:"files"`
}
type portableManifest struct {
	Schema       int             `json:"schema"`
	Organization string          `json:"organization"`
	Name         string          `json:"name"`
	At           time.Time       `json:"at"`
	KeyID        string          `json:"keyId"`
	Cycles       []portableCycle `json:"cycles"`
}

func (api accountDesk) withPortability(w http.ResponseWriter, r *http.Request, restore bool, fn func(pgx.Tx, pgtype.UUID, pgtype.UUID, string) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	return api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var name string
		if err := tx.QueryRow(ctx, accessSQL+`, allowed AS (`+clientScope+`) SELECT name FROM rumo.organizations WHERE id IN (SELECT id FROM allowed) AND (rumo.contract_access($2) IN ('active','warning') OR (NOT $3 AND rumo.contract_access($2) IN ('export','read_only')))`, actor, org, restore).Scan(&name); err != nil {
			return err
		}
		return fn(tx, org, actor, name)
	})
}
func portableEdition(issuer string) string {
	return `EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id AND e.issuer=` + issuer + `)`
}

func (api accountDesk) portabilityOptions(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'name',name,'status',status) ORDER BY created_at DESC,id),'[]') FROM rumo.cycles c WHERE organization_id=$1 AND mode='official' AND ($3 OR `+portableEdition("$2")+`)`, org, api.issuer, api.demo).Scan(&view)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

type portabilityTicket struct {
	ID      pgtype.UUID `json:"id"`
	Expires time.Time   `json:"expires"`
	Count   int         `json:"count"`
}

func portabilityEvent(ctx context.Context, tx pgx.Tx, org, actor, id pgtype.UUID, action string, count int) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details) VALUES($1,$2,$3,'portability',$4,jsonb_build_object('cycles',$5::integer))`, org, actor, action, id, count)
	return err
}
func (api accountDesk) requestPortability(w http.ResponseWriter, r *http.Request) {
	var in struct {
		All    bool
		Cycles []pgtype.UUID
	}
	if !readLimitedJSON(w, r, &in, 256<<10) {
		return
	}
	if in.All == (len(in.Cycles) > 0) {
		http.Error(w, "Escolha todos os ciclos ou selecione os ciclos desejados.", 400)
		return
	}
	ctx := r.Context()
	var ticket portabilityTicket
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		err := tx.QueryRow(ctx, `INSERT INTO rumo.portability_requests(organization_id,author_id) VALUES($1,$2) RETURNING id,expires_at`, org, actor).Scan(&ticket.ID, &ticket.Expires)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.portability_request_cycles(organization_id,request_id,cycle_id)
            SELECT organization_id,$2,id FROM rumo.cycles c WHERE organization_id=$1 AND mode='official' AND ($3 OR id=ANY($4::uuid[])) AND ($6 OR `+portableEdition("$5")+`)`, org, ticket.ID, in.All, in.Cycles, api.issuer, api.demo)
		if err != nil {
			return err
		}
		ticket.Count = int(tag.RowsAffected())
		if !in.All && ticket.Count != len(in.Cycles) {
			return pgx.ErrNoRows
		}
		if ticket.Count == 0 {
			return cycleError("A empresa ainda não possui ciclos oficiais.")
		}
		return portabilityEvent(ctx, tx, org, actor, ticket.ID, "portability.requested", ticket.Count)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 201, ticket, nil)
}
func zipEntry(z *zip.Writer, path string, data []byte) error {
	out, err := z.Create(path)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

const portableMaxBytes = 240 << 20
const portableMaxManifest = 12 << 20
const portableMaxFiles = 24000

func (api accountDesk) portabilityArchive(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "requestID")) != nil {
		http.Error(w, "Pedido inválido.", 400)
		return
	}
	ctx := r.Context()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	var file *os.File
	defer func() {
		if file != nil {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		var cycles []pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT cycle_id FROM rumo.portability_request_cycles WHERE request_id=q.id ORDER BY cycle_id) FROM rumo.portability_requests q WHERE id=$1 AND organization_id=$2 AND author_id=$3 AND expires_at>statement_timestamp()
            AND ($5 OR NOT EXISTS(SELECT FROM rumo.portability_request_cycles rc JOIN rumo.cycles c ON c.id=rc.cycle_id
            WHERE rc.request_id=q.id AND NOT `+portableEdition("$4")+`))`, id, org, actor, api.issuer, api.demo).Scan(&cycles)
		if err != nil {
			return err
		}
		key, err := api.portableKey()
		if err != nil {
			return err
		}
		file, err = os.CreateTemp("", "rumo-historico-*.zip")
		if err != nil {
			return err
		}
		archive := zip.NewWriter(file)
		manifest := portableManifest{Schema: 1, Organization: org.String(), Name: name, At: time.Now().UTC(), KeyID: digest(key.Public().(ed25519.PublicKey))}
		var modules []string
		if !api.demo {
			if err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT code FROM rumo.company_menu($1,`+publishedMenu+`) WHERE available)`, org).Scan(&modules); err != nil {
				return err
			}
		}
		var total, count int
		for _, cycle := range cycles {
			ac := assessmentAccess{cycle: cycle, org: org, actor: actor, client: true}
			c, err := exportPortableCycle(ctx, tx, ac, archive, &total, &count, modules)
			if err != nil {
				return err
			}
			manifest.Cycles = append(manifest.Cycles, c)
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			return err
		}
		if len(data) > portableMaxManifest {
			return cycleError("O manifesto ultrapassa o limite. Selecione menos ciclos.")
		}
		if err = zipEntry(archive, "manifesto.json", data); err != nil {
			return err
		}
		if err = zipEntry(archive, "assinatura.ed25519", ed25519.Sign(key, data)); err != nil {
			return err
		}
		if err = archive.Close(); err != nil {
			return err
		}
		return portabilityEvent(ctx, tx, org, actor, id, "portability.download_authorized", len(cycles))
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="historico-%s.zip"`, id.String()))
	_, _ = io.Copy(w, file)
}

func (api accountDesk) portabilityRoutes(r chi.Router) {
	r.Get("/organizations/{id}/portability", api.portabilityOptions)
	r.Post("/organizations/{id}/portability", api.requestPortability)
	r.Get("/organizations/{id}/portability/issuer", api.portabilityIssuer)
	r.Post("/organizations/{id}/portability/preview", api.previewReturn)
	r.Post("/organizations/{id}/portability/restore/{previewID}", api.commitReturn)
	r.Get("/organizations/{id}/portability/history", api.restoredHistory)
	r.Get("/organizations/{id}/portability/history/{restoredID}", api.restoredCycle)
	r.Get("/organizations/{id}/portability/history/{restoredID}/{originalID}", api.restoredOriginal)
	r.Get("/organizations/{id}/portability/{requestID}/archive", api.portabilityArchive)
}
