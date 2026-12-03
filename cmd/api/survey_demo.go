//go:build rumo_demo

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type surveyItem struct {
	ID      string   `json:"id"`
	Scale   string   `json:"escala"`
	Origins []string `json:"comp"`
}

type openQuestion struct {
	ID   string `json:"id"`
	Text string `json:"texto"`
}

type surveyOption struct {
	Value int `json:"valor"`
}

type surveyDefinition struct {
	Items      []surveyItem              `json:"itens"`
	Scales     map[string][]surveyOption `json:"escalas"`
	Open       []openQuestion            `json:"abertas"`
	Additional []openQuestion            `json:"adicionais"`
}

type surveySubmission struct {
	Sector  pgtype.UUID         `json:"sectorId"`
	Key     string              `json:"key"`
	Consent bool                `json:"consent"`
	Answers map[string]*int     `json:"answers"`
	Open    map[string]string   `json:"open"`
	Origins map[string][]string `json:"origins"`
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
	cycleFailure(w, err)
}

func (api demoAPI) survey(w http.ResponseWriter, r *http.Request) {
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
        'supportChannel',rumo.external_channel(c.organization_id),'presetSectorId',i.sector_id,'instrument',c.scope_snapshot->'instrument','closingMessage',COALESCE(c.scope_snapshot->>'closingMessage',c.settings->>'closingMessage'))`+surveyFrom, digest).Scan(&response)
	if err != nil {
		surveyFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, response, nil)
}

type answerError string

func (e answerError) Error() string { return string(e) }

// Positions refer to the displayed order, including reversed scale 1B. The
// last option can have a different numerical index across scales.
func (d surveyDefinition) scoringEligible(s surveySubmission) (bool, error) {
	if len(d.Items) == 0 {
		return false, errors.New("cycle has no instrument items")
	}
	if len(s.Answers) != len(d.Items) {
		return false, answerError("Responda a todos os itens fechados.")
	}
	samePosition, allLast := true, true
	firstPosition := -1
	for _, item := range d.Items {
		options := d.Scales[item.Scale]
		position := s.Answers[item.ID]
		if position == nil || *position < 0 || *position >= len(options) {
			return false, answerError("Revise as opções marcadas nos itens fechados.")
		}
		if firstPosition < 0 {
			firstPosition = *position
		}
		samePosition = samePosition && *position == firstPosition
		allLast = allLast && *position == len(options)-1
	}
	for id, origins := range s.Origins {
		idx := slices.IndexFunc(d.Items, func(i surveyItem) bool { return i.ID == id })
		if idx < 0 {
			return false, answerError("Item de origem inválido.")
		}
		item := d.Items[idx]
		if len(item.Origins) == 0 || len(origins) == 0 || len(origins) > len(item.Origins) || d.Scales[item.Scale][*s.Answers[id]].Value == 0 {
			return false, answerError("Revise as origens marcadas.")
		}
		seen := map[string]bool{}
		for _, origin := range origins {
			if !slices.Contains(item.Origins, origin) || seen[origin] {
				return false, answerError("Origem inválida ou repetida.")
			}
			seen[origin] = true
		}
		slices.Sort(origins)
	}
	for id, value := range s.Open {
		match := func(q openQuestion) bool { return q.ID == id }
		if (!slices.ContainsFunc(d.Open, match) && !slices.ContainsFunc(d.Additional, match)) || utf8.RuneCountInString(value) > 2000 || strings.ContainsRune(value, 0) {
			return false, answerError("Revise as perguntas abertas (até 2.000 caracteres por resposta).")
		}
	}
	return !samePosition && !allLast, nil
}

func (api demoAPI) submitSurvey(w http.ResponseWriter, r *http.Request) {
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
            END`+surveyFrom, digest, s.Sector).Scan(&definition, &allowedSector)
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
            SELECT c.organization_id,c.id,$2,$3,$4,$5,$6 `+surveyFrom+`
            ON CONFLICT (organization_id,cycle_id,submission_key) DO NOTHING`,
			digest, key, s.Answers, optional, eligible, s.Sector)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		var matches bool
		err = tx.QueryRow(ctx, `SELECT closed_answers=$3::jsonb AND optional_answers=$4::jsonb AND sector_id IS NOT DISTINCT FROM $5::uuid
            FROM rumo_survey.submissions WHERE cycle_id=$1 AND submission_key=$2`,
			cycle, key, s.Answers, optional, s.Sector).Scan(&matches)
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
