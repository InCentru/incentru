// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"bytes"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/signintech/gopdf"
)

var (
	//go:embed fonts/IBMPlexSans-Regular.ttf
	plexRegular []byte
	//go:embed fonts/IBMPlexSans-SemiBold.ttf
	plexSemiBold []byte
)

// pdfSubject is how a PDF copy names its id in the document's subject.
const pdfSubject = "incentru copy "

// A4 portrait, in points.
const (
	pageW, pageH = 595.28, 841.89
	margin       = 40.0
	footerH      = 36.0
	cellPad      = 4.0
	lineH        = 12.0
)

// writePDF writes the sheet as tables on A4 pages, with labels' footer and a page number on
// every page.
func writePDF(sheet *Sheet, id string, l Labels) ([]byte, error) {
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: gopdf.Rect{W: pageW, H: pageH}, Unit: gopdf.UnitPT})
	if err := pdf.AddTTFFontData("plex", plexRegular); err != nil {
		return nil, err
	}
	if err := pdf.AddTTFFontData("plex-semibold", plexSemiBold); err != nil {
		return nil, err
	}
	info := gopdf.PdfInfo{Title: sheet.Title, Creator: "incentru", Producer: "incentru"}
	if id != "" {
		info.Subject = pdfSubject + id
	}
	pdf.SetInfo(info)
	w := &pdfWriter{pdf: pdf}
	w.newPage()
	if err := w.text("plex-semibold", 15, sheet.Title, pageW-2*margin); err != nil {
		return nil, err
	}
	w.y += 6
	for _, sec := range sheet.Sections {
		if err := w.section(sec); err != nil {
			return nil, err
		}
	}
	// The footers, once the number of pages is known.
	pages := pdf.GetNumberOfPages()
	for p := 1; p <= pages; p++ {
		if err := pdf.SetPage(p); err != nil {
			return nil, err
		}
		if err := pdf.SetFont("plex", "", 8); err != nil {
			return nil, err
		}
		pdf.SetTextColor(90, 90, 90)
		lines, err := pdf.SplitTextWithWordWrap(l.Footer, pageW-2*margin-70)
		if err != nil {
			return nil, err
		}
		y := pageH - margin/2 - float64(len(lines))*10
		for _, line := range lines {
			pdf.SetXY(margin, y)
			if err := pdf.Cell(nil, line); err != nil {
				return nil, err
			}
			y += 10
		}
		if l.Page != "" {
			num := fmt.Sprintf(l.Page, p, pages)
			nw, _ := pdf.MeasureTextWidth(num)
			pdf.SetXY(pageW-margin-nw, pageH-margin/2-10)
			if err := pdf.Cell(nil, num); err != nil {
				return nil, err
			}
		}
	}
	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type pdfWriter struct {
	pdf *gopdf.GoPdf
	y   float64
}

func (w *pdfWriter) newPage() {
	w.pdf.AddPage()
	w.y = margin
}

func (w *pdfWriter) bottom() float64 { return pageH - margin - footerH }

// text writes text in font and size, wrapped at width, from the left margin.
func (w *pdfWriter) text(font string, size float64, text string, width float64) error {
	if err := w.pdf.SetFont(font, "", size); err != nil {
		return err
	}
	w.pdf.SetTextColor(20, 20, 20)
	lines, err := w.wrap(text, width)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if w.y+size*1.3 > w.bottom() {
			w.newPage()
		}
		w.pdf.SetXY(margin, w.y)
		if err := w.pdf.Cell(nil, line); err != nil {
			return err
		}
		w.y += size * 1.3
	}
	return nil
}

func (w *pdfWriter) wrap(text string, width float64) ([]string, error) {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if strings.TrimSpace(para) == "" {
			out = append(out, "")
			continue
		}
		lines, err := w.pdf.SplitTextWithWordWrap(para, width)
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	return out, nil
}

// section writes a section's title and its table, the columns again on top of each new page.
func (w *pdfWriter) section(sec Section) error {
	if w.y+60 > w.bottom() {
		w.newPage()
	}
	w.y += 8
	if sec.Title != "" {
		if err := w.text("plex-semibold", 11, sec.Title, pageW-2*margin); err != nil {
			return err
		}
		w.y += 2
	}
	if len(sec.Columns) == 0 {
		return nil
	}
	widths := w.widths(sec)
	if err := w.row(sec.Columns, widths, true); err != nil {
		return err
	}
	for _, row := range sec.Rows {
		if err := w.pdf.SetFont("plex", "", 9); err != nil {
			return err
		}
		h, err := w.height(row, widths)
		if err != nil {
			return err
		}
		if w.y+h > w.bottom() {
			w.newPage()
			if err := w.row(sec.Columns, widths, true); err != nil {
				return err
			}
		}
		if err := w.row(row, widths, false); err != nil {
			return err
		}
	}
	return nil
}

// maxWord is the most width a column gets only to keep its longest word in one piece.
const maxWord = 80.0

// widths shares the page's width among the columns by how long their texts are, each at least
// a share of its own and, while there is room, wide enough for its longest word.
func (w *pdfWriter) widths(sec Section) []float64 {
	n := len(sec.Columns)
	weight := make([]float64, n)
	word := make([]string, n)
	longest := func(i int, text string) {
		for _, x := range strings.Fields(text) {
			if len([]rune(x)) > len([]rune(word[i])) {
				word[i] = x
			}
		}
	}
	for i, c := range sec.Columns {
		weight[i] = float64(min(len([]rune(c)), 40))
		longest(i, c)
	}
	for _, row := range sec.Rows {
		for i := 0; i < n && i < len(row); i++ {
			weight[i] = max(weight[i], float64(min(len([]rune(row[i])), 40)))
			longest(i, row[i])
		}
	}
	total := 0.0
	for i := range weight {
		weight[i] = max(weight[i], 6)
		total += weight[i]
	}
	out := make([]float64, n)
	rest := pageW - 2*margin
	if err := w.pdf.SetFont("plex-semibold", "", 9); err == nil {
		for i := range word {
			if wide, err := w.pdf.MeasureTextWidth(word[i]); err == nil {
				out[i] = min(wide+2*cellPad+1, maxWord)
				rest -= out[i]
			}
		}
	}
	if rest < 0 {
		clear(out)
		rest = pageW - 2*margin
	}
	for i := range weight {
		out[i] += rest * weight[i] / total
	}
	return out
}

func (w *pdfWriter) height(row []string, widths []float64) (float64, error) {
	most := 1
	for i, width := range widths {
		cell := ""
		if i < len(row) {
			cell = row[i]
		}
		lines, err := w.wrap(cell, width-2*cellPad)
		if err != nil {
			return 0, err
		}
		most = max(most, len(lines))
	}
	return float64(most)*lineH + 2*cellPad, nil
}

func (w *pdfWriter) row(cells []string, widths []float64, head bool) error {
	font := "plex"
	if head {
		font = "plex-semibold"
	}
	if err := w.pdf.SetFont(font, "", 9); err != nil {
		return err
	}
	h, err := w.height(cells, widths)
	if err != nil {
		return err
	}
	w.pdf.SetTextColor(20, 20, 20)
	x := margin
	for i, width := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		lines, err := w.wrap(cell, width-2*cellPad)
		if err != nil {
			return err
		}
		y := w.y + cellPad
		for _, line := range lines {
			w.pdf.SetXY(x+cellPad, y)
			if err := w.pdf.Cell(nil, line); err != nil {
				return err
			}
			y += lineH
		}
		x += width
	}
	w.y += h
	w.pdf.SetStrokeColor(200, 200, 200)
	w.pdf.SetLineWidth(0.5)
	w.pdf.Line(margin, w.y, pageW-margin, w.y)
	return nil
}

// pdfID returns the copy id a PDF copy names in its subject, or "".
func pdfID(b []byte) string {
	units := utf16.Encode([]rune(pdfSubject))
	var want strings.Builder
	for _, u := range units {
		fmt.Fprintf(&want, "%04X", u)
	}
	i := bytes.Index(b, []byte(want.String()))
	if i < 0 {
		if j := bytes.Index(b, []byte(pdfSubject)); j >= 0 {
			id := string(b[j+len(pdfSubject) : min(len(b), j+len(pdfSubject)+8)])
			if ValidID(id) {
				return id
			}
		}
		return ""
	}
	start := i + want.Len()
	if start+32 > len(b) {
		return ""
	}
	raw, err := hex.DecodeString(string(b[start : start+32]))
	if err != nil {
		return ""
	}
	var rs []uint16
	for k := 0; k+1 < len(raw); k += 2 {
		rs = append(rs, uint16(raw[k])<<8|uint16(raw[k+1]))
	}
	if id := string(utf16.Decode(rs)); ValidID(id) {
		return id
	}
	return ""
}
