package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type surveyAPI struct {
	db     *pgxpool.Pool
	issuer string
}

func surveyScope(issuerParam string) string {
	return surveyFrom + ` AND (CASE WHEN ` + issuerParam + `::text='' THEN NOT EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id)
        ELSE EXISTS(SELECT FROM rumo.native_method_editions e WHERE e.published_version=c.instrument_version_id AND e.issuer=` + issuerParam + `) AND EXISTS(SELECT FROM rumo.company_menu(c.organization_id,` + publishedMenu + `) WHERE code='ciclo' AND available) END)`
}

func surveyDigest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Survey ")
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if !found || err != nil || len(raw) != 32 {
		http.Error(w, "Convite de coleta indisponível.", http.StatusNotFound)
		return nil, false
	}
	digest := sha256.Sum256(raw)
	return digest[:], true
}

const surveyFrom = `
    FROM rumo_survey.invites i
    JOIN rumo.cycles c ON c.id=i.cycle_id AND c.organization_id=i.organization_id
    JOIN rumo.organizations o ON o.id=c.organization_id
    WHERE i.token_digest=$1 AND rumo.contract_access(o.id) IN ('active','warning') AND i.revoked_at IS NULL AND o.archived_at IS NULL
        AND jsonb_typeof(c.scope_snapshot->'instrument'->'itens')='array'
        AND NOT EXISTS (SELECT 1 FROM rumo.cycles parent WHERE parent.id=c.test_for_cycle_id
            AND parent.status='scheduled' AND parent.scheduled_start_at<=clock_timestamp())
        AND i.expires_at>clock_timestamp() AND c.status='open' AND c.response_deadline_at>clock_timestamp()
`

func surveyFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Convite indisponível. Confira o link e o prazo com a empresa.", http.StatusNotFound)
		return
	}
	var conflict cycleError
	if errors.As(err, &conflict) {
		http.Error(w, conflict.Error(), 409)
		return
	}
	http.Error(w, "O serviço de coleta está indisponível.", 503)
}

func (api surveyAPI) survey(w http.ResponseWriter, r *http.Request) {
	digest, ok := surveyDigest(w, r)
	if !ok {
		return
	}
	var response json.RawMessage
	err := api.db.QueryRow(r.Context(), `SELECT jsonb_build_object(
        'company',o.name,'cycle',c.name,'mode',c.mode,'deadline',c.response_deadline_at,
         'sectors',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',s->'id','name',s->'name') ORDER BY ord)
             FROM jsonb_array_elements(c.scope_snapshot->'sectors') WITH ORDINALITY AS items(s,ord)
             WHERE i.sector_id IS NULL OR s->>'id'=i.sector_id::text),'[]'::jsonb),
        'supportChannel',rumo.external_channel(c.organization_id),'presetSectorId',i.sector_id,'instrument',c.scope_snapshot->'instrument','closingMessage',COALESCE(c.scope_snapshot->>'closingMessage',c.settings->>'closingMessage'))`+surveyScope("$2"), digest, api.issuer).Scan(&response)
	if err != nil {
		surveyFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(response)
}

func (api surveyAPI) submitSurvey(w http.ResponseWriter, r *http.Request) {
	digest, ok := surveyDigest(w, r)
	if !ok {
		return
	}
	var s surveySubmission
	if !readLimitedJSON(w, r, &s, 256<<10) {
		return
	}
	var key pgtype.UUID
	if key.Scan(s.Key) != nil || !s.Consent {
		http.Error(w, "Confirme a participação e inicie um questionário válido.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		// Lifecycle changes lock the cycle first. Recheck the invitation and
		// both deadlines in a fresh statement after acquiring the shared lock.
		var cycle pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT c.id FROM rumo.cycles c
            JOIN rumo_survey.invites i ON i.cycle_id=c.id WHERE i.token_digest=$1 FOR SHARE OF c`, digest).Scan(&cycle)
		if err != nil {
			return err
		}
		var definition surveyDefinition
		var allowedSector bool
		err = tx.QueryRow(ctx, `SELECT c.scope_snapshot->'instrument',
            (i.sector_id IS NULL OR i.sector_id IS NOT DISTINCT FROM $2::uuid) AND
            CASE WHEN COALESCE(jsonb_array_length(c.scope_snapshot->'sectors'),0)=0 THEN $2::uuid IS NULL
                 ELSE EXISTS (SELECT 1 FROM jsonb_array_elements(c.scope_snapshot->'sectors') s WHERE s->>'id'=$2::uuid::text)
            END`+surveyScope("$3"), digest, s.Sector, api.issuer).Scan(&definition, &allowedSector)
		if err != nil {
			return err
		}
		if !allowedSector {
			return answerError("Selecione um setor da abrangência deste convite.")
		}
		eligible, err := definition.scoringEligible(s)
		if err != nil {
			return err
		}
		if s.Open == nil {
			s.Open = map[string]string{}
		}
		if s.Origins == nil {
			s.Origins = map[string][]string{}
		}
		optional := map[string]any{"open": s.Open, "origins": s.Origins, "consent": true}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo_survey.submissions
            (organization_id,cycle_id,submission_key,closed_answers,optional_answers,scoring_eligible,sector_id)
            SELECT c.organization_id,c.id,$2,$3,$4,$5,$6 `+surveyScope("$7")+`
            ON CONFLICT (organization_id,cycle_id,submission_key) DO NOTHING`,
			digest, key, s.Answers, optional, eligible, s.Sector, api.issuer)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		var matches bool
		err = tx.QueryRow(ctx, `SELECT closed_answers=$3::jsonb AND optional_answers=$4::jsonb AND sector_id IS NOT DISTINCT FROM $5::uuid
            FROM rumo_survey.submissions WHERE cycle_id=$6 AND submission_key=$2 AND EXISTS(SELECT 1`+surveyScope("$7")+`)`,
			digest, key, s.Answers, optional, s.Sector, cycle, api.issuer).Scan(&matches)
		if err == nil && !matches {
			return cycleError("Esta submissão já foi registrada com outras respostas.")
		}
		return err
	})
	if err != nil {
		var invalid answerError
		if errors.As(err, &invalid) {
			http.Error(w, invalid.Error(), http.StatusBadRequest)
		} else {
			surveyFailure(w, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
