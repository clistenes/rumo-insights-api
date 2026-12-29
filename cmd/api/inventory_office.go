package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
)

const (
	wordMime  = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	excelMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	officeRel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	wordNS    = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	sheetNS   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

type annexTable struct {
	Scope string
	Base  int
	Rows  [][]string
}
type inventoryAnnex struct {
	Company, Cycle, Method, AEP, Notice string
	Version                             int
	Tables                              []annexTable
}

var annexColumns = []string{"Perigo e classificação", "Exposição e grupos", "Controles e providências", "Evidências e revisão"}

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
func officeRels(relationships string) string {
	return `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + relationships + `</Relationships>`
}
func officeRelTag(id, kind, target string) string {
	return fmt.Sprintf(`<Relationship Id="%s" Type="%s%s" Target="%s"/>`, id, officeRel, kind, target)
}
func officeOverride(name, content string) string {
	return fmt.Sprintf(`<Override PartName="/%s" ContentType="%s"/>`, name, content)
}

func officePackage(parts map[string]string, main, overrides string) ([]byte, error) {
	return officePackageWithMedia(parts, nil, main, overrides)
}

func officePackageWithMedia(parts map[string]string, media map[string][]byte, main, overrides string) ([]byte, error) {
	if len(media) > 0 {
		overrides += `<Default Extension="png" ContentType="image/png"/>`
	}
	parts["[Content_Types].xml"] = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` + overrides + `</Types>`
	parts["_rels/.rels"] = officeRels(officeRelTag("rId1", "officeDocument", main))
	var names []string
	for k := range parts {
		names = append(names, k)
	}
	for k := range media {
		names = append(names, k)
	}
	sort.Strings(names)
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, k := range names {
		w, err := z.Create(k)
		if err != nil {
			return nil, err
		}
		if data, ok := media[k]; ok {
			if _, err = w.Write(data); err != nil {
				return nil, err
			}
			continue
		}
		if _, err = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+parts[k]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func wordParagraph(text string, bold bool) string {
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		b.WriteString(`<w:p><w:pPr><w:spacing w:after="50"/></w:pPr><w:r><w:rPr>`)
		if bold {
			b.WriteString(`<w:b/>`)
		}
		b.WriteString(`<w:sz w:val="20"/></w:rPr><w:t xml:space="preserve">` + xmlText(line) + `</w:t></w:r></w:p>`)
	}
	return b.String()
}

func wordTableRow(cells []string, header bool) string {
	return wordTableCells(cells, header, []int{3200, 4600, 3300, 3900})
}

func wordTableCells(cells []string, header bool, widths []int) string {
	var b strings.Builder
	b.WriteString("<w:tr>")
	if header {
		b.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
	}
	for i, cell := range cells {
		fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, widths[i])
		if header {
			b.WriteString(`<w:shd w:val="clear" w:fill="DCEAE4"/>`)
		}
		b.WriteString("</w:tcPr>" + wordParagraph(cell, header) + "</w:tc>")
	}
	b.WriteString("</w:tr>")
	return b.String()
}

func wordAnnex(a inventoryAnnex) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, `<w:document xmlns:w="%s" xmlns:r="%s"><w:body>`, wordNS, strings.TrimSuffix(officeRel, "/"))
	b.WriteString(wordParagraph("Anexo psicossocial · Inventário", true))
	b.WriteString(wordParagraph(fmt.Sprintf("%s · %s · Versão %d · %s", a.Company, a.Cycle, a.Version, a.Method), false))
	b.WriteString(wordParagraph("AEP · "+a.AEP, false))
	if a.Notice != "" {
		b.WriteString(wordParagraph(a.Notice, true))
	}
	for i, t := range a.Tables {
		if i > 0 {
			b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
		}
		b.WriteString(wordParagraph(fmt.Sprintf("%s · Base válida %d", t.Scope, t.Base), true))
		b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="15000" w:type="dxa"/><w:tblBorders><w:top w:val="single" w:sz="4" w:color="9AA9A3"/><w:left w:val="single" w:sz="4" w:color="9AA9A3"/><w:bottom w:val="single" w:sz="4" w:color="9AA9A3"/><w:right w:val="single" w:sz="4" w:color="9AA9A3"/><w:insideH w:val="single" w:sz="4" w:color="9AA9A3"/><w:insideV w:val="single" w:sz="4" w:color="9AA9A3"/></w:tblBorders><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="3200"/><w:gridCol w:w="4600"/><w:gridCol w:w="3300"/><w:gridCol w:w="3900"/></w:tblGrid>`)
		headers := slicesOfHeaders(t.Scope)
		b.WriteString(wordTableRow(headers, true))
		for _, r := range t.Rows {
			b.WriteString(wordTableRow(r, false))
		}
		b.WriteString("</w:tbl>")
	}
	b.WriteString(`<w:sectPr><w:pgSz w:w="16838" w:h="11906" w:orient="landscape"/><w:pgMar w:top="720" w:right="720" w:bottom="720" w:left="720" w:header="360" w:footer="360" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	return officePackage(map[string]string{"word/document.xml": b.String()}, "word/document.xml", officeOverride("word/document.xml", wordMime+".main+xml"))
}

func slicesOfHeaders(scope string) []string {
	h := append([]string(nil), annexColumns...)
	h[0] = scope + " · " + h[0]
	return h
}

func sheetRow(n int, cells []string, style int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<row r="%d">`, n)
	for i, v := range cells {
		fmt.Fprintf(&b, `<c r="%c%d" t="inlineStr" s="%d"><is><t xml:space="preserve">%s</t></is></c>`, 'A'+i, n, style, xmlText(v))
	}
	b.WriteString("</row>")
	return b.String()
}

func excelAnnex(a inventoryAnnex) ([]byte, error) {
	const spreadsheetType = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	parts := map[string]string{}
	var sheets, rels, overrides, printTitles strings.Builder
	overrides.WriteString(officeOverride("xl/workbook.xml", spreadsheetType+"sheet.main+xml"))
	for i, t := range a.Tables {
		n := i + 1
		id := fmt.Sprintf("rId%d", n)
		part := fmt.Sprintf("worksheets/sheet%d.xml", n)
		label := fmt.Sprintf("Setor %d", i)
		if i == 0 {
			label = "Empresa toda"
		}
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d" r:id="%s"/>`, label, n, id)
		fmt.Fprintf(&printTitles, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">'%s'!$1:$4</definedName>`, i, label)
		rels.WriteString(officeRelTag(id, "worksheet", part))
		overrides.WriteString(officeOverride("xl/"+part, spreadsheetType+"worksheet+xml"))
		var b strings.Builder
		fmt.Fprintf(&b, `<worksheet xmlns="%s"><sheetPr><pageSetUpPr fitToPage="1"/></sheetPr><sheetViews><sheetView workbookViewId="0"><pane ySplit="4" topLeftCell="A5" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols><col min="1" max="1" width="40" customWidth="1"/><col min="2" max="4" width="64" customWidth="1"/></cols><sheetData>`, sheetNS)
		b.WriteString(sheetRow(1, []string{t.Scope, a.Company, a.Cycle, fmt.Sprintf("Versão %d · %s", a.Version, a.Method)}, 1))
		b.WriteString(sheetRow(2, []string{fmt.Sprintf("Base válida %d", t.Base), "AEP · " + a.AEP}, 0))
		b.WriteString(sheetRow(3, []string{a.Notice}, 0))
		b.WriteString(sheetRow(4, annexColumns, 1))
		for j, row := range t.Rows {
			b.WriteString(sheetRow(j+5, row, 0))
		}
		b.WriteString(`</sheetData><pageSetup paperSize="9" orientation="landscape" fitToWidth="1" fitToHeight="0"/></worksheet>`)
		parts["xl/"+part] = b.String()
	}
	parts["xl/workbook.xml"] = fmt.Sprintf(`<workbook xmlns="%s" xmlns:r="%s"><sheets>%s</sheets><definedNames>%s</definedNames></workbook>`, sheetNS, strings.TrimSuffix(officeRel, "/"), sheets.String(), printTitles.String())
	rels.WriteString(officeRelTag("styles", "styles", "styles.xml"))
	parts["xl/_rels/workbook.xml.rels"] = officeRels(rels.String())
	overrides.WriteString(officeOverride("xl/styles.xml", spreadsheetType+"styles+xml"))
	parts["xl/styles.xml"] = fmt.Sprintf(`<styleSheet xmlns="%s"><fonts count="2"><font><sz val="11"/><name val="Arial"/></font><font><b/><sz val="11"/><name val="Arial"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf fontId="0" xfId="0" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf><xf fontId="1" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`, sheetNS)
	return officePackage(parts, "xl/workbook.xml", overrides.String())
}
