//go:build rumo_demo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type methodRoles struct {
	Edit   bool `json:"edit"`
	Review bool `json:"review"`
}

func (api demoAPI) withMethods(r *http.Request, fn func(pgx.Tx, methodRoles) error) error {
	ctx := r.Context()
	return pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var roles methodRoles
		err := tx.QueryRow(ctx, accessSQL+` SELECT COALESCE(bool_or(role_code='method_admin'),false),COALESCE(bool_or(role_code='method_reviewer'),false)
            FROM grants g JOIN rumo.organizations o ON o.id=g.organization_id WHERE o.kind='rumo' AND o.archived_at IS NULL`, actorID(r)).Scan(&roles.Edit, &roles.Review)
		if err != nil {
			return err
		}
		if !roles.Edit && !roles.Review {
			return pgx.ErrNoRows
		}
		return fn(tx, roles)
	})
}

func (api demoAPI) methodRegistry(w http.ResponseWriter, r *http.Request) {
	var result struct {
		Roles     methodRoles     `json:"roles"`
		Proposals json.RawMessage `json:"proposals"`
	}
	err := api.withMethods(r, func(tx pgx.Tx, roles methodRoles) error {
		result.Roles = roles
		return tx.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',p.id,'name',p.name,'revision',v.revision,'state',v.state,'definition',v.definition,
            'rights',v.rights,'published',v.published_version,'sources',(SELECT jsonb_agg(jsonb_build_object('kind',f.kind,'name',f.name,'sha256',f.sha256) ORDER BY f.kind)
                FROM rumo.method_source_files f WHERE f.proposal_id=p.id),'history',(SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'state',h.state,
                'author',hp.name,'at',h.recorded_at) ORDER BY h.revision DESC) FROM rumo.method_revisions h JOIN rumo.accounts a ON a.id=h.author_id JOIN rumo.people hp ON hp.id=a.person_id
                WHERE h.proposal_id=p.id)) ORDER BY p.created_at DESC),'[]') FROM rumo.method_proposals p JOIN LATERAL
                (SELECT * FROM rumo.method_revisions WHERE proposal_id=p.id ORDER BY revision DESC LIMIT 1) v ON true`).Scan(&result.Proposals)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, result, nil)
}
func readMethodJSON(file *privateAttachment, target any) bool {
	if file == nil || !strings.EqualFold(filepath.Ext(file.Name), ".json") {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(file.Data))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil && errors.Is(dec.Decode(new(any)), io.EOF)
}
func saveMethodFile(ctx context.Context, tx pgx.Tx, id, actor pgtype.UUID, kind string, f privateAttachment) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.method_source_files(proposal_id,kind,name,content,author_id) VALUES($1,$2,$3,$4,$5)`, id, kind, f.Name, f.Data, actor)
	return err
}
func (api demoAPI) importMethod(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID            pgtype.UUID
		Name          string
		Questionnaire privateAttachment
		Manual        *privateAttachment
	}
	if !readLimitedJSON(w, r, &in, 12<<20) {
		return
	}
	if !in.ID.Valid || !validReviewText(in.Name, 200) || !in.Questionnaire.valid() || in.Manual != nil && !in.Manual.valid() {
		http.Error(w, "Confira o nome e os originais do instrumento.", 400)
		return
	}
	ctx := r.Context()
	err := api.withMethods(r, func(tx pgx.Tx, roles methodRoles) error {
		if !roles.Edit {
			return pgx.ErrNoRows
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.method_proposals(id,name,author_id) VALUES($1,$2,$3) ON CONFLICT(id) DO NOTHING`, in.ID, in.Name, actorID(r))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var manualName *string
			var manualBytes []byte
			if in.Manual != nil {
				manualName = &in.Manual.Name
				manualBytes = in.Manual.Data
			}
			var same bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.method_proposals p JOIN rumo.method_source_files q ON q.proposal_id=p.id AND q.kind='questionnaire'
                LEFT JOIN rumo.method_source_files m ON m.proposal_id=p.id AND m.kind='manual' WHERE p.id=$1 AND p.name=$2 AND p.author_id=$3
                AND q.name=$4 AND q.content=$5 AND m.name IS NOT DISTINCT FROM $6::text AND m.content IS NOT DISTINCT FROM $7::bytea)`,
				in.ID, in.Name, actorID(r), in.Questionnaire.Name, in.Questionnaire.Data, manualName, manualBytes).Scan(&same)
			if err != nil || same {
				return err
			}
			return cycleError("A proposta já está registrada com outro original.")
		}
		if err = saveMethodFile(ctx, tx, in.ID, actorID(r), "questionnaire", in.Questionnaire); err != nil {
			return err
		}
		if in.Manual != nil {
			if err = saveMethodFile(ctx, tx, in.ID, actorID(r), "manual", *in.Manual); err != nil {
				return err
			}
		}
		var def declarativeMethod
		var questions struct {
			Items []methodItem `json:"items"`
		}
		if readMethodJSON(&in.Questionnaire, &questions) {
			def.Items = questions.Items
		}
		var manual struct {
			Dimensions []methodDimension `json:"dimensions"`
			Examples   []methodExample   `json:"examples"`
		}
		if readMethodJSON(in.Manual, &manual) {
			def.Dimensions = manual.Dimensions
			def.Examples = manual.Examples
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.method_revisions(proposal_id,revision,state,definition,rights,author_id) VALUES($1,1,'draft',$2,'',$3)`, in.ID, def, actorID(r))
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
func (api demoAPI) methodSource(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "proposalID")) != nil {
		http.NotFound(w, r)
		return
	}
	var name string
	var content []byte
	err := api.withMethods(r, func(tx pgx.Tx, _ methodRoles) error {
		return tx.QueryRow(r.Context(), `SELECT name,content FROM rumo.method_source_files WHERE proposal_id=$1 AND kind=$2`, id, chi.URLParam(r, "kind")).Scan(&name, &content)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	downloadPrivate(w, name, content)
}
func (api demoAPI) editMethod(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "proposalID")) != nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Operation  string
		Revision   int
		Rights     string
		Definition declarativeMethod
		Manual     *privateAttachment
	}
	if !readLimitedJSON(w, r, &in, 8<<20) {
		return
	}
	if in.Manual != nil && !in.Manual.valid() {
		http.Error(w, "Confira o original do manual.", 400)
		return
	}
	ctx := r.Context()
	var issues []string
	err := api.withMethods(r, func(tx pgx.Tx, roles methodRoles) error {
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM rumo.method_proposals WHERE id=$1 FOR UPDATE`, id).Scan(&name); err != nil {
			return err
		}
		var rev int
		var state, rights string
		var def declarativeMethod
		var author pgtype.UUID
		var manual bool
		err := tx.QueryRow(ctx, `SELECT revision,state,rights,definition,author_id,EXISTS(SELECT FROM rumo.method_source_files WHERE proposal_id=$1 AND kind='manual')
            FROM rumo.method_revisions WHERE proposal_id=$1 ORDER BY revision DESC LIMIT 1`, id).Scan(&rev, &state, &rights, &def, &author, &manual)
		if err != nil {
			return err
		}
		if in.Revision != rev {
			return cycleError("O instrumento mudou. Confira a revisão vigente.")
		}
		if in.Operation == "check" {
			issues = def.issues(rights, manual)
			return nil
		}
		var published pgtype.UUID
		switch in.Operation {
		case "save":
			if !roles.Edit {
				return pgx.ErrNoRows
			}
			if state == "published" {
				return cycleError("Crie uma nova proposta para revisar uma versão publicada.")
			}
			if in.Manual != nil {
				if manual {
					return cycleError("O original do manual já está guardado.")
				}
				if err = saveMethodFile(ctx, tx, id, actorID(r), "manual", *in.Manual); err != nil {
					return err
				}
			}
			rights, def, state = strings.TrimSpace(in.Rights), in.Definition, "draft"
		case "review", "publish":
			if in.Operation == "review" && !roles.Review || in.Operation == "publish" && !roles.Edit {
				return pgx.ErrNoRows
			}
			if problems := def.issues(rights, manual); len(problems) > 0 {
				return cycleError(strings.Join(problems, " "))
			}
			if in.Operation == "review" {
				if state != "draft" || author == actorID(r) {
					return cycleError("A revisão exige um rascunho e uma pessoa diferente da autora.")
				}
				state = "reviewed"
			} else {
				if state != "reviewed" {
					return cycleError("O instrumento aguarda revisão metodológica independente.")
				}
				err = tx.QueryRow(ctx, `WITH instrument AS (INSERT INTO rumo.instruments(code,name) VALUES($1,$2) RETURNING id)
                    INSERT INTO rumo.instrument_versions(instrument_id,version,definition,published_at)
                    SELECT id,'1',jsonb_build_object('engine','declarative-v1','proposal',$3::uuid,'definition',$4::jsonb,'rights',$5::text,'reviewRevision',$6::int),clock_timestamp()
                    FROM instrument RETURNING id`, "import-"+id.String(), name, id, def, rights, rev).Scan(&published)
				if err != nil {
					return err
				}
				state = "published"
			}
		default:
			return cycleError("Operação metodológica desconhecida.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.method_revisions(proposal_id,revision,state,definition,rights,author_id,published_version) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, rev+1, state, def, rights, actorID(r), published)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if in.Operation == "check" {
		writeOne(w, 200, map[string]any{"issues": issues}, nil)
		return
	}
	w.WriteHeader(204)
}
