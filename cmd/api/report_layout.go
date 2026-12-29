package main

import (
	"fmt"
	"strings"
	"time"
)

func reportTypeLabel(code string) string {
	switch code {
	case "D20":
		return "Assédio sexual"
	case "D21":
		return "Ameaças de violência"
	case "D22":
		return "Violência física"
	case "D23":
		return "Assédio moral"
	default:
		return "Comportamento ofensivo"
	}
}

func reportDeadline(s string) string {
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		return ts.In(time.FixedZone("Fortaleza", -3*3600)).Format("02/01/2006")
	}
	if s == "" {
		return "A definir"
	}
	return documentDate(s)
}

const wordPageBreak = `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`

func isMeasureSection(title string) bool {
	return title == "10. Plano de ação" || title == "Medidas prioritárias"
}

func reportCover(d *summaryPDF, word *strings.Builder, title string) error {
	d.y += 32
	d.pdf.SetFillColor(12, 59, 70)
	d.pdf.RectFromUpperLeftWithStyle(42, d.y, 504, 174, "F")
	d.pdf.SetFillColor(65, 188, 160)
	d.pdf.RectFromUpperLeftWithStyle(64, d.y+35, 44, 4, "F")
	d.pdf.SetTextColor(255, 255, 255)
	for i, label := range strings.Split(title, " · ") {
		font, size := "regular", 16
		if i > 0 {
			font, size = "bold", 31
		}
		if err := d.pdf.SetFont(font, "", size); err != nil {
			return err
		}
		d.pdf.SetXY(64, d.y+75+float64(i)*47)
		if err := d.pdf.Text(label); err != nil {
			return err
		}
		fmt.Fprintf(word, `<w:p><w:pPr><w:keepNext/><w:shd w:val="clear" w:fill="0C3B46"/><w:spacing w:before="0" w:after="0"/><w:ind w:left="160"/></w:pPr><w:r><w:rPr><w:b/><w:color w:val="FFFFFF"/><w:sz w:val="%d"/></w:rPr><w:t>%s</w:t></w:r></w:p>`, size*2, xmlText(label))
	}
	d.y += 200
	return nil
}

func reportHighlights(d *summaryPDF, word *strings.Builder, highlights []indicator) error {
	if d.y > 642 {
		if err := d.newPage(); err != nil {
			return err
		}
	}
	const title = "Dimensões com maior percentual de respostas desfavoráveis · Empresa toda"
	if err := d.paragraph(title, "bold", 10, 7); err != nil {
		return err
	}
	word.WriteString(wordParagraph(title, true))
	for _, v := range highlights {
		label := fmt.Sprintf("%s · base %d", v.Name, v.Base)
		rate := strings.ReplaceAll(fmt.Sprintf("%g%%", v.UnfavorablePercent), ".", ",")
		d.pdf.SetFillColor(222, 236, 233)
		d.pdf.RectFromUpperLeftWithStyle(350, d.y+5, 143, 9, "F")
		d.pdf.SetFillColor(18, 107, 90)
		if v.UnfavorablePercent > 0 {
			d.pdf.RectFromUpperLeftWithStyle(350, d.y+5, 1.43*min(100, v.UnfavorablePercent), 9, "F")
		}
		d.pdf.SetXY(42, d.y+14)
		if err := d.pdf.Text(label); err != nil {
			return err
		}
		d.pdf.SetXY(504, d.y+14)
		if err := d.pdf.Text(rate); err != nil {
			return err
		}
		d.y += 21
		fmt.Fprintf(word, `<w:p><w:pPr><w:shd w:val="clear" w:fill="DEECE9"/></w:pPr><w:r><w:t>%s · %s</w:t></w:r></w:p>`, xmlText(label), rate)
	}
	d.y += 7
	return nil
}

func reportMeasures(d *summaryPDF, word *strings.Builder, measures [][3]string) error {
	widths := []int{5350, 3000, 1730}
	x := []float64{42, 309.5, 459.5, 546}
	headings := []string{"Medida e abrangência", "Responsável", "Prazo"}
	word.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="10080" w:type="dxa"/><w:tblBorders><w:insideH w:val="single" w:sz="4" w:color="C3D8D4"/></w:tblBorders></w:tblPr><w:tblGrid><w:gridCol w:w="5350"/><w:gridCol w:w="3000"/><w:gridCol w:w="1730"/></w:tblGrid>`)
	word.WriteString(wordTableCells(headings, true, widths))
	header := func() error {
		d.pdf.SetFillColor(12, 59, 70)
		d.pdf.RectFromUpperLeftWithStyle(42, d.y, 504, 24, "F")
		d.pdf.SetTextColor(255, 255, 255)
		if err := d.pdf.SetFont("bold", "", 10); err != nil {
			return err
		}
		for i, s := range headings {
			d.pdf.SetXY(x[i]+6, d.y+16)
			if err := d.pdf.Text(s); err != nil {
				return err
			}
		}
		d.y += 24
		d.pdf.SetTextColor(27, 49, 43)
		return d.pdf.SetFont("regular", "", 10)
	}
	if d.y > 678 {
		if err := d.newPage(); err != nil {
			return err
		}
	}
	if err := header(); err != nil {
		return err
	}
	for n, row := range measures {
		word.WriteString(wordTableCells(row[:], false, widths))
		var lines [3][]string
		height := 1
		for i, s := range row {
			wrap, err := d.pdf.SplitTextWithWordWrap(strings.Join(strings.Fields(s), " "), x[i+1]-x[i]-12)
			if err != nil {
				return err
			}
			lines[i] = wrap
			height = max(height, len(wrap))
		}
		for start := 0; start < height; {
			if d.y+float64(min(50, height-start))*13+10 > 782 {
				if err := d.newPage(); err != nil {
					return err
				}
				if err := header(); err != nil {
					return err
				}
			}
			end := min(height, start+int((772-d.y)/13))
			h := float64(end-start)*13 + 10
			if n%2 == 0 {
				d.pdf.SetFillColor(237, 245, 243)
				d.pdf.RectFromUpperLeftWithStyle(42, d.y, 504, h, "F")
			}
			for col, content := range lines {
				for k := start; k < min(len(content), end); k++ {
					d.pdf.SetXY(x[col]+6, d.y+float64(k-start+1)*13+3)
					if err := d.pdf.Text(content[k]); err != nil {
						return err
					}
				}
			}
			d.y += h
			start = end
		}
	}
	word.WriteString("</w:tbl>")
	d.y += 8
	return nil
}
