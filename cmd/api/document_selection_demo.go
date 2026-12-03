//go:build rumo_demo

package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Only these versions may be presented or exported. Recheck releases even if
// the company selected the document before the technical review changed.
const selectedDocuments = ` FROM rumo.document_selection_items s JOIN rumo.cycle_documents d
    ON (d.cycle_id,d.id)=(s.cycle_id,s.document_id)
    WHERE s.cycle_id=$1 AND s.revision=$2 AND ` + documentVisible

type selectionItem struct {
	ID       pgtype.UUID `json:"id"`
	Download bool        `json:"download"`
}

func selectionRevision(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID) (int, error) {
	var revision int
	err := tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.document_selections WHERE cycle_id=$1`, cycle).Scan(&revision)
	return revision, err
}

func (api demoAPI) changeSelection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int
		Items    []selectionItem
	}
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return
	}
	seen := map[pgtype.UUID]bool{}
	for _, item := range in.Items {
		if !item.ID.Valid || seen[item.ID] {
			http.Error(w, "Selecione cada versão uma vez.", 400)
			return
		}
		seen[item.ID] = true
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		revision, err := selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if revision != in.Revision {
			return cycleError("A seleção mudou. Confira a revisão atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.document_selections(cycle_id,organization_id,author_id,revision) VALUES ($1,$2,$3,$4)`, ac.cycle, ac.org, ac.actor, revision+1)
		if err != nil {
			return err
		}
		for _, item := range in.Items {
			res, err := tx.Exec(ctx, `INSERT INTO rumo.document_selection_items(cycle_id,revision,document_id,allow_download)
                SELECT d.cycle_id,$2,d.id,$4 FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.id=$3 AND `+documentVisible, ac.cycle, revision+1, item.ID, item.Download)
			if err != nil {
				return err
			}
			if res.RowsAffected() != 1 {
				return cycleError("Uma versão selecionada está indisponível.")
			}
		}
		return recordAssessmentEvent(ctx, tx, ac, "document.selection_saved", map[string]int{"revision": revision + 1, "count": len(in.Items)})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type selectedFormat struct {
	Format string `json:"format"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
	Entry  string `json:"entry,omitempty"`
}
type selectedDocument struct {
	Sources  []string         `json:"sources,omitempty" db:"-"`
	ID       string           `json:"id"`
	Kind     string           `json:"kind"`
	Title    string           `json:"title"`
	Version  int              `json:"version"`
	At       time.Time        `json:"at"`
	Download bool             `json:"download"`
	Details  json.RawMessage  `json:"details"`
	Formats  []selectedFormat `json:"formats"`
}
type selectionView struct {
	Revision  int                `json:"revision"`
	Documents []selectedDocument `json:"documents"`
}

func selectedVersions(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, revision int) ([]selectedDocument, error) {
	rows, err := tx.Query(ctx, `SELECT d.id::text,d.kind,d.title,d.version,d.created_at,s.allow_download,d.projection,
        (SELECT jsonb_agg(jsonb_build_object('format',f.format,'name',f.name,'sha256',f.sha256,'size',octet_length(f.content)) ORDER BY f.format)
        FROM rumo.document_originals f WHERE f.document_id=d.id AND f.cycle_id=d.cycle_id)`+selectedDocuments+` ORDER BY d.kind,d.version,d.id`, cycle, revision)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[selectedDocument])
}
func (api demoAPI) selection(w http.ResponseWriter, r *http.Request) {
	var view selectionView
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		view.Revision, err = selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		view.Documents, err = selectedVersions(ctx, tx, ac.cycle, view.Revision)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func writeSelectionArchive(ctx context.Context, tx pgx.Tx, ac assessmentAccess, revision int, target io.Writer) error {
	docs, err := selectedVersions(ctx, tx, ac.cycle, revision)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(target)
	manifest := struct {
		Schema       int                `json:"schema"`
		Organization string             `json:"organization"`
		Cycle        string             `json:"cycle"`
		Revision     int                `json:"revision"`
		Documents    []selectedDocument `json:"documents"`
	}{1, ac.org.String(), ac.cycle.String(), revision, []selectedDocument{}}
	for _, doc := range docs {
		if !doc.Download {
			continue
		}
		err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT source_id::text FROM rumo.document_sources WHERE cycle_id=$1 AND document_id=$2 ORDER BY source_id)`, ac.cycle, doc.ID).Scan(&doc.Sources)
		if err != nil {
			return err
		}
		for i, f := range doc.Formats {
			var content []byte
			err = tx.QueryRow(ctx, `SELECT content FROM rumo.document_originals WHERE cycle_id=$1 AND document_id=$2 AND format=$3`, ac.cycle, doc.ID, f.Format).Scan(&content)
			if err != nil {
				return err
			}
			// The archive path uses database identifiers and a server format
			// key. The original user-supplied filename lives in the manifest.
			entry := "documentos/" + doc.ID + "/" + f.Format
			if f.Format != "original" {
				entry += "." + f.Format
			}
			doc.Formats[i].Entry = entry
			out, err := archive.Create(entry)
			if err != nil {
				return err
			}
			if _, err = out.Write(content); err != nil {
				return err
			}
		}
		manifest.Documents = append(manifest.Documents, doc)
	}
	if len(manifest.Documents) == 0 {
		return cycleError("Selecione ao menos um original com download permitido.")
	}
	metadata, err := archive.Create("manifesto.json")
	if err != nil {
		return err
	}
	if err = json.NewEncoder(metadata).Encode(manifest); err != nil {
		return err
	}
	return archive.Close()
}

func (api demoAPI) selectionArchive(w http.ResponseWriter, r *http.Request) {
	expected, err := strconv.Atoi(r.URL.Query().Get("revision"))
	if err != nil || expected < 1 {
		http.Error(w, "Informe a revisão da seleção.", 400)
		return
	}
	var file *os.File
	defer func() {
		if file != nil {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	ctx := r.Context()
	err = api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		revision, err := selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if revision != expected {
			return cycleError("Confira a seleção atual antes de exportar.")
		}
		file, err = os.CreateTemp("", "rumo-selecao-*.zip")
		if err != nil {
			return err
		}
		if err = writeSelectionArchive(ctx, tx, ac, revision, file); err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "document.selection_exported", map[string]int{"revision": revision})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "Falha ao preparar o ZIP.", 500)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="documentos-r%d.zip"`, expected))
	_, _ = io.Copy(w, file)
}
