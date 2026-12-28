package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fieldNote struct {
	ID                          pgtype.UUID
	Sector, Theme, Source, Note string
	Participants                []string
}

// Keep one name for each group in both the notebook and its review. Older
// installations may already have reviews saved under different spellings.
const fieldworkThemeNames = `theme_names AS (
    SELECT DISTINCT ON (lower(n.theme)) lower(n.theme) AS key,COALESCE(r.theme,n.theme) AS label
    FROM notes n LEFT JOIN (
        SELECT DISTINCT ON (lower(theme)) lower(theme) AS key,theme FROM rumo.listening_reviews
        WHERE organization_id=$1 AND cycle_id=$2 AND basis='fieldwork'
        ORDER BY lower(theme),fieldwork_version DESC,revision DESC,reviewed_at DESC
    ) r ON r.key=lower(n.theme)
    ORDER BY lower(n.theme),n.registered_at,n.id
)`

func (n *fieldNote) valid() bool {
	n.Theme = strings.Join(strings.Fields(n.Theme), " ")
	n.Note = strings.TrimSpace(n.Note)
	if !n.ID.Valid || n.Theme == "" || n.Note == "" || utf8.RuneCountInString(n.Theme) > 120 || utf8.RuneCountInString(n.Note) > 1500 ||
		strings.ContainsRune(n.Theme+n.Note, 0) || !slices.Contains(listeningSources[1:], n.Source) || len(n.Participants) > 100 {
		return false
	}
	if (n.Source == "Análise documental") != (len(n.Participants) == 0) {
		return false
	}
	if n.Source == "Entrevista" && len(n.Participants) != 1 {
		return false
	}
	for i, code := range n.Participants {
		var id pgtype.UUID
		if id.Scan(code) != nil || !id.Valid || id.Bytes[6]>>4 != 4 || id.Bytes[8]>>6 != 2 {
			return false
		}
		n.Participants[i] = id.String()
	}
	slices.Sort(n.Participants)
	n.Participants = slices.Compact(n.Participants)
	return true
}

func (api assessmentHTTP) addFieldwork(w http.ResponseWriter, r *http.Request) {
	var note fieldNote
	if !readJSON(w, r, &note) {
		return
	}
	if !note.valid() {
		http.Error(w, "Confira o tema, a nota e os códigos de campo. Entrevistas usam um código e documentos só registram contexto.", 400)
		return
	}
	ctx := r.Context()
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		calc, err := ensureAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(calc.Scopes, func(s scoredScope) bool { return s.ID == note.Sector }) {
			return pgx.ErrNoRows
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rumo.listening_fieldwork
            (id,organization_id,cycle_id,sector_id,theme,source,context_note,author_id)
            VALUES ($1,$2,$3,NULLIF($4::text,'')::uuid,$5,$6,$7,$8) ON CONFLICT (id) DO NOTHING`,
			note.ID, ac.org, ac.cycle, note.Sector, note.Theme, note.Source, note.Note, ac.actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rumo.listening_fieldwork f
                WHERE id=$1 AND organization_id=$2 AND cycle_id=$3 AND author_id=$4
                AND sector_id IS NOT DISTINCT FROM NULLIF($5::text,'')::uuid AND theme=$6 AND source=$7 AND context_note=$8
                AND ARRAY(SELECT participant_code::text FROM rumo.listening_fieldwork_participants WHERE fieldwork_id=f.id ORDER BY participant_code)=COALESCE($9::text[],'{}'))`,
				note.ID, ac.org, ac.cycle, ac.actor, note.Sector, note.Theme, note.Source, note.Note, note.Participants).Scan(&same)
			if err != nil {
				return err
			}
			if !same {
				return cycleError("O código do registro já foi utilizado. Confira a nota antes de repetir.")
			}
			return nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.listening_fieldwork_participants(fieldwork_id,participant_code)
            SELECT $1,p::uuid FROM unnest($2::text[]) AS p`, note.ID, note.Participants)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only the technical role can read this notebook. Counts describe fieldwork
// participants exclusively and never join or add to anonymous survey writers.
func (api assessmentHTTP) fieldwork(w http.ResponseWriter, r *http.Request) {
	var result json.RawMessage
	ctx := r.Context()
	err := api.authorize(w, r, false, func(tx pgx.Tx, ac assessmentAccess) error {
		if !ac.reviewer {
			return pgx.ErrNoRows
		}
		calc, err := ensureAssessment(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if len(calc.Scopes) == 0 {
			return pgx.ErrNoRows
		}
		return tx.QueryRow(ctx, `WITH notes AS (
            SELECT f.*,p.name AS author FROM rumo.listening_fieldwork f JOIN rumo.accounts a ON a.id=f.author_id
            JOIN rumo.people p ON p.id=a.person_id WHERE f.organization_id=$1 AND f.cycle_id=$2
        ), `+fieldworkThemeNames+`, people AS (
            SELECT n.id,n.theme,p.participant_code FROM notes n JOIN rumo.listening_fieldwork_participants p ON p.fieldwork_id=n.id
        ), totals AS (
            SELECT g.key,g.label,count(DISTINCT p.participant_code) AS people,
                array_agg(DISTINCT n.source ORDER BY n.source) AS sources
            FROM notes n JOIN theme_names g ON g.key=lower(n.theme) LEFT JOIN people p ON p.id=n.id GROUP BY g.key,g.label
        ) SELECT jsonb_build_object(
            'participants',(SELECT count(DISTINCT participant_code) FROM people),'canSuggestTheme',$3::boolean,
            'themes',COALESCE((SELECT jsonb_agg(jsonb_build_object('theme',label,'people',people,'sources',sources) ORDER BY key) FROM totals),'[]'),
            'notes',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'sector',COALESCE(sector_id::text,''),'theme',theme,'reviewTheme',g.label,
                'note',context_note,'author',author,'source',source,'at',registered_at,'codes',
                ARRAY(SELECT participant_code FROM people p WHERE p.id=n.id ORDER BY participant_code)) ORDER BY registered_at DESC,id)
                FROM notes n JOIN theme_names g ON g.key=lower(n.theme)),'[]'))`, ac.org, ac.cycle, api.suggestFieldTheme != nil).Scan(&result)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, result, nil)
}

// Field notes are append-only. Their total is a monotonic source version within
// the locked cycle, so adding evidence invalidates drafts and past releases.
func fieldworkThemes(ctx context.Context, tx pgx.Tx, ac assessmentAccess) ([]listeningTheme, error) {
	rows, err := tx.Query(ctx, `WITH notes AS (
        SELECT id,source,theme,registered_at FROM rumo.listening_fieldwork WHERE organization_id=$1 AND cycle_id=$2
    ), `+fieldworkThemeNames+`, base AS (
        SELECT count(DISTINCT p.participant_code) AS people,count(DISTINCT n.id) AS version
        FROM notes n LEFT JOIN rumo.listening_fieldwork_participants p ON p.fieldwork_id=n.id
    )
    SELECT g.label,count(DISTINCT p.participant_code) AS mentions,b.people,b.version,
        array_agg(DISTINCT n.source ORDER BY n.source)
        FROM notes n JOIN theme_names g ON g.key=lower(n.theme)
        LEFT JOIN rumo.listening_fieldwork_participants p ON p.fieldwork_id=n.id CROSS JOIN base b
        GROUP BY g.key,g.label,b.people,b.version
        HAVING count(DISTINCT p.participant_code)>=$3 AND
        (b.people=count(DISTINCT p.participant_code) OR b.people-count(DISTINCT p.participant_code)>=$3)
        ORDER BY g.key`, ac.org, ac.cycle, minBase)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []listeningTheme
	for rows.Next() {
		t := listeningTheme{Basis: "fieldwork", Scope: "Empresa toda"}
		if err := rows.Scan(&t.Theme, &t.People, &t.FieldParticipants, &t.FieldVersion, &t.Sources); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}
