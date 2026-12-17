package recognitionprovider

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	r "thing-connect/internal/recognition"
)

func renderRichDocMarkdown(b *strings.Builder, doc r.RichDocument) {
	if doc.Eyebrow != "" {
		fmt.Fprintf(b, "> %s\n\n", doc.Eyebrow)
	}
	if doc.Title != "" {
		fmt.Fprintf(b, "## %s\n\n", doc.Title)
	}
	if doc.Subtitle != "" {
		b.WriteString(doc.Subtitle + "\n\n")
	}
	writeCard := func(card r.RichCard) {
		if card.Title != "" {
			fmt.Fprintf(b, "#### %s\n\n", card.Title)
		}
		if card.Intro != "" {
			b.WriteString(card.Intro + "\n\n")
		}
		for _, blk := range card.Blocks {
			switch blk.Type {
			case "paragraph":
				b.WriteString(blk.Text + "\n\n")
			case "callout":
				label := blk.Label
				if label == "" {
					label = "提示"
				}
				fmt.Fprintf(b, "> **%s**：%s\n\n", label, blk.Text)
			case "two_col_cards":
				for _, col := range blk.Columns {
					head := col.Title
					if col.Badge != "" {
						head += "（" + col.Badge + "）"
					}
					if head != "" {
						fmt.Fprintf(b, "**%s**\n", head)
					}
					if col.Subtitle != "" {
						b.WriteString(col.Subtitle + "\n")
					}
					for _, it := range col.Items {
						fmt.Fprintf(b, "- %s\n", it)
					}
					b.WriteString("\n")
				}
			case "layer_diagram":
				for i, l := range blk.Layers {
					line := "**" + l.Title + "**"
					if l.Detail != "" {
						line += "：" + l.Detail
					}
					b.WriteString(line + "\n")
					if i < len(blk.Layers)-1 {
						if l.Arrow != "" {
							fmt.Fprintf(b, "↓ %s\n", l.Arrow)
						} else {
							b.WriteString("↓\n")
						}
					}
				}
				if blk.Note != "" {
					fmt.Fprintf(b, "\n*%s*\n", blk.Note)
				}
				b.WriteString("\n")
			case "step_flow":
				for _, st := range blk.Steps {
					head := st.Title
					if st.Badge != "" {
						head += " [" + st.Badge + "]"
					}
					fmt.Fprintf(b, "%s. **%s**：%s\n", st.Num, head, st.Detail)
				}
				b.WriteString("\n")
			case "metric_bars":
				for _, bar := range blk.Bars {
					fmt.Fprintf(b, "- **%s**：%s\n", bar.Label, bar.Value)
				}
				if blk.Note != "" {
					fmt.Fprintf(b, "\n*%s*\n", blk.Note)
				}
				b.WriteString("\n")
			case "badge_table":
				if len(blk.Headers) > 0 {
					b.WriteString("|")
					for _, h := range blk.Headers {
						fmt.Fprintf(b, " %s |", escapeMDCell(h))
					}
					b.WriteString("\n|")
					for range blk.Headers {
						b.WriteString(" --- |")
					}
					b.WriteString("\n")
				}
				for _, row := range blk.Rows {
					b.WriteString("|")
					for _, cell := range row.Cells {
						if cell == "" {
							cell = "—"
						}
						fmt.Fprintf(b, " %s |", escapeMDCell(cell))
					}
					b.WriteString("\n")
				}
				b.WriteString("\n")
			case "kv_list":
				for _, it := range blk.Items {
					fmt.Fprintf(b, "- **%s**：%s\n", it.Key, it.Value)
				}
				b.WriteString("\n")
			}
		}
		if card.Footer != "" {
			b.WriteString(card.Footer + "\n\n")
		}
	}

	if doc.Overview != nil {
		writeCard(*doc.Overview)
	}
	for _, part := range doc.Parts {
		fmt.Fprintf(b, "### %s · %s\n\n", part.Label, part.Title)
		if part.Subtitle != "" {
			b.WriteString(part.Subtitle + "\n\n")
		}
		for _, card := range part.Cards {
			writeCard(card)
		}
	}
}

func renderRichDocPlainText(b *strings.Builder, doc r.RichDocument) {
	if doc.Eyebrow != "" {
		b.WriteString(doc.Eyebrow + "\n")
	}
	if doc.Title != "" {
		b.WriteString(stripBoldMarkers(doc.Title) + "\n")
	}
	if doc.Subtitle != "" {
		b.WriteString(stripBoldMarkers(doc.Subtitle) + "\n")
	}
	writeCard := func(card r.RichCard) {
		if card.Title != "" {
			fmt.Fprintf(b, "\n[%s]\n", stripBoldMarkers(card.Title))
		}
		if card.Intro != "" {
			b.WriteString(stripBoldMarkers(card.Intro) + "\n")
		}
		for _, blk := range card.Blocks {
			switch blk.Type {
			case "paragraph":
				b.WriteString(stripBoldMarkers(blk.Text) + "\n")
			case "callout":
				label := blk.Label
				if label == "" {
					label = "提示"
				}
				fmt.Fprintf(b, "【%s】%s\n", label, stripBoldMarkers(blk.Text))
			case "two_col_cards":
				for _, col := range blk.Columns {
					head := col.Title
					if col.Badge != "" {
						head += "（" + col.Badge + "）"
					}
					if head != "" {
						b.WriteString(head + "：\n")
					}
					for _, it := range col.Items {
						b.WriteString("- " + stripBoldMarkers(it) + "\n")
					}
				}
			case "layer_diagram":
				for i, l := range blk.Layers {
					line := l.Title
					if l.Detail != "" {
						line += "：" + l.Detail
					}
					b.WriteString(stripBoldMarkers(line) + "\n")
					if i < len(blk.Layers)-1 {
						if l.Arrow != "" {
							fmt.Fprintf(b, "  ↓ %s\n", l.Arrow)
						} else {
							b.WriteString("  ↓\n")
						}
					}
				}
				if blk.Note != "" {
					b.WriteString(stripBoldMarkers(blk.Note) + "\n")
				}
			case "step_flow":
				for _, st := range blk.Steps {
					head := st.Title
					if st.Badge != "" {
						head += " [" + st.Badge + "]"
					}
					fmt.Fprintf(b, "%s. %s：%s\n", st.Num, stripBoldMarkers(head), stripBoldMarkers(st.Detail))
				}
			case "metric_bars":
				for _, bar := range blk.Bars {
					fmt.Fprintf(b, "- %s：%s\n", bar.Label, bar.Value)
				}
				if blk.Note != "" {
					b.WriteString(stripBoldMarkers(blk.Note) + "\n")
				}
			case "badge_table":
				for _, row := range blk.Rows {
					var parts []string
					for i, cell := range row.Cells {
						if i < len(blk.Headers) && blk.Headers[i] != "" {
							parts = append(parts, blk.Headers[i]+"："+cell)
						} else {
							parts = append(parts, cell)
						}
					}
					b.WriteString("- " + strings.Join(parts, " | ") + "\n")
				}
			case "kv_list":
				for _, it := range blk.Items {
					fmt.Fprintf(b, "- %s：%s\n", stripBoldMarkers(it.Key), stripBoldMarkers(it.Value))
				}
			}
		}
		if card.Footer != "" {
			b.WriteString(stripBoldMarkers(card.Footer) + "\n")
		}
	}
	if doc.Overview != nil {
		writeCard(*doc.Overview)
	}
	for _, part := range doc.Parts {
		fmt.Fprintf(b, "\n=== %s %s ===\n", part.Label, part.Title)
		if part.Subtitle != "" {
			b.WriteString(stripBoldMarkers(part.Subtitle) + "\n")
		}
		for _, card := range part.Cards {
			writeCard(card)
		}
	}
}

func pdfBadgeColors(tone string) (bgR, bgG, bgB, fgR, fgG, fgB int) {
	switch tone {
	case "green":
		return 236, 253, 245, 5, 150, 105
	case "amber":
		return 255, 251, 235, 217, 119, 6
	case "gray":
		return 243, 244, 246, 75, 85, 99
	default:
		return 239, 246, 255, 37, 99, 235
	}
}

func pdfCleanText(s string) string {
	s = stripBoldMarkers(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, rn := range s {
		// Strip emoji & variation selectors unsupported by wqy-zenhei.ttc to avoid tofu boxes in PDF.
		if rn == 0xfe0f || rn == 0x200d || (rn >= 0x1f000 && rn <= 0x1fbff) || (rn >= 0x2600 && rn <= 0x27bf) {
			continue
		}
		b.WriteRune(rn)
	}
	return strings.TrimSpace(b.String())
}

func drawPDFBadge(p *fpdf.Fpdf, x, y float64, text, tone string) float64 {
	text = pdfCleanText(text)
	if text == "" {
		return 0
	}
	p.SetFont("cn", "", 7.8)
	w := p.GetStringWidth(text) + 5.0
	if w < 10 {
		w = 10
	}
	bgR, bgG, bgB, fgR, fgG, fgB := pdfBadgeColors(tone)
	p.SetFillColor(bgR, bgG, bgB)
	p.RoundedRect(x, y, w, 4.8, 1.4, "1234", "F")
	p.SetTextColor(fgR, fgG, fgB)
	p.SetXY(x, y)
	p.CellFormat(w, 4.8, text, "", 0, "C", false, 0, "")
	return w
}

func renderPDFTwoColCards(p *fpdf.Fpdf, cols []r.RichColumnCard, leftX, fullW float64) {
	const gap = 4.5
	for i := 0; i < len(cols); i += 2 {
		pair := cols[i:min(i+2, len(cols))]
		colW := fullW
		if len(pair) == 2 {
			colW = (fullW - gap) / 2.0
		}
		innerW := colW - 8.0

		// Measure each column height to render equal-height rounded cards side by side.
		type colLayout struct {
			titleLines  []string
			badgeInline bool
			badgeLines  []string
			subLines    []string
			itemLines   [][]string
			height      float64
		}
		layouts := make([]colLayout, len(pair))
		maxH := 0.0
		for ci, col := range pair {
			h := 7.5
			badge := pdfCleanText(col.Badge)
			badgeW := 0.0
			if badge != "" {
				p.SetFont("cn", "", 7.8)
				badgeW = p.GetStringWidth(badge) + 5.0
			}
			// Only place badge inline when it is short and leaves comfortable room for title.
			badgeInline := badge != "" && badgeW <= innerW*0.32
			p.SetFont("cn", "", 9.8)
			tW := innerW
			if badgeInline {
				tW = innerW - badgeW - 3.0
			}
			tLines := pdfWrapLines(p, pdfCleanText(col.Title), tW)
			if len(tLines) > 0 {
				h += float64(len(tLines))*5.2 + 1.5
			}
			var badgeLines []string
			if badge != "" && !badgeInline {
				p.SetFont("cn", "", 7.8)
				badgeLines = pdfWrapLines(p, badge, innerW-4.0)
				h += float64(len(badgeLines))*4.6 + 2.4
			}
			var sLines []string
			if sub := pdfCleanText(col.Subtitle); sub != "" {
				p.SetFont("cn", "", 8.3)
				sLines = pdfWrapLines(p, sub, innerW)
				h += float64(len(sLines))*4.6 + 1.2
			}
			p.SetFont("cn", "", 8.8)
			var iLines [][]string
			for _, it := range col.Items {
				ls := pdfWrapLines(p, pdfCleanText(it), innerW-4.0)
				if len(ls) > 0 {
					iLines = append(iLines, ls)
					h += float64(len(ls))*4.9 + 1.4
				}
			}
			if h < 18 {
				h = 18
			}
			layouts[ci] = colLayout{
				titleLines:  tLines,
				badgeInline: badgeInline,
				badgeLines:  badgeLines,
				subLines:    sLines,
				itemLines:   iLines,
				height:      h,
			}
			if h > maxH {
				maxH = h
			}
		}

		pdfEnsureSpace(p, maxH+3.5)
		startY := p.GetY()
		for ci, col := range pair {
			x := leftX + float64(ci)*(colW+gap)
			lay := layouts[ci]
			p.SetFillColor(248, 250, 252)
			p.SetDrawColor(226, 232, 240)
			p.SetLineWidth(0.3)
			p.RoundedRect(x, startY, colW, maxH, 2.8, "1234", "FD")

			cy := startY + 3.8
			badge := pdfCleanText(col.Badge)
			if len(lay.titleLines) > 0 {
				p.SetFont("cn", "", 9.8)
				p.SetTextColor(17, 24, 39)
				for li, ln := range lay.titleLines {
					p.SetXY(x+4.0, cy)
					p.CellFormat(innerW, 5.2, ln, "", 0, "L", false, 0, "")
					if li == 0 && lay.badgeInline {
						p.SetFont("cn", "", 7.8)
						bw := p.GetStringWidth(badge) + 5.0
						if bw < 10 {
							bw = 10
						}
						drawPDFBadge(p, x+colW-4.0-bw, cy+0.2, badge, "blue")
						p.SetFont("cn", "", 9.8)
						p.SetTextColor(17, 24, 39)
					}
					cy += 5.2
				}
				cy += 1.5
			}
			if len(lay.badgeLines) > 0 {
				bh := float64(len(lay.badgeLines))*4.6 + 1.4
				p.SetFillColor(239, 246, 255)
				p.RoundedRect(x+4.0, cy, innerW, bh, 1.4, "1234", "F")
				p.SetFont("cn", "", 7.8)
				p.SetTextColor(37, 99, 235)
				by := cy + 0.7
				for _, ln := range lay.badgeLines {
					p.SetXY(x+6.0, by)
					p.CellFormat(innerW-4.0, 4.6, ln, "", 0, "L", false, 0, "")
					by += 4.6
				}
				cy += bh + 1.5
			}
			if len(lay.subLines) > 0 {
				p.SetFont("cn", "", 8.3)
				p.SetTextColor(100, 116, 139)
				for _, ln := range lay.subLines {
					p.SetXY(x+4.0, cy)
					p.CellFormat(innerW, 4.6, ln, "", 0, "L", false, 0, "")
					cy += 4.6
				}
				cy += 1.2
			}
			for _, ls := range lay.itemLines {
				p.SetFillColor(37, 99, 235)
				p.Circle(x+5.4, cy+2.4, 0.75, "F")
				p.SetFont("cn", "", 8.8)
				p.SetTextColor(55, 65, 81)
				for _, ln := range ls {
					p.SetXY(x+7.8, cy)
					p.CellFormat(innerW-3.8, 4.9, ln, "", 0, "L", false, 0, "")
					cy += 4.9
				}
				cy += 1.4
			}
		}
		p.SetXY(leftX, startY+maxH+3.5)
	}
}

func renderPDFBadgeTable(p *fpdf.Fpdf, headers []string, rows []r.RichTableRow, leftX, fullW float64) {
	colCount := len(headers)
	for _, row := range rows {
		if len(row.Cells) > colCount {
			colCount = len(row.Cells)
		}
	}
	if colCount == 0 {
		return
	}
	// Allocate balanced column widths: give last column extra room for descriptions.
	widths := make([]float64, colCount)
	switch colCount {
	case 2:
		widths[0], widths[1] = fullW*0.30, fullW*0.70
	case 3:
		widths[0], widths[1], widths[2] = fullW*0.22, fullW*0.18, fullW*0.60
	case 4:
		widths[0], widths[1], widths[2], widths[3] = fullW*0.18, fullW*0.24, fullW*0.22, fullW*0.36
	default:
		w := fullW / float64(colCount)
		for i := range widths {
			widths[i] = w
		}
	}

	drawHeader := func() {
		if len(headers) == 0 {
			return
		}
		pdfEnsureSpace(p, 12)
		y := p.GetY()
		p.SetFillColor(248, 250, 252)
		p.SetDrawColor(226, 232, 240)
		p.SetLineWidth(0.25)
		p.Rect(leftX, y, fullW, 7.5, "FD")
		p.SetFont("cn", "", 8.4)
		p.SetTextColor(100, 116, 139)
		cx := leftX
		for i := 0; i < colCount; i++ {
			lbl := ""
			if i < len(headers) {
				lbl = stripBoldMarkers(headers[i])
			}
			p.SetXY(cx+2.5, y+1.2)
			p.CellFormat(widths[i]-5.0, 5.2, lbl, "", 0, "L", false, 0, "")
			cx += widths[i]
		}
		p.SetXY(leftX, y+7.5)
	}

	drawHeader()
	for _, row := range rows {
		p.SetFont("cn", "", 8.8)
		cellLines := make([][]string, colCount)
		maxLines := 1
		for i := 0; i < colCount; i++ {
			val := ""
			if i < len(row.Cells) {
				val = pdfCleanText(row.Cells[i])
			}
			if val == "" {
				val = "—"
			}
			ls := pdfWrapLines(p, val, widths[i]-5.0)
			if len(ls) == 0 {
				ls = []string{"—"}
			}
			cellLines[i] = ls
			if len(ls) > maxLines {
				maxLines = len(ls)
			}
		}
		rowH := float64(maxLines)*5.0 + 4.4
		if p.GetY()+rowH > 266 {
			p.AddPage()
			drawHeader()
		}
		y := p.GetY()
		p.SetFillColor(255, 255, 255)
		p.SetDrawColor(235, 240, 245)
		p.SetLineWidth(0.25)
		p.Rect(leftX, y, fullW, rowH, "FD")

		cx := leftX
		for i := 0; i < colCount; i++ {
			isBadge := int(row.BadgeCol) >= 0 && int(row.BadgeCol) == i && i < len(row.Cells) && strings.TrimSpace(row.Cells[i]) != ""
			if isBadge {
				drawPDFBadge(p, cx+2.5, y+2.0, row.Cells[i], row.BadgeTone)
			} else {
				p.SetFont("cn", "", 8.8)
				if i == 0 {
					p.SetTextColor(17, 24, 39)
				} else {
					p.SetTextColor(55, 65, 81)
				}
				cy := y + 2.2
				for _, ln := range cellLines[i] {
					p.SetXY(cx+2.5, cy)
					p.CellFormat(widths[i]-5.0, 5.0, ln, "", 0, "L", false, 0, "")
					cy += 5.0
				}
			}
			cx += widths[i]
		}
		p.SetXY(leftX, y+rowH)
	}
	p.Ln(2.5)
}

func renderRichDocPDF(p *fpdf.Fpdf, raw json.RawMessage) bool {
	var doc r.RichDocument
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	const leftX = 18.0
	const fullW = 174.0

	writeLines := func(x, w float64, txt string, size float64, rCol, gCol, bCol int, lineH float64) {
		txt = pdfCleanText(txt)
		if txt == "" {
			return
		}
		p.SetFont("cn", "", size)
		p.SetTextColor(rCol, gCol, bCol)
		for _, ln := range pdfWrapLines(p, txt, w) {
			pdfEnsureSpace(p, lineH+1)
			p.SetX(x)
			p.CellFormat(w, lineH, ln, "", 1, "L", false, 0, "")
		}
	}

	// Editorial document header (WeChat AI Recorder style).
	if doc.Eyebrow != "" {
		writeLines(leftX, fullW, doc.Eyebrow, 9.2, 37, 99, 235, 5.2)
	}
	if doc.Title != "" {
		p.Ln(0.8)
		writeLines(leftX, fullW, doc.Title, 17, 17, 24, 39, 8.8)
	}
	if doc.Subtitle != "" {
		p.Ln(1.0)
		writeLines(leftX, fullW, doc.Subtitle, 9.8, 75, 85, 99, 5.8)
	}
	p.Ln(3)

	renderCard := func(card r.RichCard) {
		if card.Title != "" {
			pdfEnsureSpace(p, 18)
			p.Ln(1.2)
			// Subtle left accent bar on card title.
			y := p.GetY()
			p.SetFillColor(37, 99, 235)
			p.RoundedRect(leftX, y+1.1, 1.6, 4.4, 0.8, "1234", "F")
			writeLines(leftX+3.8, fullW-3.8, card.Title, 11.2, 17, 24, 39, 6.4)
			p.Ln(0.8)
		}
		if card.Intro != "" {
			writeLines(leftX, fullW, card.Intro, 9.4, 55, 65, 81, 5.5)
			p.Ln(1.5)
		}
		for _, blk := range card.Blocks {
			switch blk.Type {
			case "paragraph":
				writeLines(leftX, fullW, blk.Text, 9.4, 55, 65, 81, 5.6)
				p.Ln(1.5)

			case "callout":
				label := blk.Label
				if label == "" {
					label = "提示"
				}
				txt := stripBoldMarkers(blk.Text)
				p.SetFont("cn", "", 9.2)
				lines := pdfWrapLines(p, label+"  "+txt, fullW-12.0)
				boxH := float64(len(lines))*5.4 + 6.5
				pdfEnsureSpace(p, boxH+3)
				y := p.GetY()
				p.SetFillColor(239, 246, 255)
				p.RoundedRect(leftX, y, fullW, boxH, 2.5, "1234", "F")
				p.SetFillColor(37, 99, 235)
				p.Rect(leftX, y, 1.8, boxH, "F")
				p.SetTextColor(30, 58, 138)
				p.SetXY(leftX+5.5, y+3.2)
				for _, ln := range lines {
					p.SetX(leftX + 5.5)
					p.CellFormat(fullW-10.0, 5.4, ln, "", 1, "L", false, 0, "")
				}
				p.SetXY(leftX, y+boxH+3.0)

			case "two_col_cards":
				renderPDFTwoColCards(p, blk.Columns, leftX, fullW)

			case "layer_diagram":
				for i, l := range blk.Layers {
					p.SetFont("cn", "", 9.6)
					titleLines := pdfWrapLines(p, stripBoldMarkers(l.Title), fullW-14.0)
					p.SetFont("cn", "", 8.4)
					detailLines := pdfWrapLines(p, stripBoldMarkers(l.Detail), fullW-14.0)
					boxH := float64(len(titleLines))*5.4 + float64(len(detailLines))*4.8 + 5.8
					pdfEnsureSpace(p, boxH+8)
					y := p.GetY()
					if l.Highlight {
						p.SetFillColor(239, 246, 255)
						p.SetDrawColor(59, 130, 246)
						p.SetLineWidth(0.45)
					} else {
						p.SetFillColor(248, 250, 252)
						p.SetDrawColor(218, 226, 235)
						p.SetLineWidth(0.3)
					}
					p.RoundedRect(leftX, y, fullW, boxH, 2.6, "1234", "FD")
					cy := y + 2.8
					p.SetFont("cn", "", 9.6)
					if l.Highlight {
						p.SetTextColor(29, 78, 216)
					} else {
						p.SetTextColor(17, 24, 39)
					}
					for _, ln := range titleLines {
						p.SetXY(leftX+7.0, cy)
						p.CellFormat(fullW-14.0, 5.4, ln, "", 0, "C", false, 0, "")
						cy += 5.4
					}
					if len(detailLines) > 0 {
						p.SetFont("cn", "", 8.4)
						p.SetTextColor(100, 116, 139)
						for _, ln := range detailLines {
							p.SetXY(leftX+7.0, cy)
							p.CellFormat(fullW-14.0, 4.8, ln, "", 0, "C", false, 0, "")
							cy += 4.8
						}
					}
					p.SetXY(leftX, y+boxH+1.0)
					if i < len(blk.Layers)-1 {
						arrowTxt := "↓"
						if l.Arrow != "" {
							arrowTxt = "↓   " + stripBoldMarkers(l.Arrow)
						}
						p.SetFont("cn", "", 8.4)
						p.SetTextColor(59, 130, 246)
						p.CellFormat(fullW, 5.0, arrowTxt, "", 1, "C", false, 0, "")
					}
				}
				if blk.Note != "" {
					writeLines(leftX, fullW, blk.Note, 8.4, 100, 116, 139, 4.8)
				}
				p.Ln(2.0)

			case "step_flow":
				for si, st := range blk.Steps {
					num := st.Num
					if num == "" {
						num = fmt.Sprintf("%d", si+1)
					}
					p.SetFont("cn", "", 9.6)
					titleLines := pdfWrapLines(p, stripBoldMarkers(st.Title), fullW-28.0)
					p.SetFont("cn", "", 8.9)
					detailLines := pdfWrapLines(p, stripBoldMarkers(st.Detail), fullW-13.0)
					stepH := float64(len(titleLines))*5.4 + float64(len(detailLines))*5.0 + 3.5
					pdfEnsureSpace(p, stepH+2)
					y := p.GetY()

					// Soft blue numbered badge circle.
					p.SetFillColor(239, 246, 255)
					p.Circle(leftX+3.6, y+3.2, 3.2, "F")
					p.SetFont("cn", "", 8.5)
					p.SetTextColor(37, 99, 235)
					p.SetXY(leftX+0.4, y+0.8)
					p.CellFormat(6.4, 4.8, num, "", 0, "C", false, 0, "")

					cy := y + 0.5
					p.SetFont("cn", "", 9.6)
					p.SetTextColor(17, 24, 39)
					for li, ln := range titleLines {
						p.SetXY(leftX+10.5, cy)
						p.CellFormat(fullW-10.5, 5.4, ln, "", 0, "L", false, 0, "")
						if li == 0 && st.Badge != "" {
							tw := p.GetStringWidth(ln)
							if leftX+10.5+tw+18 < leftX+fullW {
								drawPDFBadge(p, leftX+12.5+tw, cy+0.3, st.Badge, "blue")
								p.SetFont("cn", "", 9.6)
								p.SetTextColor(17, 24, 39)
							}
						}
						cy += 5.4
					}
					if len(detailLines) > 0 {
						p.SetFont("cn", "", 8.9)
						p.SetTextColor(75, 85, 99)
						for _, ln := range detailLines {
							p.SetXY(leftX+10.5, cy)
							p.CellFormat(fullW-10.5, 5.0, ln, "", 0, "L", false, 0, "")
							cy += 5.0
						}
					}
					p.SetXY(leftX, cy+2.4)
				}
				p.Ln(1.0)

			case "metric_bars":
				boxH := float64(len(blk.Bars))*11.5 + 6.0
				if blk.Note != "" {
					p.SetFont("cn", "", 8.4)
					boxH += float64(len(pdfWrapLines(p, stripBoldMarkers(blk.Note), fullW-10.0)))*4.8 + 2.0
				}
				pdfEnsureSpace(p, boxH+3)
				startY := p.GetY()
				p.SetFillColor(248, 250, 252)
				p.SetDrawColor(226, 232, 240)
				p.SetLineWidth(0.3)
				p.RoundedRect(leftX, startY, fullW, boxH, 2.8, "1234", "FD")
				cy := startY + 3.5
				for _, bar := range blk.Bars {
					p.SetFont("cn", "", 9.2)
					p.SetTextColor(31, 41, 55)
					p.SetXY(leftX+5.0, cy)
					p.CellFormat(fullW*0.55, 5.0, truncatePDFText(stripBoldMarkers(bar.Label), 24), "", 0, "L", false, 0, "")
					if bar.Highlight {
						p.SetTextColor(37, 99, 235)
					} else {
						p.SetTextColor(100, 116, 139)
					}
					p.SetXY(leftX+fullW*0.55, cy)
					p.CellFormat(fullW*0.45-5.0, 5.0, stripBoldMarkers(bar.Value), "", 0, "R", false, 0, "")
					cy += 5.6
					trackW := fullW - 10.0
					fillW := trackW * float64(bar.Percent) / 100.0
					if fillW < 4.5 {
						fillW = 4.5
					}
					p.SetFillColor(226, 232, 240)
					p.RoundedRect(leftX+5.0, cy, trackW, 2.8, 1.4, "1234", "F")
					if bar.Highlight {
						p.SetFillColor(37, 99, 235)
					} else {
						p.SetFillColor(148, 163, 184)
					}
					p.RoundedRect(leftX+5.0, cy, fillW, 2.8, 1.4, "1234", "F")
					cy += 5.9
				}
				if blk.Note != "" {
					p.SetY(cy + 1.0)
					writeLines(leftX+5.0, fullW-10.0, blk.Note, 8.3, 100, 116, 139, 4.8)
				}
				p.SetXY(leftX, startY+boxH+3.0)

			case "badge_table":
				renderPDFBadgeTable(p, blk.Headers, blk.Rows, leftX, fullW)

			case "kv_list":
				for _, it := range blk.Items {
					line := pdfCleanText(it.Value)
					if it.Key != "" {
						line = pdfCleanText(it.Key) + "：" + line
					}
					p.SetFont("cn", "", 9.2)
					ls := pdfWrapLines(p, line, fullW-5.0)
					pdfEnsureSpace(p, float64(len(ls))*5.4+2)
					y := p.GetY()
					p.SetFillColor(37, 99, 235)
					p.Circle(leftX+1.4, y+2.7, 0.75, "F")
					p.SetTextColor(55, 65, 81)
					for _, ln := range ls {
						p.SetX(leftX + 4.5)
						p.CellFormat(fullW-4.5, 5.4, ln, "", 1, "L", false, 0, "")
					}
					p.Ln(0.8)
				}
				p.Ln(1.0)
			}
		}
		if card.Footer != "" {
			p.SetDrawColor(238, 242, 246)
			p.Line(leftX, p.GetY()+0.5, leftX+fullW, p.GetY()+0.5)
			p.Ln(1.8)
			writeLines(leftX, fullW, card.Footer, 8.9, 100, 116, 139, 5.2)
		}
		p.Ln(2.5)
	}

	if doc.Overview != nil {
		renderCard(*doc.Overview)
	}
	for _, part := range doc.Parts {
		pdfEnsureSpace(p, 24)
		p.Ln(3)
		y := p.GetY()
		p.SetFont("cn", "", 9.0)
		p.SetTextColor(37, 99, 235)
		labelW := p.GetStringWidth(part.Label) + 4.0
		p.SetXY(leftX, y+1.0)
		p.CellFormat(labelW, 5.8, part.Label, "", 0, "L", false, 0, "")
		p.SetFont("cn", "", 13.0)
		p.SetTextColor(17, 24, 39)
		p.SetXY(leftX+labelW+1.5, y)
		p.CellFormat(fullW-labelW-1.5, 7.2, stripBoldMarkers(part.Title), "", 1, "L", false, 0, "")
		if part.Subtitle != "" {
			writeLines(leftX, fullW, part.Subtitle, 9.0, 100, 116, 139, 5.2)
		}
		p.SetDrawColor(226, 232, 240)
		p.SetLineWidth(0.35)
		p.Line(leftX, p.GetY()+1.2, leftX+fullW, p.GetY()+1.2)
		p.Ln(3.5)
		for _, card := range part.Cards {
			renderCard(card)
		}
	}
	return true
}

func truncatePDFText(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}
