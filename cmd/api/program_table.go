package main

import "strings"

var programColumns = [...]float64{42, 292, 458, 546}

func programTableHeader(d *summaryPDF, stage string, resolved bool) error {
	if d.y > 680 {
		if err := d.newPage(); err != nil {
			return err
		}
	}
	d.y += 10
	label := "Próximos passos"
	if resolved {
		label = "Atividades resolvidas"
	}
	if err := d.paragraph(label+" · "+stage, "bold", 13, 6); err != nil {
		return err
	}
	if err := d.pdf.SetFont("bold", "", 10); err != nil {
		return err
	}
	d.pdf.SetTextColor(12, 93, 72)
	for i, title := range []string{"Atividade", "Responsável", "Prazo"} {
		d.pdf.SetXY(programColumns[i]+5, d.y+12)
		if err := d.pdf.Text(title); err != nil {
			return err
		}
	}
	d.y += 19
	d.pdf.SetStrokeColor(43, 109, 86)
	d.pdf.Line(programColumns[0], d.y, programColumns[3], d.y)
	return nil
}

func programTableRow(d *summaryPDF, activity programActivity, resolved bool) error {
	if err := d.pdf.SetFont("regular", "", 10); err != nil {
		return err
	}
	due := activity.Due
	if due == "" {
		due = "A definir"
		if resolved {
			due = "—"
		}
	}
	name := activity.Name + " · " + programStatus[activity.Status]
	if activity.Started != "" {
		name += " · Início " + activity.Started
	}
	if activity.Finished != "" {
		name += " · Conclusão " + activity.Finished
	}
	var columns [3][]string
	count := 1
	for i, cell := range []string{name, activity.Responsible, due} {
		lines, err := d.pdf.SplitTextWithWordWrap(strings.Join(strings.Fields(cell), " "), programColumns[i+1]-programColumns[i]-10)
		if err != nil {
			return err
		}
		columns[i] = lines
		count = max(count, len(lines))
	}
	// Keep short rows together. Very long lists of assignees continue with
	// the stage and column headings repeated on every page.
	for start := 0; start < count; {
		if d.y+float64(min(48, count-start))*13+10 > 782 {
			if err := d.newPage(); err != nil {
				return err
			}
			if err := programTableHeader(d, activity.Stage, resolved); err != nil {
				return err
			}
			if err := d.pdf.SetFont("regular", "", 10); err != nil {
				return err
			}
		}
		end := min(count, start+int((772-d.y)/13))
		d.pdf.SetTextColor(27, 49, 43)
		for col, lines := range columns {
			for i := start; i < min(len(lines), end); i++ {
				d.pdf.SetXY(programColumns[col]+5, d.y+float64(i-start+1)*13)
				if err := d.pdf.Text(lines[i]); err != nil {
					return err
				}
			}
		}
		d.y += float64(end-start)*13 + 9
		d.pdf.SetStrokeColor(196, 210, 204)
		d.pdf.Line(programColumns[0], d.y, programColumns[3], d.y)
		start = end
	}
	return nil
}
