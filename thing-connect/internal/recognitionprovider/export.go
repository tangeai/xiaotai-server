package recognitionprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-pdf/fpdf"

	r "thing-connect/internal/recognition"
)

func formatStamp(ms int64) string {
	hours := ms / 3600000
	mins := (ms / 60000) % 60
	secs := (ms / 1000) % 60
	rem := ms % 1000
	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, mins, secs, rem)
	}
	return fmt.Sprintf("%02d:%02d.%03d", mins, secs, rem)
}

func formatDurationReadable(ms int64) string {
	totalSec := (ms + 500) / 1000
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	if h > 0 {
		return fmt.Sprintf("%d小时%02d分%02d秒", h, m, s)
	}
	return fmt.Sprintf("%d分%02d秒", m, s)
}

// ExportDocument renders a meeting-notes recognition record into PDF, Markdown,
// or Plain Text.
func (c *Client) ExportDocument(ctx context.Context, format string, task r.Task, segments []r.TranscriptSegment) (r.ExportDocument, error) {
	shortID := task.PublicID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	if shortID == "" {
		shortID = task.ID
	}
	dateStr := task.CreatedAt.UTC().Format("20060102-150405")
	baseName := fmt.Sprintf("AI会议纪要-%s-%s", dateStr, shortID)

	switch strings.ToLower(format) {
	case "pdf":
		data, err := c.exportPDF(ctx, task, segments)
		if err != nil {
			return r.ExportDocument{}, err
		}
		return r.ExportDocument{
			Filename:    baseName + ".pdf",
			ContentType: "application/pdf",
			Data:        data,
		}, nil
	case "md":
		data := renderMarkdown(task, segments)
		return r.ExportDocument{
			Filename:    baseName + ".md",
			ContentType: "text/markdown; charset=utf-8",
			Data:        []byte(data),
		}, nil
	case "txt":
		data := renderPlainText(task, segments)
		return r.ExportDocument{
			Filename:    baseName + ".txt",
			ContentType: "text/plain; charset=utf-8",
			Data:        []byte(data),
		}, nil
	default:
		return r.ExportDocument{}, r.ErrInvalid
	}
}

func primarySummaryStage(task r.Task) *r.SummaryStage {
	if len(task.Results) == 0 {
		return nil
	}
	return task.Results[0].SummaryStage
}

func (c *Client) exportPDF(ctx context.Context, task r.Task, segments []r.TranscriptSegment) (out []byte, err error) {
	if len(c.Font) == 0 {
		slog.WarnContext(ctx, "recognition pdf export failed: font unavailable", "public_id", task.PublicID)
		return nil, fmt.Errorf("%w: 未配置中文字体 RECOGNITION_FONT_TTF", r.ErrUnavailable)
	}
	defer func() {
		if rec := recover(); rec != nil {
			slog.WarnContext(ctx, "recognition pdf export panicked", "public_id", task.PublicID, "font_bytes", len(c.Font), "panic", fmt.Sprint(rec))
			out = nil
			err = errors.New("PDF 导出失败")
		}
	}()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("cn", "", c.Font)
	if p.Error() != nil {
		slog.WarnContext(ctx, "recognition pdf export font load failed", "public_id", task.PublicID, "font_bytes", len(c.Font), "err", p.Error())
		return nil, fmt.Errorf("%w: %w", r.ErrUnavailable, p.Error())
	}
	p.SetMargins(18, 18, 18)
	p.SetAutoPageBreak(true, 20)
	headerID := task.PublicID
	if len(headerID) > 12 {
		headerID = headerID[:12]
	}
	p.SetHeaderFunc(func() {
		p.SetFont("cn", "", 14)
		p.SetTextColor(20, 57, 97)
		p.CellFormat(174, 10, "AI 会议纪要    "+headerID, "B", 1, "L", false, 0, "")
		p.Ln(4)
	})
	p.SetFooterFunc(func() {
		p.SetY(-15)
		p.SetFont("cn", "", 8.5)
		p.SetTextColor(120, 132, 144)
		p.CellFormat(120, 6, "内容由人工智能（AI）生成，仅供参考", "", 0, "L", false, 0, "")
		p.CellFormat(54, 6, fmt.Sprintf("第 %d 页", p.PageNo()), "", 0, "R", false, 0, "")
	})
	p.AddPage()

	p.SetFont("cn", "", 10)
	p.SetTextColor(80, 92, 104)
	meta := fmt.Sprintf("设备：%s    时间：%s UTC    时长：%s", task.DeviceID, task.CreatedAt.UTC().Format("2006-01-02 15:04:05"), formatDurationReadable(task.DurationMS))
	p.CellFormat(174, 6, meta, "", 1, "L", false, 0, "")
	p.Ln(2)

	richDocRendered := false
	if ss := primarySummaryStage(task); ss != nil && ss.Status != "" && ss.Status != "skipped" {
		richDocRendered = renderSummaryPDF(p, ss)
	}

	if !richDocRendered {
		labels := map[int]int{}
		for _, l := range segments {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			if p.GetY() > 258 {
				p.AddPage()
			}
			name := speakerLabel(l.SpeakerID, labels)
			p.SetFont("cn", "", 10)
			p.SetTextColor(27, 93, 128)
			p.CellFormat(174, 7, formatStamp(l.StartMS)+" - "+formatStamp(l.EndMS)+"     "+name, "", 1, "L", false, 0, "")
			p.SetFont("cn", "", 11)
			p.SetTextColor(32, 42, 52)
			for _, para := range strings.Split(l.Content, "\n") {
				chars := []rune(para)
				for len(chars) > 0 {
					end := min(len(chars), 38)
					p.CellFormat(174, 6, string(chars[:end]), "", 1, "L", false, 0, "")
					chars = chars[end:]
				}
			}
			p.Ln(3)
		}
	}
	var buf bytes.Buffer
	if err = p.Output(&buf); err != nil {
		slog.WarnContext(ctx, "recognition pdf export render failed", "public_id", task.PublicID, "err", err)
		return nil, err
	}
	return buf.Bytes(), nil
}

func stripBoldMarkers(s string) string {
	return strings.ReplaceAll(s, "**", "")
}

func pdfWrapLines(p *fpdf.Fpdf, text string, maxWidth float64) []string {
	if maxWidth <= 10 {
		maxWidth = 10
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var line []rune
		for _, ch := range para {
			candidate := string(append(line, ch))
			if len(line) > 0 && p.GetStringWidth(candidate) > maxWidth {
				out = append(out, string(line))
				line = []rune{ch}
			} else {
				line = append(line, ch)
			}
		}
		if len(line) > 0 {
			out = append(out, string(line))
		}
	}
	return out
}

func pdfFitText(p *fpdf.Fpdf, text string, maxWidth float64) string {
	if maxWidth <= 6 || p.GetStringWidth(text) <= maxWidth {
		return text
	}
	ellipsisW := p.GetStringWidth("…")
	runes := []rune(text)
	for len(runes) > 1 && p.GetStringWidth(string(runes))+ellipsisW > maxWidth {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func pdfEnsureSpace(p *fpdf.Fpdf, needed float64) {
	if p.GetY()+needed > 272 {
		p.AddPage()
	}
}

func pickRowCol(row map[string]string, f r.Field, idx int, preferred ...string) string {
	for _, k := range preferred {
		if v := stripBoldMarkers(strings.TrimSpace(row[k])); v != "" {
			return v
		}
	}
	if idx < len(f.Columns) {
		return stripBoldMarkers(strings.TrimSpace(row[f.Columns[idx].Key]))
	}
	return ""
}

func drawPDFTagPills(p *fpdf.Fpdf, pills []string) {
	if len(pills) == 0 {
		return
	}
	p.SetFont("cn", "", 9)
	const (
		leftX  = 18.0
		rightX = 192.0
		pillH  = 7.2
		gapX   = 3.0
		gapY   = 2.6
	)
	pdfEnsureSpace(p, pillH+4)
	x := leftX
	y := p.GetY()
	for _, label := range pills {
		w := p.GetStringWidth(label) + 7.5
		if w > rightX-leftX {
			w = rightX - leftX
		}
		if x > leftX && x+w > rightX {
			x = leftX
			y += pillH + gapY
			if y+pillH > 272 {
				p.AddPage()
				y = p.GetY()
			}
		}
		p.SetFillColor(244, 247, 249)
		p.SetDrawColor(218, 228, 236)
		p.SetLineWidth(0.25)
		p.RoundedRect(x, y, w, pillH, 3.2, "1234", "FD")
		p.SetTextColor(32, 46, 58)
		p.SetXY(x, y+0.6)
		p.CellFormat(w, pillH-1.2, pdfFitText(p, label, w-4), "", 0, "C", false, 0, "")
		x += w + gapX
	}
	p.SetXY(leftX, y+pillH+3.5)
}

func drawPDFTimeline(p *fpdf.Fpdf, title string, f r.Field, rows []map[string]string) {
	if len(rows) == 0 {
		return
	}
	pdfEnsureSpace(p, 24)
	p.Ln(2)
	p.SetFont("cn", "", 12)
	p.SetTextColor(20, 30, 38)
	p.CellFormat(174, 7.5, title, "", 1, "L", false, 0, "")
	p.Ln(1)

	const (
		leftX    = 18.0
		railX    = 23.0
		contentX = 31.0
		contentW = 161.0
	)
	for i, row := range rows {
		stage := pickRowCol(row, f, 0, "stage", "step", "phase")
		nodeTitle := pickRowCol(row, f, 1, "title", "node", "name")
		badge := ""
		detail := ""
		if len(f.Columns) >= 4 {
			badge = pickRowCol(row, f, 2, "badge", "status", "tag")
			detail = pickRowCol(row, f, 3, "detail", "desc", "description")
		} else {
			detail = pickRowCol(row, f, 2, "detail", "desc", "description")
		}
		p.SetFont("cn", "", 9.5)
		detailLines := pdfWrapLines(p, detail, contentW)
		itemH := 6.5 + float64(len(detailLines))*5.2 + 4.5
		if stage != "" {
			itemH += 4.8
		}
		pdfEnsureSpace(p, itemH)
		startY := p.GetY()

		// Vertical connecting line to next node.
		if i < len(rows)-1 {
			p.SetDrawColor(216, 225, 232)
			p.SetLineWidth(0.6)
			p.Line(railX, startY+4.5, railX, startY+itemH)
		}
		// Colored hollow dot.
		if i < 2 || i == len(rows)-1 {
			p.SetFillColor(212, 99, 76)
		} else {
			p.SetFillColor(58, 137, 201)
		}
		p.Circle(railX, startY+3.0, 2.0, "F")
		p.SetFillColor(255, 255, 255)
		p.Circle(railX, startY+3.0, 1.0, "F")

		curY := startY
		if stage != "" {
			p.SetFont("cn", "", 8.5)
			p.SetTextColor(116, 131, 145)
			p.SetXY(contentX, curY)
			p.CellFormat(contentW, 4.6, stage, "", 1, "L", false, 0, "")
			curY += 4.8
		}
		p.SetFont("cn", "", 11)
		p.SetTextColor(20, 30, 38)
		p.SetXY(contentX, curY)
		maxTitleW := contentW
		if badge != "" {
			maxTitleW = contentW - 28
		}
		fittedTitle := pdfFitText(p, nodeTitle, maxTitleW)
		titleW := p.GetStringWidth(fittedTitle) + 2
		if titleW > maxTitleW {
			titleW = maxTitleW
		}
		p.CellFormat(titleW, 6.2, fittedTitle, "", 0, "L", false, 0, "")
		if badge != "" {
			p.SetFont("cn", "", 8)
			bw := p.GetStringWidth(badge) + 5.5
			bx := contentX + titleW + 2.5
			if bx+bw <= leftX+174 {
				p.SetFillColor(253, 238, 233)
				p.RoundedRect(bx, curY+0.6, bw, 5.0, 1.6, "1234", "F")
				p.SetTextColor(185, 70, 48)
				p.SetXY(bx, curY+0.6)
				p.CellFormat(bw, 5.0, badge, "", 0, "C", false, 0, "")
			}
		}
		curY += 6.6
		p.SetFont("cn", "", 9.5)
		p.SetTextColor(74, 88, 102)
		for _, ln := range detailLines {
			p.SetXY(contentX, curY)
			p.CellFormat(contentW, 5.2, ln, "", 1, "L", false, 0, "")
			curY += 5.2
		}
		p.SetXY(leftX, startY+itemH)
	}
	p.Ln(1.5)
}

func drawPDFFlow(p *fpdf.Fpdf, title string, f r.Field, rows []map[string]string) {
	if len(rows) == 0 {
		return
	}
	pdfEnsureSpace(p, 28)
	p.Ln(2)
	p.SetFont("cn", "", 12)
	p.SetTextColor(20, 30, 38)
	p.CellFormat(174, 7.5, title, "", 1, "L", false, 0, "")
	p.Ln(1.5)

	const (
		leftX  = 18.0
		rightX = 192.0
		boxH   = 15.0
		rowGap = 4.0
	)
	x := leftX
	y := p.GetY()
	for i, row := range rows {
		node := pickRowCol(row, f, 0, "node", "title", "step")
		if node == "" {
			continue
		}
		sub := pickRowCol(row, f, 1, "sub", "detail", "desc")
		arrow := pickRowCol(row, f, 2, "arrow", "relation", "next")

		p.SetFont("cn", "", 9.5)
		nw := p.GetStringWidth(node) + 8
		if sub != "" {
			p.SetFont("cn", "", 8)
			if sw := p.GetStringWidth(sub) + 8; sw > nw {
				nw = sw
			}
		}
		if nw < 30 {
			nw = 30
		}
		if nw > 64 {
			nw = 64
		}
		arrowW := 0.0
		if i < len(rows)-1 {
			arrowW = 10.0
			if arrow != "" {
				p.SetFont("cn", "", 7.5)
				if aw := p.GetStringWidth(arrow) + 5; aw > arrowW {
					arrowW = aw
				}
			}
		}
		if x > leftX && x+nw > rightX {
			x = leftX
			y += boxH + rowGap
			if y+boxH > 272 {
				p.AddPage()
				y = p.GetY()
			}
		}
		switch {
		case i == 0:
			p.SetFillColor(240, 250, 247)
			p.SetDrawColor(59, 140, 124)
		case i == len(rows)-1:
			p.SetFillColor(255, 244, 241)
			p.SetDrawColor(212, 99, 76)
		default:
			p.SetFillColor(255, 255, 255)
			p.SetDrawColor(203, 215, 226)
		}
		p.SetLineWidth(0.35)
		p.RoundedRect(x, y, nw, boxH, 2.5, "1234", "FD")
		p.SetFont("cn", "", 9.5)
		p.SetTextColor(20, 30, 38)
		if sub == "" {
			p.SetXY(x, y+4.2)
			p.CellFormat(nw, 6, pdfFitText(p, node, nw-4), "", 0, "C", false, 0, "")
		} else {
			p.SetXY(x, y+2.0)
			p.CellFormat(nw, 5.5, pdfFitText(p, node, nw-4), "", 0, "C", false, 0, "")
			p.SetFont("cn", "", 7.8)
			p.SetTextColor(104, 119, 133)
			p.SetXY(x, y+8.0)
			p.CellFormat(nw, 5.0, pdfFitText(p, sub, nw-4), "", 0, "C", false, 0, "")
		}
		x += nw

		if i < len(rows)-1 && x+arrowW <= rightX {
			midY := y + boxH/2
			if arrow != "" {
				p.SetFont("cn", "", 7.5)
				p.SetTextColor(90, 107, 122)
				p.SetXY(x, midY-5.2)
				p.CellFormat(arrowW, 4.2, arrow, "", 0, "C", false, 0, "")
			}
			p.SetDrawColor(145, 160, 175)
			p.SetLineWidth(0.35)
			p.Line(x+1.5, midY, x+arrowW-2.0, midY)
			p.Line(x+arrowW-3.5, midY-1.3, x+arrowW-1.8, midY)
			p.Line(x+arrowW-3.5, midY+1.3, x+arrowW-1.8, midY)
			x += arrowW
		} else if i < len(rows)-1 {
			x += 3
		}
	}
	p.SetXY(leftX, y+boxH+4)
}

func drawPDFMeasureCards(p *fpdf.Fpdf, title string, f r.Field, rows []map[string]string, listItems []string) {
	type cardItem struct {
		title  string
		detail string
		owner  string
	}
	var cards []cardItem
	if len(listItems) > 0 {
		cards = make([]cardItem, 0, len(listItems))
		for _, item := range listItems {
			cards = append(cards, cardItem{detail: stripBoldMarkers(strings.TrimSpace(item))})
		}
	} else {
		cards = make([]cardItem, 0, len(rows))
		for _, row := range rows {
			cards = append(cards, cardItem{
				title:  pickRowCol(row, f, 0, "title", "task", "name"),
				detail: pickRowCol(row, f, 1, "detail", "desc", "description"),
				owner:  pickRowCol(row, f, 2, "owner", "status", "due"),
			})
		}
	}
	if len(cards) == 0 {
		return
	}
	pdfEnsureSpace(p, 24)
	p.Ln(2)
	p.SetFont("cn", "", 12)
	p.SetTextColor(20, 30, 38)
	p.CellFormat(174, 7.5, title, "", 1, "L", false, 0, "")
	p.Ln(1)

	const (
		leftX  = 18.0
		cardW  = 174.0
		badgeW = 9.0
		bodyX  = 34.0
		bodyW  = 153.0
	)
	for i, card := range cards {
		cardTitle, detail, owner := card.title, card.detail, card.owner
		p.SetFont("cn", "", 9.5)
		detailLines := pdfWrapLines(p, detail, bodyW)
		cardH := 7.0 + float64(len(detailLines))*5.2 + 5.0
		if cardTitle != "" {
			cardH += 6.2
		}
		if cardH < 17 {
			cardH = 17
		}
		pdfEnsureSpace(p, cardH+3)
		y := p.GetY()

		// Outer card box.
		p.SetFillColor(250, 251, 252)
		p.SetDrawColor(227, 234, 240)
		p.SetLineWidth(0.3)
		p.RoundedRect(leftX, y, cardW, cardH, 3.0, "1234", "FD")

		// Left numbered badge.
		p.SetFillColor(253, 238, 233)
		p.RoundedRect(leftX+3.5, y+3.8, badgeW, badgeW, 2.2, "1234", "F")
		p.SetFont("cn", "", 10.5)
		p.SetTextColor(194, 79, 56)
		p.SetXY(leftX+3.5, y+4.8)
		p.CellFormat(badgeW, 7.0, fmt.Sprintf("%d", i+1), "", 0, "C", false, 0, "")

		curY := y + 3.5
		if cardTitle != "" {
			p.SetFont("cn", "", 11)
			p.SetTextColor(20, 30, 38)
			p.SetXY(bodyX, curY)
			titleMaxW := bodyW
			if owner != "" {
				titleMaxW = bodyW - 30
			}
			p.CellFormat(titleMaxW, 6.2, pdfFitText(p, cardTitle, titleMaxW), "", 0, "L", false, 0, "")
			if owner != "" {
				p.SetFont("cn", "", 8)
				fittedOwner := pdfFitText(p, owner, 24)
				ow := p.GetStringWidth(fittedOwner) + 5.5
				ox := leftX + cardW - 4.0 - ow
				p.SetFillColor(238, 244, 250)
				p.RoundedRect(ox, curY+0.6, ow, 5.0, 1.6, "1234", "F")
				p.SetTextColor(39, 100, 158)
				p.SetXY(ox, curY+0.6)
				p.CellFormat(ow, 5.0, fittedOwner, "", 0, "C", false, 0, "")
			}
			curY += 6.6
		}
		p.SetFont("cn", "", 9.5)
		p.SetTextColor(74, 88, 102)
		for _, ln := range detailLines {
			p.SetXY(bodyX, curY)
			p.CellFormat(bodyW, 5.2, ln, "", 1, "L", false, 0, "")
			curY += 5.2
		}
		p.SetXY(leftX, y+cardH+3.0)
	}
}

func renderSummaryPDF(p *fpdf.Fpdf, ss *r.SummaryStage) bool {
	if ss.OutputSchema == nil {
		return false
	}
	spec := *ss.OutputSchema
	if spec.IsRichDoc() && ss.Status == "succeeded" {
		if renderRichDocPDF(p, ss.StructuredResult) {
			return true
		}
	}
	isRich := false
	for _, f := range spec.Fields {
		if f.Display != "" {
			isRich = true
			break
		}
	}
	write := func(txt string, heading bool) {
		if heading {
			pdfEnsureSpace(p, 16)
			p.Ln(2)
			p.SetFont("cn", "", 12)
			p.SetTextColor(27, 93, 128)
		} else {
			p.SetFont("cn", "", 10)
			p.SetTextColor(32, 42, 52)
		}
		for _, ln := range pdfWrapLines(p, txt, 174) {
			pdfEnsureSpace(p, 7)
			p.CellFormat(174, 6, ln, "", 1, "L", false, 0, "")
		}
	}

	if isRich {
		// Editorial eyebrow bar.
		eyebrowY := p.GetY() + 2
		p.SetFillColor(201, 89, 66)
		p.Rect(18, eyebrowY+2.2, 7.5, 0.9, "F")
		p.SetFont("cn", "", 9)
		p.SetTextColor(201, 89, 66)
		p.SetXY(27.5, eyebrowY)
		p.CellFormat(160, 5.5, spec.Title, "", 1, "L", false, 0, "")
		p.SetX(18)
	} else {
		write(spec.Title, true)
	}

	var result map[string]json.RawMessage
	if ss.Status == "succeeded" && json.Unmarshal(ss.StructuredResult, &result) == nil {
		for _, f := range spec.Fields {
			raw := result[f.Key]
			switch f.Type {
			case "text":
				var txt string
				_ = json.Unmarshal(raw, &txt)
				txt = stripBoldMarkers(strings.TrimSpace(txt))
				if txt == "" {
					if f.Display == "headline" || f.Display == "lead" || f.Display == "callout" {
						continue
					}
					txt = "—"
				}
				switch f.Display {
				case "headline":
					p.SetFont("cn", "", 15)
					lines := pdfWrapLines(p, txt, 174)
					pdfEnsureSpace(p, float64(len(lines))*8+4)
					p.Ln(1)
					p.SetTextColor(20, 30, 38)
					for _, ln := range lines {
						p.CellFormat(174, 8.0, ln, "", 1, "L", false, 0, "")
					}
					p.Ln(1)
				case "lead":
					p.SetFont("cn", "", 10)
					p.SetTextColor(58, 70, 82)
					for _, ln := range pdfWrapLines(p, txt, 174) {
						pdfEnsureSpace(p, 7)
						p.CellFormat(174, 6.2, ln, "", 1, "L", false, 0, "")
					}
					p.Ln(2)
				case "callout":
					p.SetFont("cn", "", 9.5)
					lines := pdfWrapLines(p, txt, 162)
					boxH := 10.5 + float64(len(lines))*5.6 + 3.5
					pdfEnsureSpace(p, boxH+4)
					p.Ln(2)
					startY := p.GetY()
					p.SetFillColor(237, 245, 252)
					p.RoundedRect(18, startY, 174, boxH, 2.5, "1234", "F")
					p.SetFillColor(58, 137, 201)
					p.Rect(18, startY, 2.4, boxH, "F")
					p.SetTextColor(31, 100, 163)
					p.SetFont("cn", "", 10.5)
					p.SetXY(24, startY+2.5)
					p.CellFormat(164, 6.5, f.Label, "", 1, "L", false, 0, "")
					p.SetFont("cn", "", 9.5)
					p.SetTextColor(38, 55, 71)
					curY := startY + 9.5
					for _, ln := range lines {
						p.SetXY(24, curY)
						p.CellFormat(164, 5.6, ln, "", 1, "L", false, 0, "")
						curY += 5.6
					}
					p.SetXY(18, startY+boxH+3)
				default:
					write(f.Label, true)
					write(txt, false)
				}
			case "list":
				var list []string
				_ = json.Unmarshal(raw, &list)
				switch f.Display {
				case "tags":
					var clean []string
					for _, txt := range list {
						if t := stripBoldMarkers(strings.TrimSpace(txt)); t != "" {
							clean = append(clean, t)
						}
					}
					drawPDFTagPills(p, clean)
				case "cards":
					drawPDFMeasureCards(p, f.Label, f, nil, list)
				default:
					write(f.Label, true)
					if len(list) == 0 {
						write("—", false)
					}
					for i, txt := range list {
						write(fmt.Sprintf("%d. %s", i+1, stripBoldMarkers(txt)), false)
					}
				}
			case "table":
				var rows []map[string]string
				_ = json.Unmarshal(raw, &rows)
				switch f.Display {
				case "tags":
					var tags []string
					for _, row := range rows {
						k := pickRowCol(row, f, 0, "label", "key", "name")
						v := pickRowCol(row, f, 1, "value", "content", "val")
						if k != "" && v != "" {
							tags = append(tags, k+"："+v)
						} else if v != "" {
							tags = append(tags, v)
						}
					}
					drawPDFTagPills(p, tags)
				case "timeline":
					drawPDFTimeline(p, f.Label, f, rows)
				case "flow":
					drawPDFFlow(p, f.Label, f, rows)
				case "cards":
					drawPDFMeasureCards(p, f.Label, f, rows, nil)
				default:
					write(f.Label, true)
					if len(rows) == 0 {
						write("—", false)
					}
					for i, row := range rows {
						var parts []string
						for _, col := range f.Columns {
							txt := stripBoldMarkers(strings.TrimSpace(row[col.Key]))
							if txt == "" {
								txt = "—"
							}
							parts = append(parts, col.Label+" "+txt)
						}
						if len(parts) > 0 {
							write(fmt.Sprintf("%d. %s", i+1, strings.Join(parts, "   ")), false)
						}
					}
				}
			}
		}
	} else {
		note := map[string]string{
			"queued":     "等待生成",
			"processing": "正在生成",
			"failed":     "总结生成失败",
			"unknown":    "总结状态待确认",
		}[ss.Status]
		if note == "" {
			note = "暂无总结"
		}
		labels := make([]string, 0, len(spec.Fields))
		for _, f := range spec.Fields {
			labels = append(labels, f.Label)
		}
		write(note+"，预期内容为"+strings.Join(labels, "、")+"。", false)
	}
	write("逐字稿", true)
	p.Ln(3)
	return false
}

func renderMarkdown(task r.Task, segments []r.TranscriptSegment) string {
	var b strings.Builder
	b.WriteString("# AI 会议纪要\n\n")
	fmt.Fprintf(&b, "- 记录编号：`%s`\n", task.PublicID)
	fmt.Fprintf(&b, "- 设备编号：`%s`\n", task.DeviceID)
	fmt.Fprintf(&b, "- 录制时间：%s UTC\n", task.CreatedAt.UTC().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 音频时长：%s\n\n", formatDurationReadable(task.DurationMS))

	if ss := primarySummaryStage(task); ss != nil && ss.OutputSchema != nil && ss.Status != "skipped" {
		spec := *ss.OutputSchema
		if spec.IsRichDoc() {
			var doc r.RichDocument
			if ss.Status == "succeeded" && json.Unmarshal(ss.StructuredResult, &doc) == nil {
				renderRichDocMarkdown(&b, doc)
			} else {
				fmt.Fprintf(&b, "## %s\n\n（当前记录尚未生成结构化总结）\n\n", spec.Title)
			}
		} else {
			fmt.Fprintf(&b, "## %s\n\n", spec.Title)
			var result map[string]json.RawMessage
			if ss.Status == "succeeded" && json.Unmarshal(ss.StructuredResult, &result) == nil {
				for _, f := range spec.Fields {
					fmt.Fprintf(&b, "### %s\n\n", f.Label)
					raw := result[f.Key]
					switch f.Type {
					case "text":
						var txt string
						_ = json.Unmarshal(raw, &txt)
						if strings.TrimSpace(txt) == "" {
							txt = "—"
						}
						b.WriteString(txt + "\n\n")
					case "list":
						var list []string
						_ = json.Unmarshal(raw, &list)
						if len(list) == 0 {
							b.WriteString("—\n\n")
						} else {
							for _, item := range list {
								fmt.Fprintf(&b, "- %s\n", item)
							}
							b.WriteString("\n")
						}
					case "table":
						var rows []map[string]string
						_ = json.Unmarshal(raw, &rows)
						if len(rows) == 0 {
							b.WriteString("—\n\n")
						} else {
							b.WriteString("|")
							for _, col := range f.Columns {
								fmt.Fprintf(&b, " %s |", escapeMDCell(col.Label))
							}
							b.WriteString("\n|")
							for range f.Columns {
								b.WriteString(" --- |")
							}
							b.WriteString("\n")
							for _, row := range rows {
								b.WriteString("|")
								for _, col := range f.Columns {
									val := row[col.Key]
									if val == "" {
										val = "—"
									}
									fmt.Fprintf(&b, " %s |", escapeMDCell(val))
								}
								b.WriteString("\n")
							}
							b.WriteString("\n")
						}
					}
				}
			} else {
				b.WriteString("（当前记录尚未生成结构化总结）\n\n")
			}
		}
	}

	b.WriteString("## 原始逐字稿\n\n")
	if len(segments) == 0 {
		b.WriteString("（暂无逐字稿内容）\n")
		return b.String()
	}
	labels := map[int]int{}
	for _, seg := range segments {
		name := speakerLabel(seg.SpeakerID, labels)
		fmt.Fprintf(&b, "**[%s - %s] %s**\n%s\n\n", formatStamp(seg.StartMS), formatStamp(seg.EndMS), name, seg.Content)
	}
	return b.String()
}

func renderPlainText(task r.Task, segments []r.TranscriptSegment) string {
	var b strings.Builder
	b.WriteString("AI 会议纪要\n")
	b.WriteString("========================================\n")
	fmt.Fprintf(&b, "记录编号：%s\n", task.PublicID)
	fmt.Fprintf(&b, "设备编号：%s\n", task.DeviceID)
	fmt.Fprintf(&b, "录制时间：%s UTC\n", task.CreatedAt.UTC().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "音频时长：%s\n\n", formatDurationReadable(task.DurationMS))

	if ss := primarySummaryStage(task); ss != nil && ss.OutputSchema != nil && ss.Status != "skipped" {
		spec := *ss.OutputSchema
		fmt.Fprintf(&b, "【%s】\n", spec.Title)
		if spec.IsRichDoc() {
			var doc r.RichDocument
			if ss.Status == "succeeded" && json.Unmarshal(ss.StructuredResult, &doc) == nil {
				renderRichDocPlainText(&b, doc)
			} else {
				b.WriteString("（当前记录尚未生成结构化总结）\n")
			}
		} else {
			var result map[string]json.RawMessage
			if ss.Status == "succeeded" && json.Unmarshal(ss.StructuredResult, &result) == nil {
				for _, f := range spec.Fields {
					fmt.Fprintf(&b, "\n%s：\n", f.Label)
					raw := result[f.Key]
					switch f.Type {
					case "text":
						var txt string
						_ = json.Unmarshal(raw, &txt)
						txt = stripBoldMarkers(strings.TrimSpace(txt))
						if txt == "" {
							txt = "—"
						}
						b.WriteString(txt + "\n")
					case "list":
						var list []string
						_ = json.Unmarshal(raw, &list)
						if len(list) == 0 {
							b.WriteString("—\n")
						}
						for i, item := range list {
							fmt.Fprintf(&b, "%d. %s\n", i+1, stripBoldMarkers(item))
						}
					case "table":
						var rows []map[string]string
						_ = json.Unmarshal(raw, &rows)
						if len(rows) == 0 {
							b.WriteString("—\n")
						}
						for i, row := range rows {
							var parts []string
							for _, col := range f.Columns {
								val := stripBoldMarkers(row[col.Key])
								if val == "" {
									val = "—"
								}
								parts = append(parts, col.Label+"："+val)
							}
							fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(parts, " | "))
						}
					}
				}
			} else {
				b.WriteString("（当前记录尚未生成结构化总结）\n")
			}
		}
		b.WriteString("\n")
	}

	b.WriteString("【原始逐字稿】\n")
	if len(segments) == 0 {
		b.WriteString("（暂无逐字稿内容）\n")
		return b.String()
	}
	labels := map[int]int{}
	for _, seg := range segments {
		name := speakerLabel(seg.SpeakerID, labels)
		fmt.Fprintf(&b, "[%s - %s] %s：%s\n", formatStamp(seg.StartMS), formatStamp(seg.EndMS), name, seg.Content)
	}
	return b.String()
}

func speakerLabel(speaker *int, labels map[int]int) string {
	if speaker == nil {
		return "未区分"
	}
	n := *speaker
	if labels[n] == 0 {
		labels[n] = len(labels) + 1
	}
	return fmt.Sprintf("说话人 %d", labels[n])
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
