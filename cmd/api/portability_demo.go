//go:build rumo_demo

package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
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

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (api demoAPI) withPortability(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx, pgtype.UUID, string) error) error {
	org, ok := routeID(w, r)
	if !ok {
		return errRouteWritten
	}
	ctx := r.Context()
	return pgx.BeginTxFunc(ctx, api.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, accessSQL+`, allowed AS (`+clientScope+`) SELECT name FROM rumo.organizations WHERE id IN (SELECT id FROM allowed)`, actorID(r), org).Scan(&name); err != nil {
			return err
		}
		return fn(tx, org, name)
	})
}
func (api demoAPI) portabilityOptions(w http.ResponseWriter, r *http.Request) {
	var view json.RawMessage
	err := api.withPortability(w, r, func(tx pgx.Tx, org pgtype.UUID, name string) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'name',name,'status',status) ORDER BY created_at DESC,id),'[]') FROM rumo.cycles WHERE organization_id=$1 AND mode='official'`, org).Scan(&view)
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
func (api demoAPI) requestPortability(w http.ResponseWriter, r *http.Request) {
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
	err := api.withPortability(w, r, func(tx pgx.Tx, org pgtype.UUID, name string) error {
		err := tx.QueryRow(ctx, `INSERT INTO rumo.portability_requests(organization_id,author_id) VALUES($1,$2) RETURNING id,expires_at`, org, actorID(r)).Scan(&ticket.ID, &ticket.Expires)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.portability_request_cycles(organization_id,request_id,cycle_id)
            SELECT organization_id,$2,id FROM rumo.cycles WHERE organization_id=$1 AND mode='official' AND ($3 OR id=ANY($4::uuid[]))`, org, ticket.ID, in.All, in.Cycles)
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
		return portabilityEvent(ctx, tx, org, actorID(r), ticket.ID, "portability.requested", ticket.Count)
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

func (api demoAPI) portabilityArchive(w http.ResponseWriter, r *http.Request) {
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
	err := api.withPortability(w, r, func(tx pgx.Tx, org pgtype.UUID, name string) error {
		var cycles []pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT cycle_id FROM rumo.portability_request_cycles WHERE request_id=q.id ORDER BY cycle_id) FROM rumo.portability_requests q WHERE id=$1 AND organization_id=$2 AND author_id=$3 AND expires_at>statement_timestamp()`, id, org, actorID(r)).Scan(&cycles)
		if err != nil {
			return err
		}
		key, err := portabilityKey()
		if err != nil {
			return err
		}
		file, err = os.CreateTemp("", "rumo-historico-*.zip")
		if err != nil {
			return err
		}
		archive := zip.NewWriter(file)
		manifest := portableManifest{Schema: 1, Organization: org.String(), Name: name, At: time.Now().UTC(), KeyID: digest(key.Public().(ed25519.PublicKey))}
		var total, count int
		for _, cycle := range cycles {
			ac := assessmentAccess{cycle: cycle, org: org, actor: actorID(r), client: true}
			c, err := exportPortableCycle(ctx, tx, ac, archive, &total, &count)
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
		return portabilityEvent(ctx, tx, org, actorID(r), id, "portability.download_authorized", len(cycles))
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
