package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"image/png"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/signintech/gopdf"
)

//go:embed rumo-report-v1.png
var rumoReportLogo []byte

type reportBrand struct {
	ShowFarol   bool   `json:"showFarol,omitempty"`
	Issuer      string `json:"issuer"`
	Credit      string `json:"credit"`
	Rumo        bool   `json:"rumo"`
	IssuerLogo  string `json:"issuerLogo,omitempty"`
	CompanyLogo string `json:"companyLogo,omitempty"`
}

func reportBrandAtDraft(ctx context.Context, tx pgx.Tx, org pgtype.UUID) (reportBrand, error) {
	var b reportBrand
	var count int
	err := tx.QueryRow(ctx, `WITH partners AS (SELECT o.id,o.name FROM rumo.portfolio_assignments a JOIN rumo.organizations o ON o.id=a.partner_id
        WHERE a.client_id=$1 AND a.white_label AND a.revoked_at IS NULL AND o.archived_at IS NULL),
        brand AS (SELECT * FROM partners ORDER BY id LIMIT 1)
        SELECT rumo.show_farol($1),(SELECT count(*) FROM partners),COALESCE((SELECT name FROM brand),'Rumo Insights'),
        COALESCE((SELECT CASE WHEN png IS NOT NULL THEN id::text END FROM rumo.report_logos WHERE organization_id=(SELECT id FROM brand) ORDER BY revision DESC LIMIT 1),''),
        COALESCE((SELECT CASE WHEN png IS NOT NULL THEN id::text END FROM rumo.report_logos WHERE organization_id=$1 ORDER BY revision DESC LIMIT 1),'')`, org).Scan(&b.ShowFarol, &count, &b.Issuer, &b.IssuerLogo, &b.CompanyLogo)
	if err != nil {
		return b, err
	}
	if count > 1 {
		return b, cycleError("Há mais de uma parceira com marca própria ativa. Confira a vinculação da empresa antes da emissão.")
	}
	b.Rumo = count == 0
	b.Credit = "Tecnologia Rumo Insights"
	if b.Rumo {
		b.Credit = "Elaborado com a plataforma Rumo Insights"
	}
	return b, nil
}

type reportImage struct {
	label string
	data  []byte
}

func (b reportBrand) images(ctx context.Context, tx pgx.Tx, company string) ([]reportImage, error) {
	var images []reportImage
	if b.Rumo {
		images = append(images, reportImage{b.Issuer, rumoReportLogo})
	}
	for _, logo := range []struct{ id, name string }{{b.IssuerLogo, b.Issuer}, {b.CompanyLogo, company}} {
		if logo.id == "" {
			continue
		}
		var data []byte
		if err := tx.QueryRow(ctx, `SELECT png FROM rumo.report_logos WHERE id=$1 AND png IS NOT NULL`, logo.id).Scan(&data); err != nil {
			return nil, err
		}
		images = append(images, reportImage{logo.name, data})
	}
	return images, nil
}

func drawReportImages(pdf *summaryPDF, word *strings.Builder, images []reportImage, parts map[string]string, media map[string][]byte) error {
	var rels strings.Builder
	var height float64
	if len(images) == 0 {
		return nil
	}
	word.WriteString("<w:p>")
	for i, item := range images {
		cfg, err := png.DecodeConfig(bytes.NewReader(item.data))
		if err != nil {
			return err
		}
		factor := math.Min(145/float64(cfg.Width), 44/float64(cfg.Height))
		width, h := factor*float64(cfg.Width), factor*float64(cfg.Height)
		height = math.Max(height, h)
		holder, err := gopdf.ImageHolderByBytes(item.data)
		if err != nil {
			return err
		}
		if bytes.Equal(item.data, rumoReportLogo) {
			pdf.pdf.SetFillColor(12, 59, 70)
			pdf.pdf.RectFromUpperLeftWithStyle(38+float64(i)*175, pdf.y-4, width+8, h+8, "F")
		}
		if err = pdf.pdf.ImageByHolder(holder, 42+float64(i)*175, pdf.y, &gopdf.Rect{W: width, H: h}); err != nil {
			return err
		}
		id := fmt.Sprintf("logo%d", i+1)
		path := "media/" + id + ".png"
		media["word/"+path] = item.data
		rels.WriteString(officeRelTag(id, "image", path))
		wEMU, hEMU := int(width*12700), int(h*12700)
		fmt.Fprintf(word, `<w:r><w:drawing><wp:inline xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="%s"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`, wEMU, hEMU, i+1, xmlText(item.label), i+1, xmlText(item.label), id, wEMU, hEMU)
	}
	word.WriteString("</w:p>")
	parts["word/_rels/document.xml.rels"] = officeRels(rels.String())
	pdf.y += height + 8
	return nil
}
