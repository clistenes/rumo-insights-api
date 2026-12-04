package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const logoLimit = 512 << 10
const logoOwners = clientScope + " UNION " + partnerManagers

func (api accountDesk) reportLogo(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var result json.RawMessage
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		return tx.QueryRow(r.Context(), accessSQL+` SELECT jsonb_build_object('revision',COALESCE(l.revision,0),'image',encode(l.png,'base64'))
        FROM rumo.organizations o LEFT JOIN LATERAL (SELECT revision,png FROM rumo.report_logos WHERE organization_id=o.id ORDER BY revision DESC LIMIT 1) l ON true
        WHERE o.id=$2 AND (o.kind='partner' OR rumo.contract_access(o.id) IN ('active','warning','read_only','export')) AND o.id IN (`+logoOwners+`)`, actor, org).Scan(&result)
	})
	writeOne(w, 200, result, err)
}

func (api accountDesk) saveReportLogo(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision int
		Image    []byte
		Remove   bool
	}
	if !readLimitedJSON(w, r, &in, 710<<10) {
		return
	}
	var normalized []byte
	if in.Revision < 0 || len(in.Image) > logoLimit || in.Remove != (len(in.Image) == 0) {
		http.Error(w, "Selecione uma imagem PNG de até 512 KiB ou solicite a remoção.", 400)
		return
	}
	if !in.Remove {
		cfg, err := png.DecodeConfig(bytes.NewReader(in.Image))
		if err != nil || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 2000000 {
			http.Error(w, "PNG inválido ou acima de dois milhões de pixels.", 400)
			return
		}
		img, err := png.Decode(bytes.NewReader(in.Image))
		if err != nil {
			http.Error(w, "Não foi possível ler o PNG.", 400)
			return
		}
		var buf bytes.Buffer
		if err = png.Encode(&buf, img); err != nil || buf.Len() > logoLimit {
			http.Error(w, "A imagem processada ultrapassa o limite de 512 KiB.", 400)
			return
		}
		normalized = buf.Bytes()
	}
	ctx := r.Context()
	err := api.organization(r, org, func(tx pgx.Tx, actor pgtype.UUID) error {
		var lock pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT id FROM rumo.organizations WHERE id=$2 AND (kind='partner' OR rumo.contract_access(id) IN ('active','warning')) AND id IN (`+logoOwners+`) FOR UPDATE`, actor, org).Scan(&lock); err != nil {
			return err
		}
		var rev int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(revision),0) FROM rumo.report_logos WHERE organization_id=$1`, org).Scan(&rev); err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("A logomarca mudou. Consulte a versão atual.")
		}
		_, err := tx.Exec(ctx, `WITH saved AS (INSERT INTO rumo.report_logos(organization_id,revision,png,actor_id) VALUES($1,$2,$3,$4) RETURNING id)
            INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
            SELECT $1,$4,'report.logo_updated','report_logo',id,jsonb_build_object('revision',$2::int,'removed',$5::bool) FROM saved`, org, rev+1, normalized, actor, in.Remove)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
