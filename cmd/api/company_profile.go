package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type companyRecord struct {
	Name         string `json:"name"`
	Document     string `json:"document"`
	CNAE         string `json:"cnae"`
	TradeName    string `json:"tradeName"`
	Secondary    string `json:"secondary"`
	RiskGrade    string `json:"riskGrade"`
	RiskBasis    string `json:"riskBasis"`
	Size         string `json:"size"`
	Location     string `json:"location"`
	Workers      *int32 `json:"workers"`
	Matrix       int    `json:"matrix"`
	Pathway      string `json:"pathway"`
	Mode         string `json:"mode"`
	Technician   string `json:"technician"`
	Registration string `json:"registration"`
	Responsible  string `json:"responsible"`
	Position     string `json:"position"`
	ReportsOwner string `json:"reportsOwner"`
	Channel      string `json:"channel"`
	CIPA         bool   `json:"cipa"`
}

var companyDocument = regexp.MustCompile(`^([A-Z0-9]{2})\.?([A-Z0-9]{3})\.?([A-Z0-9]{3})/?([A-Z0-9]{4})-?([0-9]{2})$`)
var companyCNAE = regexp.MustCompile(`^([0-9]{4})-?([0-9])/?([0-9]{2})$`)

func (c *companyRecord) normalize(publish bool) error {
	for _, field := range []*string{&c.Name, &c.Document, &c.CNAE, &c.TradeName, &c.Secondary, &c.RiskBasis, &c.Location,
		&c.Technician, &c.Registration, &c.Responsible, &c.Position, &c.ReportsOwner, &c.Channel} {
		limit := 200
		switch field {
		case &c.Secondary, &c.RiskBasis, &c.Channel:
			limit = 1000
		case &c.Document, &c.CNAE:
			limit = 32
		}
		if utf8.RuneCountInString(*field) > limit || strings.IndexFunc(*field, func(r rune) bool {
			return unicode.IsControl(r) && !(r == '\n' && (field == &c.Channel || field == &c.RiskBasis))
		}) >= 0 {
			return errors.New("Confira os limites de tamanho e os caracteres dos campos.")
		}
		if publish {
			*field = strings.TrimSpace(*field)
		}
	}
	if c.Workers != nil && *c.Workers < 0 || (c.Matrix != 4 && c.Matrix != 5) ||
		!slices.Contains([]string{"", "pgr", "dispensa", "unknown"}, c.Pathway) ||
		!slices.Contains([]string{"", "consultancy", "company"}, c.Mode) ||
		!slices.Contains([]string{"", "me", "epp", "other"}, c.Size) ||
		!slices.Contains([]string{"", "1", "2", "3", "4"}, c.RiskGrade) {
		return errors.New("Confira a população e as opções do cadastro.")
	}
	if !publish {
		return nil
	}
	if c.Name == "" {
		return errors.New("Informe a razão social.")
	}
	c.Document = strings.ToUpper(c.Document)
	if !companyDocument.MatchString(c.Document) {
		return errors.New("Confira o formato do CNPJ. Use 12 letras ou números e dois dígitos finais.")
	}
	c.Document = companyDocument.ReplaceAllString(c.Document, "${1}.${2}.${3}/${4}-${5}")
	if !companyCNAE.MatchString(c.CNAE) {
		return errors.New("Informe o CNAE principal com sete dígitos.")
	}
	c.CNAE = companyCNAE.ReplaceAllString(c.CNAE, "${1}-${2}/${3}")
	if c.Secondary != "" {
		codes := strings.Split(c.Secondary, ",")
		seen := map[string]bool{c.CNAE: true}
		for i, v := range codes {
			v = strings.TrimSpace(v)
			if !companyCNAE.MatchString(v) {
				return errors.New("Confira os outros CNAEs. Separe os códigos de sete dígitos por vírgula.")
			}
			code := companyCNAE.ReplaceAllString(v, "${1}-${2}/${3}")
			if seen[code] {
				return errors.New("Remova CNAEs repetidos.")
			}
			codes[i] = code
			seen[code] = true
		}
		c.Secondary = strings.Join(codes, ", ")
		if len(c.Secondary) > 1000 {
			return errors.New("A lista de CNAEs formatados deve ter até 1000 caracteres.")
		}
	}
	if c.RiskGrade != "" && c.RiskBasis == "" {
		return errors.New("Indique o fundamento do grau de risco informado.")
	}
	return nil
}

type companyUpdate struct {
	Operation     string        `json:"operation"`
	Revision      int           `json:"revision"`
	DraftRevision int           `json:"draftRevision"`
	Record        companyRecord `json:"record"`
}

const companyProfileQuery = accessSQL + `
    SELECT COALESCE(c.revision,0), COALESCE(d.revision,0),
        COALESCE(c.record,jsonb_build_object('name',o.name,'document',COALESCE(o.document_number,''),'matrix',5,'pathway','unknown')),
        d.record,COALESCE(d.base_revision,0),rumo.contract_access(o.id) IN ('active','warning'),
        COALESCE((SELECT jsonb_agg(jsonb_build_object('revision',h.revision,'author',p.name,'at',h.recorded_at)
           ORDER BY h.revision DESC) FROM rumo.company_profiles h JOIN rumo.accounts a ON a.id=h.author_id
           JOIN rumo.people p ON p.id=a.person_id WHERE h.organization_id=o.id),'[]'::jsonb)
    FROM rumo.organizations o
    LEFT JOIN LATERAL (SELECT revision,record FROM rumo.company_profiles WHERE organization_id=o.id ORDER BY revision DESC LIMIT 1)c ON true
    LEFT JOIN rumo.company_profile_drafts d ON d.organization_id=o.id AND d.author_id=$1
    WHERE o.id=$2 AND EXISTS(` + clientScope + `)`

func (api accountDesk) companyProfile(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	writing := r.Method == http.MethodPost
	var in companyUpdate
	if writing {
		if !readLimitedJSON(w, r, &in, 32<<10) {
			return
		}
		if !slices.Contains([]string{"save", "draft", "discard"}, in.Operation) || in.Revision < 0 || in.DraftRevision < 0 {
			http.Error(w, "Confira a operação e a revisão do cadastro.", 400)
			return
		}
		if in.Operation != "discard" {
			if err := in.Record.normalize(in.Operation == "save"); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
	}
	var view struct {
		Revision      int             `json:"revision"`
		DraftRevision int             `json:"draftRevision"`
		Record        json.RawMessage `json:"record"`
		Draft         json.RawMessage `json:"draft"`
		DraftBase     int             `json:"draftBase"`
		Editable      bool            `json:"editable"`
		History       json.RawMessage `json:"history"`
	}
	err := api.clientModule(r, org, "empresa", func(tx pgx.Tx, actor pgtype.UUID) error {
		load := func() error {
			return tx.QueryRow(ctx, companyProfileQuery, actor, org).Scan(&view.Revision, &view.DraftRevision,
				&view.Record, &view.Draft, &view.DraftBase, &view.Editable, &view.History)
		}
		if err := load(); err != nil || !writing {
			return err
		}
		if in.Revision != view.Revision || in.DraftRevision != view.DraftRevision {
			return cycleError("O cadastro ou seu rascunho mudou. Confira a versão atual antes de salvar.")
		}
		var draft *companyRecord
		if in.Operation == "draft" {
			draft = &in.Record
		}
		if in.Operation == "save" {
			if _, err := tx.Exec(ctx, `INSERT INTO rumo.company_profiles(organization_id,revision,author_id,record) VALUES($1,$2,$3,$4)`,
				org, view.Revision+1, actor, in.Record); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE rumo.organizations SET name=$2,document_number=$3 WHERE id=$1`,
				org, in.Record.Name, in.Record.Document); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details)
                VALUES($1,$2,'company.profile_updated','company_profile',$1,
                  jsonb_build_object('previous',$3::jsonb,'current',$4::jsonb,'revision',$5::integer))`,
				org, actor, view.Record, in.Record, view.Revision+1); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rumo.company_profile_drafts AS d(organization_id,author_id,base_revision,revision,record)
             VALUES($1,$2,$3,1,$4) ON CONFLICT(organization_id,author_id)
             DO UPDATE SET revision=d.revision+1,record=excluded.record,base_revision=excluded.base_revision`,
			org, actor, view.Revision, draft); err != nil {
			return err
		}
		return load()
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}
