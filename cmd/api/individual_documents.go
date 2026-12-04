package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Each document also depends on its originating module and the release used when issued.
const individualDocumentVisible = documentVisible + ` AND EXISTS(SELECT FROM rumo.company_menu(d.organization_id,` + publishedMenu + `) menu
    WHERE menu.available AND menu.code=CASE d.kind WHEN 'aep' THEN 'fiscal' WHEN 'inventory' THEN 'inventario' WHEN 'plan' THEN 'plano'
    WHEN 'evidence' THEN 'evidencias' WHEN 'technical_report' THEN 'relatorio' WHEN 'executive_report' THEN 'relatorio' WHEN 'feedback' THEN 'relatorio' END)`

func (a individualLogin) documents(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var ac assessmentAccess
		var id pgtype.UUID
		if ac.org.Scan(chi.URLParam(r, "id")) != nil || ac.cycle.Scan(chi.URLParam(r, "cycleID")) != nil ||
			page == "original" && id.Scan(chi.URLParam(r, "docID")) != nil {
			http.Error(w, "Identificador inválido.", 400)
			return
		}
		var pathway PathwayRecord
		var aep AEPOriginal
		var evidence evidenceSource
		var selection selectionChange
		var invitation documentInvitationInput
		var archive *os.File
		var expected int
		defer func() {
			if archive != nil {
				archive.Close()
				os.Remove(archive.Name())
			}
		}()
		var generation struct {
			ID              pgtype.UUID
			PathwayRevision int
		}
		var ok bool
		switch page {
		case "invite":
			invitation, ok = readDocumentInvitation(w, r)
			if !ok {
				return
			}
		case "revoke":
			if id.Scan(chi.URLParam(r, "inviteID")) != nil {
				http.NotFound(w, r)
				return
			}
		case "archive":
			expected, err = strconv.Atoi(r.URL.Query().Get("revision"))
			if err != nil || expected < 1 {
				http.Error(w, "Informe a revisão da seleção.", 400)
				return
			}
		case "selection":
			if r.Method == http.MethodPost {
				selection, ok = readSelectionChange(w, r)
				if !ok {
					return
				}
			}
		case "evidence":
			evidence, ok = readEvidenceSource(w, r)
			if !ok {
				return
			}
		case "pathway":
			pathway, ok = readPathwayRecord(w, r)
			if !ok {
				return
			}
		case "aep":
			aep, ok = readAEPOriginal(w, r)
			if !ok {
				return
			}
		case "plan", "inventory":
			if !readLimitedJSON(w, r, &generation, 8192) {
				return
			}
			if !generation.ID.Valid {
				http.Error(w, "Identificador inválido.", 400)
				return
			}
		}
		writing := r.Method == http.MethodPost
		ctx := r.Context()
		var data json.RawMessage
		var f documentFormat
		options := pgx.TxOptions{}
		if page == "archive" {
			options.IsoLevel = pgx.RepeatableRead
		}
		err = pgx.BeginTxFunc(ctx, a.db, options, func(tx pgx.Tx) error {
			profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
			if errors.Is(err, pgx.ErrNoRows) {
				return errIndividualSession
			}
			if err != nil {
				return err
			}
			ac.actor = profile.Account
			ac.client = true
			ac.planAdmin = true
			if err := authorizeWorkspace(ctx, tx, ac, "documents", false, writing, ""); err != nil {
				return err
			}
			switch page {
			case "invites":
				data, err = listDocumentInvitations(ctx, tx, ac.cycle, a.config.Issuer)
				return err
			case "invite":
				_, err = storeDocumentInvitation(ctx, tx, ac, invitation, a.config.Issuer, individualDocumentVisible)
				return err
			case "revoke":
				return revokeDocumentInvitation(ctx, tx, ac, id, a.config.Issuer)
			case "selection", "archive":
				if writing {
					return saveSelection(ctx, tx, ac, selection, individualDocumentVisible)
				}
				revision, err := selectionRevision(ctx, tx, ac.cycle)
				if err != nil {
					return err
				}
				if page == "selection" {
					docs, err := selectedVersionsVisible(ctx, tx, ac.cycle, revision, individualDocumentVisible)
					if err != nil {
						return err
					}
					data, err = json.Marshal(selectionView{Revision: revision, Documents: docs})
					return err
				}
				if revision != expected {
					return cycleError("Confira a seleção atual antes de exportar.")
				}
				archive, err = os.CreateTemp("", "rumo-selecao-*.zip")
				if err != nil {
					return err
				}
				if err := writeSelectionArchive(ctx, tx, ac, revision, archive, individualDocumentVisible); err != nil {
					return err
				}
				return recordAssessmentEvent(ctx, tx, ac, "document.selection_exported", map[string]int{"revision": revision})
			case "pathway":
				return storePathway(ctx, tx, ac, pathway)
			case "aep":
				return storeAEP(ctx, tx, ac, aep)
			case "plan", "evidence", "inventory":
				module := "plano"
				if page == "inventory" {
					module = "inventario"
				}
				if page == "evidence" {
					module = "evidencias"
				}
				var allowed bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code=$2 AND available)`, ac.org, module).Scan(&allowed); err != nil {
					return err
				}
				if !allowed {
					return pgx.ErrNoRows
				}
				if page == "evidence" {
					return storeExecutionEvidence(ctx, tx, ac, evidence)
				}
				if page == "inventory" {
					var current bool
					if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+assessmentCycle+` AND c.id=$1)`, ac.cycle, ac.org, a.config.Issuer, nativeMethodVersion).Scan(&current); err != nil {
						return err
					}
					if !current {
						return pgx.ErrNoRows
					}
					return emitInventory(ctx, tx, ac, generation.ID, generation.PathwayRevision)
				}
				return emitPlanDocument(ctx, tx, ac, generation.ID, generation.PathwayRevision)
			case "original":
				return tx.QueryRow(ctx, `SELECT f.name,f.media_type,f.content FROM rumo.document_originals f JOIN rumo.cycle_documents d ON d.cycle_id=f.cycle_id AND d.id=f.document_id
                    WHERE d.organization_id=$1 AND d.cycle_id=$2 AND d.id=$3 AND f.format=$4 AND `+individualDocumentVisible, ac.org, ac.cycle, id, chi.URLParam(r, "format")).Scan(&f.Name, &f.Media, &f.Bytes)
			case "list":
				return tx.QueryRow(ctx, `WITH paths AS (SELECT e.revision,e.pathway,e.grounds,p.name AS author,e.recorded_at AS at FROM rumo.document_pathways e
                    JOIN rumo.accounts a ON a.id=e.actor_id JOIN rumo.people p ON p.id=a.person_id WHERE e.organization_id=$1 AND e.cycle_id=$2)
                    SELECT jsonb_build_object('pathway',(SELECT to_jsonb(p) FROM paths p ORDER BY revision DESC LIMIT 1),'history',COALESCE((SELECT jsonb_agg(to_jsonb(p) ORDER BY revision DESC) FROM paths p),'[]'),
                    'inventoryAvailable',EXISTS(SELECT FROM rumo.cycles c JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
                        WHERE c.id=$2 AND c.organization_id=$1 AND `+nativeAssessmentEdition+`)
                        AND EXISTS(SELECT FROM rumo.cycle_releases WHERE cycle_id=$2 AND kind='risk_matrix' AND revoked_at IS NULL) AND
                        EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code='inventario' AND available),'evidenceAvailable',EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code='evidencias' AND available),'planAvailable',EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code='plano' AND available),
                    'documents',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',d.id,'title',d.title,'kind',d.kind,'version',d.version,'pathwayRevision',d.pathway_revision,
                        'author',p.name,'at',d.created_at,'plan',CASE WHEN d.kind='plan' THEN d.projection END,'formats',(SELECT jsonb_agg(jsonb_build_object('format',f.format,'name',f.name,'size',octet_length(f.content),'sha256',f.sha256) ORDER BY f.format)
                        FROM rumo.document_originals f WHERE f.cycle_id=d.cycle_id AND f.document_id=d.id)) ORDER BY d.created_at DESC,d.id)
                        FROM rumo.cycle_documents d JOIN rumo.accounts a ON a.id=d.author_id JOIN rumo.people p ON p.id=a.person_id
                        WHERE d.organization_id=$1 AND d.cycle_id=$2 AND `+individualDocumentVisible+`),'[]'))`, ac.org, ac.cycle, a.config.Issuer, nativeMethodVersion).Scan(&data)
			}
			return pgx.ErrNoRows
		})
		var conflict cycleError
		switch {
		case errors.Is(err, errIndividualSession):
			authFailure(w)
		case errors.Is(err, pgx.ErrNoRows):
			http.Error(w, "Recurso indisponível.", 404)
		case errors.As(err, &conflict):
			http.Error(w, conflict.Error(), 409)
		case err != nil:
			loginUnavailable(w)
		case writing:
			w.WriteHeader(http.StatusNoContent)
		case page == "archive":
			sendSelectionArchive(w, archive, expected)
		case page == "original":
			w.Header().Set("Content-Type", f.Media)
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
			_, _ = w.Write(f.Bytes)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		}
	}
}
