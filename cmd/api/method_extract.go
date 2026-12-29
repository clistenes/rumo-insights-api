package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxMethodXML = 8 << 20

// Only read main document paragraphs. Do not extract files or resolve links.
func methodWordSource(data []byte) (string, error) {
	const invalid = cycleError("Não foi possível ler os parágrafos do Word. Confira o DOCX ou envie o texto em TXT.")
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 1024 {
		return "", invalid
	}
	var doc *zip.File
	for _, f := range z.File {
		if f.Name == "word/document.xml" {
			if doc != nil || f.UncompressedSize64 > maxMethodXML {
				return "", invalid
			}
			doc = f
		}
	}
	if doc == nil {
		return "", invalid
	}
	body, err := doc.Open()
	if err != nil {
		return "", invalid
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, maxMethodXML+1))
	if err != nil || len(raw) > maxMethodXML {
		return "", invalid
	}
	var out strings.Builder
	d := xml.NewDecoder(bytes.NewReader(raw))
	const ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", invalid
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Space != ns {
				continue
			}
			switch t.Name.Local {
			case "del", "moveFrom":
				if d.Skip() != nil {
					return "", invalid
				}
			case "t":
				var text string
				if d.DecodeElement(&text, &t) != nil {
					return "", invalid
				}
				out.WriteString(text)
			case "tab":
				out.WriteByte(' ')
			case "br", "cr":
				out.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Space == ns && t.Name.Local == "p" {
				out.WriteByte('\n')
			}
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", invalid
	}
	return out.String(), nil
}

var sourceOption = regexp.MustCompile(`^.+\s*=\s*-?[0-9]+([.,][0-9]+)?$`)
var sourceQuestion = regexp.MustCompile(`(?i)^(questão|pergunta|item|[0-9]+[.)]|Q[0-9]+\b)`)
var sourceDimension = regexp.MustCompile(`(?i)^(dimensão|fator|domínio|escala|D[0-9]+\b)`)
var sourceCriterion = regexp.MustCompile(`(?i)^(critério|pontuação|soma|média|inversão|fórmula|regra|cálculo)`)

func sourceRole(kind, text string) string {
	if kind == "manual" {
		if sourceDimension.MatchString(text) {
			return "dimension"
		}
		if sourceCriterion.MatchString(text) {
			return "criterion"
		}
	} else {
		if sourceOption.MatchString(text) {
			return "option"
		}
		if strings.HasSuffix(text, "?") || sourceQuestion.MatchString(text) {
			return "item"
		}
	}
	return "skip"
}

func (d methodDesk) extractSource(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "proposalID")) != nil {
		http.NotFound(w, r)
		return
	}
	var in methodPassage
	if !readJSON(w, r, &in) {
		return
	}
	if in.Start < 1 || in.Kind != "questionnaire" && in.Kind != "manual" {
		http.Error(w, "Confira a fonte e a linha inicial.", 400)
		return
	}
	var out methodSuggestion
	err := d.authorize(r, func(tx pgx.Tx, roles methodRoles) error {
		source, err := in.load(r.Context(), tx, roles, id)
		if err != nil {
			return err
		}
		out, err = in.excerpt(source)
		if err != nil {
			return err
		}
		for i, line := range out.Lines {
			out.Lines[i].Role = sourceRole(in.Kind, line.Text)
		}
		tag, err := tx.Exec(r.Context(), accessSQL+` INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
       SELECT o.id,$1,'method.source_analyzed','method_proposal',$2,$3 FROM grants g
       JOIN rumo.organizations o ON o.id=g.organization_id WHERE o.kind='rumo' AND o.archived_at IS NULL AND g.role_code='method_admin'
       ORDER BY o.id LIMIT 1`, roles.actor, id, map[string]any{"provider": "local_rules", "kind": in.Kind, "revision": in.Revision, "start": in.Start, "lines": len(out.Lines)})
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
	if err != nil {
		methodFailure(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeOne(w, 200, out, nil)
}

type methodPassage struct {
	Kind            string
	Revision, Start int
}

type methodLine struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
	Role   string `json:"role"`
}

type methodSuggestion struct {
	Lines []methodLine `json:"lines"`
	Next  int          `json:"next,omitempty"`
}

func (p methodPassage) load(ctx context.Context, tx pgx.Tx, roles methodRoles, id pgtype.UUID) (string, error) {
	if !roles.Edit {
		return "", pgx.ErrNoRows
	}
	var revision int
	var state, name string
	var content []byte
	// Take the same lock as editMethod before reading the latest revision.
	if err := tx.QueryRow(ctx, `SELECT id FROM rumo.method_proposals
        WHERE id=$1 AND issuer IS NOT DISTINCT FROM NULLIF($2,'') FOR UPDATE`, id, roles.issuer).Scan(&id); err != nil {
		return "", err
	}
	err := tx.QueryRow(ctx, `SELECT v.revision,v.state,f.name,f.content FROM rumo.method_revisions v
        JOIN rumo.method_source_files f ON f.proposal_id=v.proposal_id AND f.kind=$2
        WHERE v.proposal_id=$1 ORDER BY v.revision DESC LIMIT 1`, id, p.Kind).Scan(&revision, &state, &name, &content)
	if err != nil {
		return "", err
	}
	if revision != p.Revision || state != "draft" {
		return "", cycleError("Confira a revisão atual do rascunho antes de analisar o original.")
	}
	if roles.issuer != "" && strings.EqualFold(filepath.Ext(name), ".docx") {
		return methodWordSource(content)
	}
	if !strings.EqualFold(filepath.Ext(name), ".txt") || !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return "", cycleError("A análise local requer um original TXT em UTF-8.")
	}
	return strings.TrimPrefix(strings.ReplaceAll(string(content), "\r\n", "\n"), "\ufeff"), nil
}

// The model may choose a role for a line. All text and any explicit numeric
// score come from the original, never from generated prose.
func (p methodPassage) excerpt(original string) (methodSuggestion, error) {
	var out methodSuggestion
	size := 0
	for index, raw := range strings.Split(original, "\n") {
		line := strings.TrimSpace(raw)
		if index+1 < p.Start || line == "" {
			continue
		}
		if len(out.Lines) >= 16 || size+len(line) > 1300 {
			out.Next = index + 1
			break
		}
		out.Lines = append(out.Lines, methodLine{Number: index + 1, Text: line})
		size += len(line)
	}
	if len(out.Lines) == 0 {
		return out, cycleError("Trecho vazio ou linha muito longa. Confira o original e preencha os critérios manualmente.")
	}
	return out, nil
}
