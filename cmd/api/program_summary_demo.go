//go:build rumo_demo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

type programActivity struct {
	Stage       string `json:"stage"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Responsible string `json:"responsible"`
	Due         string `json:"due"`
	Started     string `json:"started"`
	Finished    string `json:"finished"`
}

type programSummary struct {
	ShowFarol    bool              `json:"showFarol,omitempty"`
	ID           string            `json:"id"`
	Organization string            `json:"organization"`
	Cycle        string            `json:"cycle"`
	Version      string            `json:"version"`
	Start        string            `json:"start"`
	Coordinator  string            `json:"coordinator"`
	Generated    string            `json:"generated"`
	Done         int               `json:"done"`
	Total        int               `json:"total"`
	Activities   []programActivity `json:"activities"`
}

func (api demoAPI) coordinate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Coordinator string
		Revision    int
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Coordinator = strings.TrimSpace(in.Coordinator)
	if !validReviewText(in.Coordinator, 200) {
		http.Error(w, "Informe o responsável geral do programa.", 400)
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		if err := startJourney(ctx, tx, ac); err != nil {
			return err
		}
		var old string
		err := tx.QueryRow(ctx, `SELECT coordinator FROM rumo.journeys WHERE cycle_id=$1 AND coordination_revision=$2`, ac.cycle, in.Revision).Scan(&old)
		if errors.Is(err, pgx.ErrNoRows) {
			return cycleError("A coordenação mudou. Atualize a Jornada.")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.journeys SET coordinator=$2,coordination_revision=coordination_revision+1 WHERE cycle_id=$1`, ac.cycle, in.Coordinator)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.coordinator_updated", map[string]string{"previous": old, "current": in.Coordinator})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func buildProgramSummary(ctx context.Context, tx pgx.Tx, ac assessmentAccess, id pgtype.UUID) (programSummary, error) {
	doc := programSummary{ID: id.String()}
	err := tx.QueryRow(ctx, `SELECT o.name,c.name,j.version || CASE WHEN c.journey_edition>1 THEN ' · edição editorial ' || c.journey_edition::text ELSE '' END,to_char(j.started_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY'),
        COALESCE(NULLIF(j.coordinator,''),'A definir'),to_char(statement_timestamp() AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI'),
        s.done,s.total,rumo.show_farol(c.organization_id) FROM rumo.journeys j JOIN rumo.cycles c ON c.id=j.cycle_id JOIN rumo.organizations o ON o.id=j.organization_id
        JOIN rumo.journey_summaries s ON s.cycle_id=j.cycle_id WHERE j.cycle_id=$1`, ac.cycle).Scan(&doc.Organization, &doc.Cycle, &doc.Version, &doc.Start, &doc.Coordinator, &doc.Generated, &doc.Done, &doc.Total, &doc.ShowFarol)
	if err != nil {
		return doc, err
	}
	rows, err := tx.Query(ctx, `SELECT s.stage->>'name',a.task->>'name',COALESCE(u.status,'pending'),
        COALESCE(NULLIF(u.responsible,''),(SELECT string_agg(p.name,', ' ORDER BY p.name,p.id) FROM rumo.journey_assignments da
            JOIN rumo.accounts aa ON aa.id=da.account_id JOIN rumo.people p ON p.id=aa.person_id WHERE da.cycle_id=j.cycle_id AND da.activity=a.task->>'id'),'A definir'),
        COALESCE(to_char(u.due_date,'DD/MM/YYYY'),''),COALESCE(to_char(u.started_on,'DD/MM/YYYY'),''),COALESCE(to_char(u.finished_on,'DD/MM/YYYY'),'')
        FROM rumo.journeys j CROSS JOIN LATERAL jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) WITH ORDINALITY s(stage,ord)
        CROSS JOIN LATERAL jsonb_array_elements(s.stage->'activities') WITH ORDINALITY a(task,ord)
        LEFT JOIN LATERAL(SELECT status,responsible,due_date,started_on,finished_on FROM rumo.journey_updates WHERE cycle_id=j.cycle_id AND activity=a.task->>'id'
            ORDER BY revision DESC LIMIT 1) u ON true WHERE j.cycle_id=$1 ORDER BY s.ord,a.ord`, ac.cycle)
	if err != nil {
		return doc, err
	}
	doc.Activities, err = pgx.CollectRows(rows, pgx.RowToStructByPos[programActivity])
	return doc, err
}

type summaryPDF struct {
	customHeader bool
	header       string
	pdf          gopdf.GoPdf
	page         int
	y            float64
}

func (d *summaryPDF) newPage() error {
	d.pdf.AddPage()
	d.page++
	d.y = 60
	if err := d.pdf.SetFont("regular", "", 9); err != nil {
		return err
	}
	d.pdf.SetTextColor(70, 82, 78)
	d.pdf.SetXY(42, 32)
	header := d.header
	if !d.customHeader {
		header = "Rumo Insights  /  " + header
	}
	if err := d.pdf.Text(header); err != nil {
		return err
	}
	d.pdf.SetXY(42, 813)
	return d.pdf.Text(fmt.Sprintf("Desenvolvimento · Página %d", d.page))
}

func (d *summaryPDF) paragraph(text, font string, size float64, gap float64) error {
	if err := d.pdf.SetFont(font, "", size); err != nil {
		return err
	}
	lines, err := d.pdf.SplitTextWithWordWrap(strings.Join(strings.Fields(text), " "), 504)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if d.y+size+4 > 782 {
			if err := d.newPage(); err != nil {
				return err
			}
			if err := d.pdf.SetFont(font, "", size); err != nil {
				return err
			}
		}
		d.pdf.SetTextColor(27, 49, 43)
		d.y += size + 4
		d.pdf.SetXY(42, d.y)
		if err := d.pdf.Text(line); err != nil {
			return err
		}
	}
	d.y += gap
	return nil
}

var programStatus = map[string]string{"pending": "Pendente", "underway": "Em andamento", "completed": "Realizada", "inapplicable": "Não se aplica"}

func (d *summaryPDF) start(header string) error {
	d.header = header
	d.pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	if err := d.pdf.AddTTFFontData("regular", goregular.TTF); err != nil {
		return err
	}
	if err := d.pdf.AddTTFFontData("bold", gobold.TTF); err != nil {
		return err
	}
	return d.newPage()
}

func renderProgram(doc programSummary) ([]byte, error) {
	var d summaryPDF
	header := "Resumo do programa"
	if doc.ShowFarol {
		header += " · Método FAROL"
	}
	if err := d.start(header); err != nil {
		return nil, err
	}
	if err := d.paragraph(doc.Cycle, "bold", 20, 6); err != nil {
		return nil, err
	}
	for _, line := range []string{doc.Organization, "Responsável geral · " + doc.Coordinator, "Início do programa · " + doc.Start + "   |   Data de referência · " + doc.Generated,
		fmt.Sprintf("Roteiro %s · %d de %d atividades resolvidas", doc.Version, doc.Done, doc.Total)} {
		if err := d.paragraph(line, "regular", 11, 2); err != nil {
			return nil, err
		}
	}
	var previous string
	for _, a := range doc.Activities {
		if a.Stage != previous {
			if d.y > 720 {
				if err := d.newPage(); err != nil {
					return nil, err
				}
			}
			d.y += 8
			if err := d.paragraph(a.Stage, "bold", 15, 2); err != nil {
				return nil, err
			}
			previous = a.Stage
		}
		if d.y > 741 {
			if err := d.newPage(); err != nil {
				return nil, err
			}
		}
		if err := d.paragraph(a.Name+" · "+programStatus[a.Status], "bold", 11, 0); err != nil {
			return nil, err
		}
		detail := "Responsável · " + a.Responsible
		if a.Due != "" {
			detail += "   |   Prazo · " + a.Due
		}
		if a.Started != "" {
			detail += "   |   Início · " + a.Started
		}
		if a.Finished != "" {
			detail += "   |   Conclusão · " + a.Finished
		}
		if err := d.paragraph(detail, "regular", 10, 5); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	_, err := d.pdf.WriteTo(&buf)
	return buf.Bytes(), err
}

func (api demoAPI) generateProgram(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID pgtype.UUID }
	if !readJSON(w, r, &in) {
		return
	}
	if !in.ID.Valid {
		http.Error(w, "Identificador da geração inválido.", 400)
		return
	}
	ctx := r.Context()
	var doc programSummary
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		err := tx.QueryRow(ctx, `SELECT projection FROM rumo.program_summaries WHERE cycle_id=$1 AND id=$2`, ac.cycle, in.ID).Scan(&doc)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		doc, err = buildProgramSummary(ctx, tx, ac, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return cycleError("Inicie a Jornada para gerar o resumo do programa.")
		}
		if err != nil {
			return err
		}
		pdf, err := renderProgram(doc)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.program_summaries(organization_id,cycle_id,id,generated_by,projection,pdf) VALUES($1,$2,$3,$4,$5,$6)`, ac.org, ac.cycle, in.ID, ac.actor, doc, pdf)
		if err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "journey.summary_generated", map[string]string{"document": in.ID.String()})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, doc, nil)
}

func (api demoAPI) programOriginal(w http.ResponseWriter, r *http.Request) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "summaryID")) != nil {
		http.Error(w, "Identificador do resumo inválido.", 400)
		return
	}
	var pdf []byte
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT pdf FROM rumo.program_summaries WHERE cycle_id=$1 AND id=$2`, ac.cycle, id).Scan(&pdf)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="resumo-do-programa.pdf"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(pdf)
}

func (api demoAPI) lastProgram(w http.ResponseWriter, r *http.Request) {
	var doc json.RawMessage
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE((SELECT projection FROM rumo.program_summaries WHERE cycle_id=$1 ORDER BY generated_at DESC,id DESC LIMIT 1),'null'::jsonb)`, ac.cycle).Scan(&doc)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, http.StatusOK, doc, nil)
}
