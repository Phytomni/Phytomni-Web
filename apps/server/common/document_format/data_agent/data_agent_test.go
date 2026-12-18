package data_agent

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestExportToMarkdownUsesTableTitle(t *testing.T) {
	got, err := ExportToMarkdown(TableData{
		Title:   "  Interacting proteins  ",
		Headers: []string{"gene"},
		Rows:    [][]string{{"g1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), "# Interacting proteins\n") {
		t.Errorf("titled markdown = %q", got)
	}

	fallback, err := ExportToMarkdown(TableData{
		Headers: []string{"gene"},
		Rows:    [][]string{{"g1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(fallback), "# Data results\n") {
		t.Errorf("fallback markdown = %q", fallback)
	}
}

func TestTableDataUnmarshalMixedScalarsNullAndRaggedRows(t *testing.T) {
	raw := `{
		"title": "Rice genes",
		"headers": ["Gene ID", "Gene ID", "Score", "Flag"],
		"rows": [
			["Os01g0101000", "LOC_Os01g01010", 12.4, true],
			["Os02g0202000", null, 0, false],
			["Os03g0303000"],
			["Os04g0404000", "LOC_Os04g04040", 1000000, true, "extra"]
		]
	}`
	var data TableData
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("Unmarshal mixed scalar/null rows failed: %v", err)
	}
	if data.Title != "Rice genes" || len(data.Headers) != 4 || len(data.Rows) != 4 {
		t.Fatalf("unexpected decoded TableData: %+v", data)
	}
	if want := []string{"Os01g0101000", "LOC_Os01g01010", "12.4", "true"}; !equalStringSlice(data.Rows[0], want) {
		t.Errorf("row[0] = %#v, want %#v", data.Rows[0], want)
	}
	if want := []string{"Os02g0202000", "", "0", "false"}; !equalStringSlice(data.Rows[1], want) {
		t.Errorf("row[1] = %#v, want %#v", data.Rows[1], want)
	}
	if want := []string{"Os03g0303000", "", "", ""}; !equalStringSlice(data.Rows[2], want) {
		t.Errorf("row[2] = %#v, want %#v", data.Rows[2], want)
	}
	if want := []string{"Os04g0404000", "LOC_Os04g04040", "1000000", "true"}; !equalStringSlice(data.Rows[3], want) {
		t.Errorf("row[3] = %#v, want %#v", data.Rows[3], want)
	}
}

func TestExportToMarkdownEscapesPipesNewlinesAndPadsRows(t *testing.T) {
	got, err := ExportToMarkdown(TableData{
		Title:   "Dual IDs",
		Headers: []string{"Gene ID", "Gene ID", "Note | Detail"},
		Rows: [][]string{
			{"Os01g0101000", "LOC_Os01g01010", "line1\nline2\r\nline3 | pipe"},
			{"Os02g0202000"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	md := string(got)
	lines := strings.Split(strings.TrimSuffix(md, "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 markdown lines (title, blank, header, sep, 2 rows), got %d:\n%s", len(lines), md)
	}
	if lines[2] != `| Gene ID | Gene ID | Note \| Detail |` {
		t.Errorf("header line = %q", lines[2])
	}
	if lines[4] != `| Os01g0101000 | LOC_Os01g01010 | line1<br>line2<br>line3 \| pipe |` {
		t.Errorf("row 0 line = %q", lines[4])
	}
	if lines[5] != `| Os02g0202000 |  |  |` {
		t.Errorf("row 1 line = %q", lines[5])
	}

	emptyOut, err := ExportToMarkdown(TableData{Title: "Empty"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(emptyOut), "| |") {
		t.Errorf("empty headers emitted broken markdown table: %q", string(emptyOut))
	}
}

func TestExportToPdfEmptyHeadersMultilineWrappingAndCJK(t *testing.T) {
	t.Run("empty headers does not panic", func(t *testing.T) {
		for _, tc := range []TableData{
			{Title: "Empty table"},
			{Title: "Rows without headers", Headers: []string{}, Rows: [][]string{{"orphan"}}},
		} {
			out, err := ExportToPdf(tc)
			if err != nil {
				t.Fatalf("ExportToPdf empty headers failed: %v", err)
			}
			if !bytes.HasPrefix(out, []byte("%PDF")) {
				t.Fatalf("expected %%PDF output, got %q", out[:min(len(out), 16)])
			}
			if bytes.Contains(out, []byte("+Inf")) || bytes.Contains(out, []byte("NaN")) {
				t.Fatalf("PDF contains non-finite coordinates")
			}
		}
	})

	t.Run("multiline cells duplicate headers ragged rows and CJK text", func(t *testing.T) {
		out, err := ExportToPdf(TableData{
			Title:   "水稻双编号导出",
			Headers: []string{"基因编号", "基因编号", "功能描述"},
			Rows: [][]string{
				{"Os01g0101000", "LOC_Os01g01010", "第一行说明\n第二行说明\n第三行较长描述用于测试自动换行和单元格高度"},
				{"Os02g0202000"},
			},
		})
		if err != nil {
			t.Fatalf("ExportToPdf failed: %v", err)
		}
		if !bytes.HasPrefix(out, []byte("%PDF")) {
			t.Fatalf("expected %%PDF output")
		}
		text := extractDataAgentPDFText(t, out)
		for _, want := range []string{
			"水稻双编号导出",
			"基因编号",
			"Os01g0101000",
			"LOC_Os01g01010",
			"第一行说明",
			"第二行说明",
			"第三行较长描述用于测试自动换行和单元格高度",
			"Os02g0202000",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("PDF text missing %q; extracted=%q", want, text)
			}
		}
	})

	t.Run("long table paginates across pages cleanly", func(t *testing.T) {
		rows := make([][]string, 80)
		for i := range rows {
			rows[i] = []string{"Os01g0101000", "LOC_Os01g01010", "Line A\nLine B"}
		}
		out, err := ExportToPdf(TableData{
			Title:   "Paginated Table",
			Headers: []string{"RAP-DB", "RGAP", "Notes"},
			Rows:    rows,
		})
		if err != nil {
			t.Fatalf("ExportToPdf paginated failed: %v", err)
		}
		if !bytes.HasPrefix(out, []byte("%PDF")) {
			t.Fatal("invalid PDF header")
		}
		pageCount := bytes.Count(out, []byte("/Type /Page\n")) + bytes.Count(out, []byte("/Type /Page "))
		if pageCount < 2 {
			t.Fatalf("expected multi-page PDF for 80 multiline rows, got %d pages", pageCount)
		}
		text := extractDataAgentPDFText(t, out)
		if !strings.Contains(text, "Line A") || !strings.Contains(text, "Line B") {
			t.Fatalf("paginated PDF missing row content")
		}
		if strings.Count(text, "RAP-DB") < 2 {
			t.Fatalf("expected repeated table header on continuation pages, got count=%d", strings.Count(text, "RAP-DB"))
		}
	})

	t.Run("supplementary and invalid UTF-8 runes remain safe", func(t *testing.T) {
		out, err := ExportToPdf(TableData{
			Title:   "Safe UTF-8",
			Headers: []string{"Gene", "Marker"},
			Rows:    [][]string{{"Os01g", "🧬" + string([]byte{0xff})}},
		})
		if err != nil || !bytes.HasPrefix(out, []byte("%PDF")) {
			t.Fatalf("ExportToPdf supplementary/invalid UTF-8 failed: err=%v len=%d", err, len(out))
		}
	})
}

func equalStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func extractDataAgentPDFText(t *testing.T, data []byte) string {
	t.Helper()
	utf8Objects := map[string]bool{}
	utf8Fonts := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?s)(\d+) 0 obj\s*(.*?)endobj`).FindAllSubmatch(data, -1) {
		if bytes.Contains(m[2], []byte("/Subtype /Type0")) {
			utf8Objects[string(m[1])] = true
		}
	}
	for _, m := range regexp.MustCompile(`/([^ /\s]+) (\d+) 0 R`).FindAllSubmatch(data, -1) {
		if utf8Objects[string(m[2])] {
			utf8Fonts[string(m[1])] = true
		}
	}

	header := regexp.MustCompile(`(?s)<<((?:[^<>]|<<[^<>]*>>)*)>>\r?\nstream\r?\n`)
	lengthRe := regexp.MustCompile(`/Length\s+([0-9]+)\b`)
	pattern := regexp.MustCompile(`(?s)/([^ /]+) ([0-9.]+) Tf|\(((?:\\.|[^\\)])*)\)\s*Tj`)

	var full strings.Builder
	body := data
	for len(body) > 0 {
		m := header.FindSubmatchIndex(body)
		if m == nil {
			break
		}
		dict := body[m[2]:m[3]]
		val := lengthRe.FindSubmatch(dict)
		if val == nil {
			body = body[m[1]:]
			continue
		}
		n, err := strconv.Atoi(string(val[1]))
		if err != nil || n > len(body)-m[1] {
			break
		}
		rawStream := body[m[1] : m[1]+n]
		body = body[m[1]+n:]
		if !bytes.Contains(dict, []byte("/FlateDecode")) {
			continue
		}
		r, err := zlib.NewReader(bytes.NewReader(rawStream))
		if err != nil {
			continue
		}
		stream, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(stream, []byte("Tj")) {
			continue
		}
		isUTF8 := false
		for _, tok := range pattern.FindAllStringSubmatch(string(stream), -1) {
			if tok[1] != "" {
				isUTF8 = utf8Fonts[tok[1]]
				continue
			}
			raw := []byte(tok[3])
			var unescaped []byte
			for i := 0; i < len(raw); i++ {
				if raw[i] == '\\' && i+1 < len(raw) {
					i++
					switch raw[i] {
					case 'n':
						unescaped = append(unescaped, '\n')
					case 'r':
						unescaped = append(unescaped, '\r')
					case 't':
						unescaped = append(unescaped, '\t')
					default:
						unescaped = append(unescaped, raw[i])
					}
				} else {
					unescaped = append(unescaped, raw[i])
				}
			}
			if isUTF8 {
				var codes []uint16
				for i := 0; i+1 < len(unescaped); i += 2 {
					codes = append(codes, uint16(unescaped[i])<<8|uint16(unescaped[i+1]))
				}
				full.WriteString(string(utf16.Decode(codes)))
			} else {
				full.Write(unescaped)
			}
		}
	}
	return full.String()
}
