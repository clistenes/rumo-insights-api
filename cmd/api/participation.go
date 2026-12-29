package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"github.com/jackc/pgx/v5"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const minBase = 5

const participationStatus = `CASE WHEN c.status IN ('open','suspended') AND c.response_deadline_at<=statement_timestamp() THEN 'expired' ELSE c.status END`

type participationBand struct {
	ID        string   `json:"id,omitempty"`
	Label     string   `json:"label"`
	Eligible  *int     `json:"eligible,omitempty"`
	Completed int      `json:"completed"`
	Percent   *float64 `json:"percent,omitempty"`
	Low       bool     `json:"low,omitempty"`
	Excess    bool     `json:"excess,omitempty"`
}
type participationDashboard struct {
	Cycle            string              `json:"cycle"`
	Status           string              `json:"status"`
	Deadline         *time.Time          `json:"deadline,omitempty"`
	Closed           *time.Time          `json:"closed,omitempty"`
	Days             int                 `json:"days"`
	Target           *int                `json:"target,omitempty"`
	Company          participationBand   `json:"company"`
	Sectors          []participationBand `json:"sectors"`
	Dates            []participationBand `json:"dates"`
	ProtectedSectors bool                `json:"protectedSectors"`
	ProtectedDates   bool                `json:"protectedDates"`
}

func (b *participationBand) rate() {
	if b.Eligible == nil || *b.Eligible <= 0 {
		return
	}
	pct := math.Round(10000*float64(b.Completed)/float64(*b.Eligible)) / 100
	b.Percent = &pct
	b.Low = b.Completed*2 < *b.Eligible
	b.Excess = b.Completed > *b.Eligible
}
func smallPositive(n int) bool { return n > 0 && n < minBase }

// Only disclosed rows enter JSON or CSV. Suppress a second positive band
// when subtracting the visible rows would isolate a small residual.
func protectParticipation(rows []participationBand, total int, sector bool) ([]participationBand, bool) {
	out := make([]participationBand, 0, len(rows))
	residual := total
	for _, row := range rows {
		if smallPositive(row.Completed) || sector && (row.Eligible == nil || *row.Eligible < minBase || smallPositive(*row.Eligible-row.Completed)) {
			continue
		}
		row.rate()
		out = append(out, row)
		residual -= row.Completed
	}
	if smallPositive(residual) {
		index := -1
		for i, r := range out {
			if r.Completed > 0 && (index < 0 || r.Completed < out[index].Completed || r.Completed == out[index].Completed && r.Label < out[index].Label) {
				index = i
			}
		}
		if index >= 0 {
			out = append(out[:index], out[index+1:]...)
		}
	}
	return out, len(out) < len(rows)
}

func loadParticipation(ctx context.Context, tx pgx.Tx, ac assessmentAccess, export bool, view *participationDashboard) error {
	err := tx.QueryRow(ctx, accessSQL+` SELECT c.name,greatest(0,(c.response_deadline_at AT TIME ZONE 'America/Fortaleza')::date-(statement_timestamp() AT TIME ZONE 'America/Fortaleza')::date),
            COALESCE((c.scope_snapshot->>'eligible')::int,c.eligible_count),(c.settings->>'participationTarget')::int,
            (SELECT count(*) FROM rumo_survey.submissions s WHERE s.organization_id=c.organization_id AND s.cycle_id=c.id),
            `+participationStatus+`,c.response_deadline_at,c.closed_at
            FROM rumo.cycles c JOIN rumo.organizations o ON o.id=c.organization_id WHERE c.id=$3 AND c.organization_id=$2 AND c.mode='official'
            AND c.opened_at IS NOT NULL AND o.archived_at IS NULL AND EXISTS(SELECT FROM grants g WHERE g.organization_id=c.organization_id AND
            (g.role_code='client_admin' OR (g.role_code='client_monitor' AND EXISTS(SELECT FROM rumo.cycle_monitors m WHERE m.cycle_id=c.id AND m.account_id=$1 AND m.revoked_at IS NULL))))`,
		ac.actor, ac.org, ac.cycle).Scan(&view.Cycle, &view.Days, &view.Company.Eligible, &view.Target, &view.Company.Completed,
		&view.Status, &view.Deadline, &view.Closed)
	if err != nil {
		return err
	}
	view.Company.Label = "Empresa toda"
	view.Company.rate()
	list := func(query string) ([]participationBand, error) {
		rows, err := tx.Query(ctx, query, ac.cycle)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (participationBand, error) {
			var b participationBand
			err := r.Scan(&b.ID, &b.Label, &b.Eligible, &b.Completed)
			return b, err
		})
	}
	sectors, err := list(`SELECT s.id::text,s.name,s.eligible,count(v.id) FROM rumo.cycles c
            CROSS JOIN LATERAL jsonb_to_recordset(c.scope_snapshot->'sectors') s(id uuid,name text,eligible integer)
            LEFT JOIN rumo_survey.submissions v ON v.cycle_id=c.id AND v.sector_id=s.id
            WHERE c.id=$1 GROUP BY s.id,s.name,s.eligible ORDER BY s.name,s.id`)
	if err != nil {
		return err
	}
	view.Sectors, view.ProtectedSectors = protectParticipation(sectors, view.Company.Completed, true)
	dates, err := list(`SELECT ''::text,to_char(submitted_at AT TIME ZONE 'America/Fortaleza','YYYY-MM-DD') AS day,NULL::integer,count(*) FROM rumo_survey.submissions WHERE cycle_id=$1 GROUP BY day ORDER BY day`)
	if err != nil {
		return err
	}
	view.Dates, view.ProtectedDates = protectParticipation(dates, view.Company.Completed, false)
	if export {
		return recordAssessmentEvent(ctx, tx, ac, "cycle.participation_exported", map[string]int{"completed": view.Company.Completed})
	}
	return nil
}

func spreadsheetCell(s string) string {
	value := strings.TrimLeft(s, " \r\n\t")
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") || strings.HasPrefix(s, "\n") || strings.HasPrefix(value, "=") || strings.HasPrefix(value, "@") || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return "'" + s
	}
	return s
}

func writeParticipationCSV(w http.ResponseWriter, view participationDashboard) error {
	var out bytes.Buffer
	csvw := csv.NewWriter(&out)
	records := [][]string{{"Ciclo", "Abrangência", "Nome ou data", "Concluídos", "Elegíveis", "Adesão (%)"}}
	appendBand := func(kind string, b participationBand) {
		eligible, pct := "", ""
		if b.Eligible != nil {
			eligible = strconv.Itoa(*b.Eligible)
		}
		if b.Percent != nil {
			pct = strconv.FormatFloat(*b.Percent, 'f', 2, 64)
		}
		records = append(records, []string{spreadsheetCell(view.Cycle), kind, spreadsheetCell(b.Label), strconv.Itoa(b.Completed), eligible, pct})
	}
	appendBand("Empresa", view.Company)
	for _, b := range view.Sectors {
		appendBand("Setor", b)
	}
	for _, b := range view.Dates {
		appendBand("Dia", b)
	}
	if err := csvw.WriteAll(records); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="adesao.csv"`)
	_, err := w.Write(out.Bytes())
	return err
}
