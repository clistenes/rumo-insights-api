package main

import (
	"fmt"
	"strconv"
	"strings"
)

const pptMime = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
const pptType = "application/vnd.openxmlformats-officedocument.presentationml."
const drawingNS = "http://schemas.openxmlformats.org/drawingml/2006/main"
const slideNS = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="` + drawingNS + `" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
const groupProperties = `<p:nvGrpSpPr><p:cNvPr id="1" name="Grupo"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
const slideColorMap = `<p:clrMap accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" bg1="lt1" bg2="lt2" folHlink="folHlink" hlink="hlink" tx1="dk1" tx2="dk2"/>`

func presentationTheme() string {
	var palette strings.Builder
	for _, color := range [][2]string{{"dk1", "19352D"}, {"lt1", "FFFFFF"}, {"dk2", "275043"}, {"lt2", "E7EEE9"}, {"accent1", "275043"}, {"accent2", "19352D"}, {"accent3", "275043"}, {"accent4", "19352D"}, {"accent5", "275043"}, {"accent6", "19352D"}, {"hlink", "275043"}, {"folHlink", "19352D"}} {
		fmt.Fprintf(&palette, `<a:%s><a:srgbClr val="%s"/></a:%s>`, color[0], color[1], color[0])
	}
	fonts := `<a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/>`
	fill := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	return `<a:theme xmlns:a="` + drawingNS + `" name="Rumo"><a:themeElements><a:clrScheme name="Rumo">` + palette.String() + `</a:clrScheme><a:fontScheme name="Rumo"><a:majorFont>` + fonts + `</a:majorFont><a:minorFont>` + fonts + `</a:minorFont></a:fontScheme><a:fmtScheme name="Rumo"><a:fillStyleLst>` + strings.Repeat(fill, 3) + `</a:fillStyleLst><a:lnStyleLst>` + strings.Repeat(`<a:ln w="12700">`+fill+`</a:ln>`, 3) + `</a:lnStyleLst><a:effectStyleLst>` + strings.Repeat(`<a:effectStyle><a:effectLst/></a:effectStyle>`, 3) + `</a:effectStyleLst><a:bgFillStyleLst>` + strings.Repeat(fill, 3) + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}

func slideTextBox(id int, name string, y, height, size int, bold bool, lines []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="600000" y="%d"/><a:ext cx="10950000" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/>`, id, name, y, height)
	for _, line := range lines {
		fmt.Fprintf(&b, `<a:p><a:pPr><a:spcAft><a:spcPts val="500"/></a:spcAft></a:pPr><a:r><a:rPr lang="pt-BR" sz="%d" b="%t"><a:solidFill><a:srgbClr val="19352D"/></a:solidFill><a:latin typeface="Arial"/></a:rPr><a:t>%s</a:t></a:r></a:p>`, size*100, bold, xmlText(line))
	}
	return b.String() + "</p:txBody></p:sp>"
}

func slideLines(paragraphs []string) []string {
	const width = 62
	var lines []string
	for _, para := range strings.Split(strings.Join(paragraphs, "\n"), "\n") {
		var line []rune
		for _, word := range strings.Fields(para) {
			runes := []rune(word)
			if len(line) > 0 && len(line)+1+len(runes) > width {
				lines = append(lines, string(line))
				line = nil
			}
			for len(runes) > width {
				lines = append(lines, string(runes[:width]))
				runes = runes[width:]
			}
			if len(line) > 0 {
				line = append(line, ' ')
			}
			line = append(line, runes...)
		}
		if len(line) > 0 {
			lines = append(lines, string(line))
		}
	}
	return lines
}

// Keep each paragraph on one slide whenever it fits, including protection notices.
func slidePages(paragraphs []string) [][]string {
	const limit = 7
	var pages [][]string
	var current []string
	for _, paragraph := range paragraphs {
		lines := slideLines([]string{paragraph})
		if len(current) > 0 && len(current)+len(lines) > limit {
			pages = append(pages, current)
			current = nil
		}
		for len(lines) > limit {
			pages = append(pages, lines[:limit])
			lines = lines[limit:]
		}
		current = append(current, lines...)
	}
	if len(current) > 0 {
		pages = append(pages, current)
	}
	return pages
}

func feedbackSlides(title, caption string, sections []reportSection) ([]byte, error) {
	blank := `<p:cSld><p:spTree>` + groupProperties + `</p:spTree></p:cSld>`
	master := "ppt/slideMasters/slideMaster1.xml"
	layout := "ppt/slideLayouts/slideLayout1.xml"
	theme := "ppt/theme/theme1.xml"
	main := "ppt/presentation.xml"
	parts := map[string]string{
		master: `<p:sldMaster ` + slideNS + `>` + blank + slideColorMap + `<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst><p:txStyles><p:titleStyle/><p:bodyStyle/><p:otherStyle/></p:txStyles></p:sldMaster>`,
		layout: `<p:sldLayout ` + slideNS + ` type="blank" preserve="1">` + blank + `<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`,
		theme:  presentationTheme(),
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": officeRels(officeRelTag("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml") + officeRelTag("rId2", "theme", "../theme/theme1.xml")),
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": officeRels(officeRelTag("rId1", "slideMaster", "../slideMasters/slideMaster1.xml")),
		"ppt/presProps.xml":                            `<p:presentationPr ` + slideNS + `/>`,
	}
	var overrides, ids, rels strings.Builder
	overrides.WriteString(officeOverride(main, pptMime+".main+xml") + officeOverride(layout, pptType+"slideLayout+xml") + officeOverride(master, pptType+"slideMaster+xml") + officeOverride(theme, "application/vnd.openxmlformats-officedocument.theme+xml") + officeOverride("ppt/presProps.xml", pptType+"presProps+xml"))
	rels.WriteString(officeRelTag("rMaster", "slideMaster", "slideMasters/slideMaster1.xml") + officeRelTag("rProps", "presProps", "presProps.xml"))
	page := 0
	for _, section := range append([]reportSection{{Title: title, Lines: []string{caption}}}, sections...) {
		for _, lines := range slidePages(section.Lines) {
			page++
			file := "slide" + strconv.Itoa(page) + ".xml"
			rid := "rSlide" + strconv.Itoa(page)
			fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="%s"/>`, 255+page, rid)
			rels.WriteString(officeRelTag(rid, "slide", "slides/"+file))
			path := "ppt/slides/" + file
			overrides.WriteString(officeOverride(path, pptType+"slide+xml"))
			parts["ppt/slides/_rels/"+file+".rels"] = officeRels(officeRelTag("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"))
			parts[path] = `<p:sld ` + slideNS + `><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree>` + groupProperties +
				slideTextBox(2, "Título", 350000, 860000, 32, true, []string{section.Title}) +
				slideTextBox(3, "Conteúdo", 1530000, 4550000, 21, false, lines) +
				slideTextBox(4, "Página", 6250000, 400000, 13, false, []string{"Rumo Insights · " + strconv.Itoa(page)}) +
				`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`

		}
	}
	parts[main] = `<p:presentation ` + slideNS + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rMaster"/></p:sldMasterIdLst><p:sldIdLst>` + ids.String() + `</p:sldIdLst><p:sldSz cx="12192000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`
	parts["ppt/_rels/presentation.xml.rels"] = officeRels(rels.String())
	return officePackage(parts, main, overrides.String())
}
