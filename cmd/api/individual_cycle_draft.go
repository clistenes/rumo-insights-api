package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type individualCycleInput struct {
	cyclePreparation
	ID, Instrument pgtype.UUID
}

const releasedNativeVersion = ` FROM rumo.native_method_editions e JOIN rumo.instrument_versions v ON v.id=e.published_version
 WHERE e.issuer=$1 AND e.package_digest=$2 AND v.published_at IS NOT NULL AND v.definition->>'packageDigest'=e.package_digest`

func authorizeCyclePreparation(ctx context.Context, tx pgx.Tx, actor, org pgtype.UUID) error {
	var allowed bool
	err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`) AND rumo.contract_access($2) IN ('active','warning')
 AND EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='ciclo' AND available)`, actor, org).Scan(&allowed)
	if err == nil && !allowed {
		return pgx.ErrNoRows
	}
	return err
}
func (a individualLogin) cycleDraft(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		authFailure(w)
		return
	}
	var org pgtype.UUID
	if org.Scan(chi.URLParam(r, "id")) != nil {
		http.NotFound(w, r)
		return
	}
	var in individualCycleInput
	var questions []openQuestion
	if r.Method == http.MethodPost {
		if !readLimitedJSON(w, r, &in, 65536) {
			return
		}
		if !in.ID.Valid || !in.Instrument.Valid {
			http.Error(w, "Informe o instrumento e o identificador do ciclo.", 400)
			return
		}
		questions, err = in.prepare()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	pkg, err := currentNativePackage()
	if err != nil {
		loginUnavailable(w)
		return
	}
	ctx := r.Context()
	var data json.RawMessage
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		if err = authorizeCyclePreparation(ctx, tx, profile.Account, org); err != nil {
			return err
		}
		if r.Method == http.MethodGet {
			return tx.QueryRow(ctx, `SELECT jsonb_build_object('instruments',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',v.id,'version',v.version,'at',e.published_at)
    ORDER BY e.published_at DESC,e.id)`+releasedNativeVersion+`),'[]'),'sectors',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',s.id,'name',s.name)
    ORDER BY s.name,s.id) FROM rumo.sectors s WHERE s.organization_id=$3 AND s.archived_at IS NULL),'[]'),
    'companyDefaults',(SELECT jsonb_build_object('matrix',record->'matrix','workers',record->'workers')
       FROM rumo.company_profiles WHERE organization_id=$3 ORDER BY revision DESC LIMIT 1),
    'activeCycles',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'name',c.name,'start',COALESCE(c.opened_at,c.scheduled_start_at,c.created_at),'deadline',c.response_deadline_at,
        'sectors',ARRAY(SELECT cs.sector_id FROM rumo.cycle_sectors cs WHERE cs.cycle_id=c.id ORDER BY cs.sector_id)) ORDER BY c.response_deadline_at,c.id)
        FROM rumo.cycles c WHERE c.organization_id=$3 AND c.mode='official' AND c.status<>'closed' AND c.response_deadline_at>statement_timestamp()
            AND `+nativeCycleInIssuer("$1")+`),'[]'))`, a.config.Issuer, pkg.Digest, org).Scan(&data)
		}
		ac := assessmentAccess{org: org, cycle: in.ID, actor: profile.Account, client: true}
		return createIndividualCycle(ctx, tx, ac, in, questions, a.config.Issuer, pkg.Digest)
	})
	var conflict cycleError
	switch {
	case errors.Is(err, errIndividualSession):
		authFailure(w)
	case errors.Is(err, pgx.ErrNoRows):
		http.NotFound(w, r)
	case errors.As(err, &conflict):
		http.Error(w, conflict.Error(), 409)
	case err != nil:
		loginUnavailable(w)
	case r.Method == http.MethodPost:
		w.WriteHeader(204)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}
func createIndividualCycle(ctx context.Context, tx pgx.Tx, ac assessmentAccess, in individualCycleInput, questions []openQuestion, issuer, digest string) error {
	in.Deadline = in.Deadline.UTC()
	slices.SortFunc(in.Sectors, func(a, b sectorPopulation) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	requestHash := hex.EncodeToString(sum[:])
	var native bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+releasedNativeVersion+` AND v.id=$3)`, issuer, digest, in.Instrument).Scan(&native); err != nil {
		return err
	}
	if !native {
		return cycleError("Confira a versão publicada do instrumento.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO rumo.cycles(id,organization_id,instrument_version_id,name,purpose,eligible_count,response_deadline_at,matrix_size,settings,journey_edition)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,jsonb_build_object('closingMessage',$9::text,'additionalQuestions',$10::jsonb),
 `+activeEditionID+`) ON CONFLICT(id) DO NOTHING`,
		ac.cycle, ac.org, in.Instrument, in.Name, in.Purpose, in.Eligible, in.Deadline, in.MatrixSize, in.ClosingMessage, questions)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.cycle_events WHERE organization_id=$1 AND cycle_id=$2 AND actor_id=$3 AND event_type='created' AND details->>'requestHash'=$4)`, ac.org, ac.cycle, ac.actor, requestHash).Scan(&same); err != nil {
			return err
		}
		if !same {
			return cycleError("O identificador já pertence a outro registro.")
		}
		return nil
	}
	tag, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_sectors(organization_id,cycle_id,sector_id,eligible_count) SELECT $1,$2,s.id,x.eligible
 FROM jsonb_to_recordset($3::jsonb) x(id uuid,eligible int) JOIN rumo.sectors s ON s.id=x.id WHERE s.organization_id=$1 AND s.archived_at IS NULL`, ac.org, ac.cycle, in.Sectors)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(in.Sectors)) {
		return cycleError("Confira os setores ativos da própria empresa.")
	}
	return recordAssessmentEvent(ctx, tx, ac, "created", map[string]string{"requestHash": requestHash, "instrument": in.Instrument.String()})
}

func nativeCycleInIssuer(issuer string) string {
	return `EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id AND e.issuer=` + issuer + `)`
}
