package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type nativeEditionChange struct {
	ID                   pgtype.UUID
	Digest, Rights, Note string
	File                 privateAttachment
}

func (d methodDesk) nativeRoutes(r chi.Router) {
	r.Get("/methods/copsoq", d.nativeMethod("list"))
	r.Get("/methods/copsoq/package", d.nativeMethod("package"))
	r.Post("/methods/copsoq", d.nativeMethod("submit"))
	r.Post("/methods/copsoq/{edition}/review", d.nativeMethod("review"))
	r.Post("/methods/copsoq/{edition}/publish", d.nativeMethod("publish"))
	r.Get("/methods/copsoq/{edition}/files/{kind}", d.nativeMethod("file"))
}
func (d methodDesk) nativeMethod(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pkg, err := currentNativePackage()
		if err != nil {
			loginUnavailable(w)
			return
		}
		ctx := r.Context()
		var id pgtype.UUID
		if raw := chi.URLParam(r, "edition"); raw != "" && id.Scan(raw) != nil {
			http.NotFound(w, r)
			return
		}
		var in nativeEditionChange
		if r.Method == http.MethodPost {
			if !readLimitedJSON(w, r, &in, 6<<20) {
				return
			}
			in.Rights = strings.TrimSpace(in.Rights)
			in.Note = strings.TrimSpace(in.Note)
			if page == "submit" && (!in.ID.Valid || !validReviewText(in.Rights, 2000) || !in.File.valid()) || page == "review" && (!validReviewText(in.Note, 2000) || !in.File.valid()) {
				http.Error(w, "Confira as referências e anexe o documento original.", 400)
				return
			}
		}
		var view json.RawMessage
		var name string
		var content []byte
		err = d.authorize(r, func(tx pgx.Tx, roles methodRoles) error {
			switch page {
			case "list":
				return tx.QueryRow(ctx, `SELECT jsonb_build_object('version',$2::text,'digest',$3::text,'editions',COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'id',e.id,'digest',e.package_digest,'rights',e.rights,'manual',e.manual_name,'evidence',e.evidence_name,'note',e.review_note,
      'at',e.submitted_at,'author',p.name,'reviewer',q.name,'reviewed',e.reviewed_at,'publisher',z.name,'publishedAt',e.published_at,
      'published',e.published_version,'canReview',e.author_id<>$4 AND $5::bool)
      ORDER BY e.submitted_at DESC,e.id) FROM rumo.native_method_editions e JOIN rumo.accounts a ON a.id=e.author_id JOIN rumo.people p ON p.id=a.person_id
      LEFT JOIN rumo.accounts b ON b.id=e.reviewer_id LEFT JOIN rumo.people q ON q.id=b.person_id
      LEFT JOIN rumo.accounts u ON u.id=e.published_by LEFT JOIN rumo.people z ON z.id=u.person_id WHERE e.issuer=$1),'[]'))`, roles.issuer, nativeMethodVersion, pkg.Digest, roles.actor, roles.Review).Scan(&view)
			case "package":
				name, content = "copsoq-v8112.zip", pkg.Archive
				return nil
			case "file":
				kind := chi.URLParam(r, "kind")
				return tx.QueryRow(ctx, `SELECT CASE $3::text WHEN 'package' THEN 'copsoq-v8112.zip' WHEN 'manual' THEN e.manual_name ELSE e.evidence_name END,
     CASE $3::text WHEN 'package' THEN p.archive WHEN 'manual' THEN e.manual ELSE e.evidence END FROM rumo.native_method_editions e
     JOIN rumo.native_method_packages p ON p.digest=e.package_digest WHERE e.id=$1 AND e.issuer=$2 AND
     ($3 IN ('package','manual') OR ($3='evidence' AND e.reviewed_at IS NOT NULL))`, id, roles.issuer, kind).Scan(&name, &content)
			case "submit":
				if !roles.Edit {
					return pgx.ErrNoRows
				}
				if in.Digest != pkg.Digest {
					return cycleError("Confira o pacote atual antes de registrar a edição.")
				}
				if _, err := tx.Exec(ctx, `INSERT INTO rumo.native_method_packages(digest,archive) VALUES($1,$2) ON CONFLICT DO NOTHING`, pkg.Digest, pkg.Archive); err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `INSERT INTO rumo.native_method_editions(id,issuer,package_digest,author_id,rights,manual_name,manual)
     VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, in.ID, roles.issuer, pkg.Digest, roles.actor, in.Rights, in.File.Name, in.File.Data)
				if err != nil || tag.RowsAffected() > 0 {
					return err
				}
				var same bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.native_method_editions WHERE id=$1 AND issuer=$2 AND package_digest=$3 AND author_id=$4 AND rights=$5 AND manual_name=$6 AND manual=$7)`,
					in.ID, roles.issuer, pkg.Digest, roles.actor, in.Rights, in.File.Name, in.File.Data).Scan(&same); err != nil {
					return err
				}
				if !same {
					return cycleError("A edição já está vinculada a outro registro.")
				}
				return nil
			}
			if page == "review" && !roles.Review || page == "publish" && !roles.Edit {
				return pgx.ErrNoRows
			}
			var author, reviewer, published pgtype.UUID
			var digest string
			err := tx.QueryRow(ctx, `SELECT author_id,reviewer_id,published_version,package_digest FROM rumo.native_method_editions WHERE id=$1 AND issuer=$2 FOR UPDATE`, id, roles.issuer).Scan(&author, &reviewer, &published, &digest)
			if err != nil {
				return err
			}
			if digest != in.Digest || digest != pkg.Digest {
				return cycleError("O pacote desta edição diverge da versão instalada.")
			}
			if page == "review" {
				if author == roles.actor {
					return cycleError("A revisão requer outra pessoa.")
				}
				if reviewer.Valid {
					var same bool
					if err = tx.QueryRow(ctx, `SELECT reviewer_id=$2 AND review_note=$3 AND evidence_name=$4 AND evidence=$5 FROM rumo.native_method_editions WHERE id=$1`, id, roles.actor, in.Note, in.File.Name, in.File.Data).Scan(&same); err != nil {
						return err
					}
					if !same {
						return cycleError("Esta edição já possui parecer registrado.")
					}
					return nil
				}
				_, err = tx.Exec(ctx, `UPDATE rumo.native_method_editions SET reviewer_id=$2,reviewed_at=clock_timestamp(),review_note=$3,evidence_name=$4,evidence=$5 WHERE id=$1`, id, roles.actor, in.Note, in.File.Name, in.File.Data)
				return err
			}
			if !reviewer.Valid {
				return cycleError("Registre a revisão independente e o gabarito antes da publicação.")
			}
			if published.Valid {
				return nil
			}
			err = tx.QueryRow(ctx, `WITH i AS (INSERT INTO rumo.instruments(code,name) VALUES($1,$2) RETURNING id)
    INSERT INTO rumo.instrument_versions(instrument_id,version,definition,published_at)
    SELECT id,$2,$3::jsonb || jsonb_build_object('engine','copsoq-ii-br-v8112','packageDigest',$4::text,'edition',$5::uuid),clock_timestamp()
    FROM i RETURNING id`, "copsoq-"+id.String(), nativeMethodVersion, pkg.Questionnaire, digest, id).Scan(&published)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE rumo.native_method_editions SET published_by=$2,published_at=clock_timestamp(),published_version=$3 WHERE id=$1`, id, roles.actor, published)
			return err
		})
		switch {
		case err != nil:
			methodFailure(w, err)
		case page == "list":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(view)
		case r.Method == http.MethodGet:
			downloadPrivate(w, name, content)
		default:
			w.WriteHeader(204)
		}
	}
}
