package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type portablePreview struct {
	ID      pgtype.UUID   `json:"id"`
	Expires time.Time     `json:"expires"`
	Added   int           `json:"added"`
	Skipped int           `json:"skipped"`
	Cycles  []returnCycle `json:"cycles,omitempty"`
}
type returnCycle struct {
	Source    string `json:"source"`
	Name      string `json:"name"`
	Year      int    `json:"year"`
	Originals int    `json:"originals"`
	Exists    bool   `json:"exists"`
}

func (api accountDesk) portabilityIssuer(w http.ResponseWriter, r *http.Request) {
	var key ed25519.PrivateKey
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		var err error
		key, err = api.portableKey()
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	pub := key.Public().(ed25519.PublicKey)
	downloadPrivate(w, digest(pub)+".pub", pub)
}

func (port *checkedPackage) processCycles(ctx context.Context, tx pgx.Tx, org pgtype.UUID, commit bool, result *portablePreview) error {
	for _, cycle := range port.manifest.Cycles {
		var existing bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.cycles WHERE organization_id=$1 AND id=$2) OR EXISTS(SELECT FROM rumo.restored_cycles WHERE organization_id=$1 AND source_cycle_id=$2)`, org, cycle.ID).Scan(&existing)
		if err != nil {
			return err
		}
		result.Cycles = append(result.Cycles, returnCycle{
			Source: cycle.ID, Name: cycle.Name, Year: cycle.Year, Originals: len(cycle.Files), Exists: existing,
		})
		if existing {
			result.Skipped++
			continue
		}
		if commit {
			var id pgtype.UUID
			err = tx.QueryRow(ctx, `INSERT INTO rumo.restored_cycles(organization_id,source_cycle_id,preview_id,snapshot) VALUES($1,$2,$3,$4) RETURNING id`, org, cycle.ID, result.ID, cycle).Scan(&id)
			if err != nil {
				return err
			}
			for _, f := range cycle.Files {
				raw, err := readPortableEntry(port.entries[f.Entry], f.Size)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `INSERT INTO rumo.restored_originals(organization_id,restored_cycle_id,entry,name,sha256,content) VALUES($1,$2,$3,$4,$5,$6)`, org, id, f.Entry, f.Name, f.SHA256, raw)
				if err != nil {
					return err
				}
			}
		}
		result.Added++
	}
	return nil
}
func (api accountDesk) previewReturn(w http.ResponseWriter, r *http.Request) {
	api.portableReturn(w, r, false)
}
func (api accountDesk) commitReturn(w http.ResponseWriter, r *http.Request) {
	api.portableReturn(w, r, true)
}

func returnConflict(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "23505" && pg.TableName == "restored_cycles")
}

func (api accountDesk) portableReturn(w http.ResponseWriter, r *http.Request, commit bool) {
	ctx := r.Context()
	var result portablePreview
	if commit && result.ID.Scan(chi.URLParam(r, "previewID")) != nil {
		http.Error(w, "Prévia inválida.", 400)
		return
	}
	// A company archive can exceed the server's ordinary form timeout.
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = controller.SetWriteDeadline(time.Now().Add(6 * time.Minute))
	var file *os.File
	var size int64
	defer func() {
		if file != nil {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	process := func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		if r.Header.Get("Content-Type") != "application/zip" {
			return cycleError("Envie o ZIP de portabilidade.")
		}
		var expected string
		var already bool
		if commit {
			err := tx.QueryRow(ctx, `SELECT manifest_sha256,expires_at,committed_at IS NOT NULL,COALESCE(inserted,0),COALESCE(skipped,0) FROM rumo.portability_previews
                WHERE id=$1 AND organization_id=$2 AND actor_id=$3 AND expires_at>statement_timestamp() FOR UPDATE`, result.ID, org, actor).Scan(&expected, &result.Expires, &already, &result.Added, &result.Skipped)
			if err != nil {
				return err
			}
		}
		if file == nil {
			var err error
			file, err = os.CreateTemp("", "rumo-retorno-*.zip")
			if err != nil {
				return err
			}
			size, err = io.Copy(file, http.MaxBytesReader(w, r.Body, maxZipSize))
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					return cycleError("O ZIP ultrapassa o limite permitido.")
				}
				return err
			}
		}
		port, err := api.verifyPortableFile(file, size, org)
		if err != nil {
			return err
		}
		if commit && expected != port.hash {
			return cycleError("O arquivo difere da prévia confirmada.")
		}
		if already {
			return nil
		}
		if !commit {
			err = tx.QueryRow(ctx, `INSERT INTO rumo.portability_previews(organization_id,actor_id,manifest_sha256) VALUES($1,$2,$3) RETURNING id,expires_at`, org, actor, port.hash).Scan(&result.ID, &result.Expires)
			if err != nil {
				return err
			}
		}
		if err = port.processCycles(ctx, tx, org, commit, &result); err != nil {
			return err
		}
		event := "portability.return_previewed"
		if commit {
			_, err = tx.Exec(ctx, `UPDATE rumo.portability_previews SET committed_at=statement_timestamp(),inserted=$2,skipped=$3 WHERE id=$1`, result.ID, result.Added, result.Skipped)
			if err != nil {
				return err
			}
			event = "portability.return_completed"
		}
		return portabilityEvent(ctx, tx, org, actor, result.ID, event, result.Added+result.Skipped)
	}
	err := api.withPortability(w, r, true, process)
	if commit && returnConflict(err) && ctx.Err() == nil {
		// Another confirmation won the race. Retry once with a fresh snapshot,
		// checking access, expiry and the same uploaded ZIP from the start.
		result = portablePreview{ID: result.ID}
		err = api.withPortability(w, r, true, process)
	}
	if err != nil {
		if returnConflict(err) {
			err = cycleError("O histórico mudou durante o retorno. Confira a prévia novamente.")
		}
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, result, nil)
}

// A live cycle always uses the current release rules. Archived projections
// appear only while there is no corresponding live cycle for this tenant.
func restoredScope(issuer, demo string) string {
	return ` FROM rumo.restored_cycles h WHERE h.organization_id=$1 AND NOT EXISTS(
    SELECT FROM rumo.cycles live WHERE live.id=h.source_cycle_id AND live.organization_id=h.organization_id) AND (` + demo + ` OR EXISTS(SELECT FROM rumo.portability_previews preview JOIN rumo.accounts a ON a.id=preview.actor_id
        WHERE preview.id=h.preview_id AND a.identity_issuer=` + issuer + `))`
}

func (api accountDesk) restoredHistory(w http.ResponseWriter, r *http.Request) {
	var result json.RawMessage
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'source',source_cycle_id,'name',snapshot->>'name','year',snapshot->'year') ORDER BY snapshot->>'year' DESC,id),'[]')`+restoredScope("$2", "$3"), org, api.issuer, api.demo).Scan(&result)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, result, nil)
}
func (api accountDesk) restoredCycle(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "restoredID")) != nil {
		http.Error(w, "Ciclo inválido.", 400)
		return
	}
	var result json.RawMessage
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		return tx.QueryRow(r.Context(), `SELECT jsonb_build_object('cycle',snapshot,'originals',
            (SELECT COALESCE(jsonb_object_agg(entry,id),'{}') FROM rumo.restored_originals f WHERE f.restored_cycle_id=h.id AND f.organization_id=h.organization_id))`+restoredScope("$3", "$4")+` AND h.id=$2`, org, id, api.issuer, api.demo).Scan(&result)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, result, nil)
}
func (api accountDesk) restoredOriginal(w http.ResponseWriter, r *http.Request) {
	var id, fileID pgtype.UUID
	if id.Scan(chi.URLParam(r, "restoredID")) != nil || fileID.Scan(chi.URLParam(r, "originalID")) != nil {
		http.Error(w, "Original inválido.", 400)
		return
	}
	var filename string
	var data []byte
	err := api.withPortability(w, r, false, func(tx pgx.Tx, org, actor pgtype.UUID, name string) error {
		return tx.QueryRow(r.Context(), `SELECT name,content FROM rumo.restored_originals WHERE id=$3 AND organization_id=$1 AND restored_cycle_id IN (SELECT h.id`+restoredScope("$4", "$5")+` AND h.id=$2)`, org, id, fileID, api.issuer, api.demo).Scan(&filename, &data)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, filename, data)
}
