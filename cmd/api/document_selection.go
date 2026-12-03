package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"io"
	"net/http"
	"os"
	"time"
)

// Only these versions may be presented or exported. Recheck releases even if
// the company selected the document before the technical review changed.
const selectionJoin = ` FROM rumo.document_selection_items s JOIN rumo.cycle_documents d
    ON (d.cycle_id,d.id)=(s.cycle_id,s.document_id)
    WHERE s.cycle_id=$1 AND s.revision=$2 AND `
const selectedDocuments = selectionJoin + documentVisible

type selectionItem struct {
	ID       pgtype.UUID `json:"id"`
	Download bool        `json:"download"`
}

func selectionRevision(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID) (int, error) {
	var revision int
	err := tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.document_selections WHERE cycle_id=$1`, cycle).Scan(&revision)
	return revision, err
}

type selectionChange struct {
	Revision int
	Items    []selectionItem
}

func readSelectionChange(w http.ResponseWriter, r *http.Request) (selectionChange, bool) {
	var in selectionChange
	if !readLimitedJSON(w, r, &in, 128<<10) {
		return in, false
	}
	seen := map[pgtype.UUID]bool{}
	for _, item := range in.Items {
		if !item.ID.Valid || seen[item.ID] {
			http.Error(w, "Selecione cada versão uma vez.", 400)
			return in, false
		}
		seen[item.ID] = true
	}
	return in, true
}
func saveSelection(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in selectionChange, visibility string) error {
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
                SELECT d.cycle_id,$2,d.id,$4 FROM rumo.cycle_documents d WHERE d.cycle_id=$1 AND d.id=$3 AND `+visibility, ac.cycle, revision+1, item.ID, item.Download)
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return cycleError("Uma versão selecionada está indisponível.")
		}
	}
	return recordAssessmentEvent(ctx, tx, ac, "document.selection_saved", map[string]int{"revision": revision + 1, "count": len(in.Items)})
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
	return selectedVersionsVisible(ctx, tx, cycle, revision, documentVisible)
}
func selectedVersionsVisible(ctx context.Context, tx pgx.Tx, cycle pgtype.UUID, revision int, visibility string) ([]selectedDocument, error) {
	rows, err := tx.Query(ctx, `SELECT d.id::text,d.kind,d.title,d.version,d.created_at,s.allow_download,d.projection,
        (SELECT jsonb_agg(jsonb_build_object('format',f.format,'name',f.name,'sha256',f.sha256,'size',octet_length(f.content)) ORDER BY f.format)
        FROM rumo.document_originals f WHERE f.document_id=d.id AND f.cycle_id=d.cycle_id)`+selectionJoin+visibility+` ORDER BY d.kind,d.version,d.id`, cycle, revision)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[selectedDocument])
}
func writeSelectionArchive(ctx context.Context, tx pgx.Tx, ac assessmentAccess, revision int, target io.Writer, visibility string) error {
	docs, err := selectedVersionsVisible(ctx, tx, ac.cycle, revision, visibility)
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
		err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT src.source_id::text FROM rumo.document_sources src JOIN rumo.cycle_documents d ON (d.cycle_id,d.id)=(src.cycle_id,src.source_id)
                WHERE src.cycle_id=$1 AND src.document_id=$2 AND `+visibility+` ORDER BY src.source_id)`, ac.cycle, doc.ID).Scan(&doc.Sources)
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

func sendSelectionArchive(w http.ResponseWriter, file *os.File, expected int) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "Falha ao preparar o ZIP.", 500)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="documentos-r%d.zip"`, expected))
	_, _ = io.Copy(w, file)
}
