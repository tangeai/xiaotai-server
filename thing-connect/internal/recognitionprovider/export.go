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
		p.SetFont("cn", "", 9)
		p.CellFormat(174, 6, fmt.Sprintf("第 %d 页", p.PageNo()), "", 0, "C", false, 0, "")
	})
	p.AddPage()

	p.SetFont("cn", "", 10)
	p.SetTextColor(80, 92, 104)
	meta := fmt.Sprintf("设备：%s    时间：%s UTC    时长：%s", task.DeviceID, task.CreatedAt.UTC().Format("2006-01-02 15:04:05"), formatDurationReadable(task.DurationMS))
	p.CellFormat(174, 6, meta, "", 1, "L", false, 0, "")
	p.Ln(2)

	if ss := primarySummaryStage(task); ss != nil && ss.Status != "" && ss.Status != "skipped" {
		renderSummaryPDF(p, ss)
	}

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

func renderSummaryPDF(p *fpdf.Fpdf, ss *r.SummaryStage) {
	if ss.OutputSchema == nil {
		return
	}
	spec := *ss.OutputSchema
	write := func(txt string, heading bool) {
		if heading {
			if p.GetY() > 252 {
				p.AddPage()
			}
			p.Ln(2)
			p.SetFont("cn", "", 12)
			p.SetTextColor(27, 93, 128)
		} else {
			p.SetFont("cn", "", 10)
			p.SetTextColor(32, 42, 52)
		}
		for _, para := range strings.Split(txt, "\n") {
			chars := []rune(para)
			for len(chars) > 0 {
				n := min(len(chars), 36)
				p.CellFormat(174, 6, string(chars[:n]), "", 1, "L", false, 0, "")
				chars = chars[n:]
			}
		}
	}
	write(spec.Title, true)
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
					if f.Display == "headline" || f.Display == "lead" {
						continue
					}
					txt = "—"
				}
				switch f.Display {
				case "headline":
					if p.GetY() > 248 {
						p.AddPage()
					}
					p.Ln(2)
					p.SetFont("cn", "", 14)
					p.SetTextColor(20, 32, 46)
					for _, para := range strings.Split(txt, "\n") {
						chars := []rune(para)
						for len(chars) > 0 {
							n := min(len(chars), 26)
							p.CellFormat(174, 7.5, string(chars[:n]), "", 1, "L", false, 0, "")
							chars = chars[n:]
						}
					}
					p.Ln(1)
				case "lead":
					write(txt, false)
					p.Ln(1)
				case "callout":
					if p.GetY() > 240 {
						p.AddPage()
					}
					p.Ln(3)
					startY := p.GetY()
					p.SetFillColor(238, 245, 252)
					p.SetTextColor(24, 90, 148)
					p.SetFont("cn", "", 11)
					p.SetX(22)
					p.CellFormat(168, 7, f.Label, "", 1, "L", true, 0, "")
					p.SetFont("cn", "", 10)
					p.SetTextColor(32, 42, 52)
					for _, para := range strings.Split(txt, "\n") {
						chars := []rune(para)
						for len(chars) > 0 {
							n := min(len(chars), 34)
							p.SetX(22)
							p.CellFormat(168, 6, string(chars[:n]), "", 1, "L", true, 0, "")
							chars = chars[n:]
						}
					}
					endY := p.GetY()
					p.SetFillColor(56, 132, 204)
					p.Rect(18, startY, 2.5, endY-startY, "F")
					p.Ln(2)
				default:
					write(f.Label, true)
					write(txt, false)
				}
			case "list":
				var list []string
				_ = json.Unmarshal(raw, &list)
				if f.Display == "tags" && len(list) > 0 {
					var clean []string
					for _, txt := range list {
						if t := stripBoldMarkers(strings.TrimSpace(txt)); t != "" {
							clean = append(clean, t)
						}
					}
					if len(clean) > 0 {
						write(strings.Join(clean, "  ·  "), false)
					}
					continue
				}
				write(f.Label, true)
				if len(list) == 0 {
					write("—", false)
				}
				for i, txt := range list {
					write(fmt.Sprintf("%d. %s", i+1, stripBoldMarkers(txt)), false)
				}
			case "table":
				var rows []map[string]string
				_ = json.Unmarshal(raw, &rows)
				if f.Display == "tags" {
					var tags []string
					for _, row := range rows {
						if len(f.Columns) >= 2 {
							k := stripBoldMarkers(strings.TrimSpace(row[f.Columns[0].Key]))
							v := stripBoldMarkers(strings.TrimSpace(row[f.Columns[1].Key]))
							if k != "" && v != "" {
								tags = append(tags, k+"："+v)
							}
						}
					}
					if len(tags) > 0 {
						write(strings.Join(tags, "   |   "), false)
						p.Ln(1)
					}
					continue
				}
				if f.Display == "flow" && len(rows) == 0 {
					continue
				}
				write(f.Label, true)
				if len(rows) == 0 {
					write("—", false)
				}
				if f.Display == "flow" && len(rows) > 0 {
					var chain []string
					for _, row := range rows {
						node := stripBoldMarkers(strings.TrimSpace(row[f.Columns[0].Key]))
						if node == "" {
							continue
						}
						if len(f.Columns) >= 2 {
							if sub := stripBoldMarkers(strings.TrimSpace(row[f.Columns[1].Key])); sub != "" {
								node += "（" + sub + "）"
							}
						}
						if len(f.Columns) >= 3 {
							if arrow := stripBoldMarkers(strings.TrimSpace(row[f.Columns[2].Key])); arrow != "" {
								node += " —[" + arrow + "]→"
							}
						}
						chain = append(chain, node)
					}
					if len(chain) > 0 {
						write(strings.Join(chain, " "), false)
					}
					continue
				}
				for i, row := range rows {
					var parts []string
					for _, col := range f.Columns {
						txt := stripBoldMarkers(strings.TrimSpace(row[col.Key]))
						if txt == "" {
							if f.Display != "" {
								continue
							}
							txt = "—"
						}
						if f.Display != "" {
							parts = append(parts, txt)
						} else {
							parts = append(parts, col.Label+" "+txt)
						}
					}
					if len(parts) > 0 {
						write(fmt.Sprintf("%d. %s", i+1, strings.Join(parts, "   ")), false)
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
