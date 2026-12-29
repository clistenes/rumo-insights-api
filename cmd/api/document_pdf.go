package main

import (
	"fmt"
	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"strings"
)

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
	return d.pdf.Text(fmt.Sprintf(documentPageLabel+"%d", d.page))
}

func (d *summaryPDF) paragraph(text, font string, size float64, gap float64) error {
	if err := d.pdf.SetFont(font, "", size); err != nil {
		return err
	}
	lines, err := d.pdf.SplitTextWithWordWrap(strings.Join(strings.Fields(text), " "), 504)
	if err != nil {
		return err
	}
	// Avoid splitting a short notice across a page header and footer.
	if len(lines) <= 6 && d.y+float64(len(lines))*(size+4) > 782 {
		if err := d.newPage(); err != nil {
			return err
		}
		if err := d.pdf.SetFont(font, "", size); err != nil {
			return err
		}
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
