package data_agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jung-kurt/gofpdf"
	"phytomni-server/common/document_format/external_format"
	"phytomni-server/common/document_format/xlsx"
)

type TableData struct {
	Title   string     `json:"title,omitempty"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

// UnmarshalJSON decodes mixed scalar (string, number, bool) and null cells
// into normalized [][]string rows aligned to len(Headers).
func (t *TableData) UnmarshalJSON(rawBytes []byte) error {
	trimmed := bytes.TrimSpace(rawBytes)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var payload struct {
		Title   string          `json:"title"`
		Headers []string        `json:"headers"`
		Rows    json.RawMessage `json:"rows"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return err
	}
	headers := payload.Headers
	if headers == nil {
		headers = []string{}
	}
	rows, err := decodeTableRows(payload.Rows, headers)
	if err != nil {
		return err
	}
	t.Title = payload.Title
	t.Headers = headers
	t.Rows = rows
	return nil
}

func decodeTableRows(raw json.RawMessage, headers []string) ([][]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return [][]string{}, nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var asArrays [][]interface{}
	arrayErr := dec.Decode(&asArrays)
	if arrayErr == nil {
		rows := make([][]string, 0, len(asArrays))
		for _, rawRow := range asArrays {
			row := make([]string, len(headers))
			for i := 0; i < len(headers) && i < len(rawRow); i++ {
				cell, err := stringifyTableCell(rawRow[i])
				if err != nil {
					return nil, err
				}
				row[i] = cell
			}
			rows = append(rows, row)
		}
		return rows, nil
	}

	decObj := json.NewDecoder(bytes.NewReader(trimmed))
	decObj.UseNumber()
	var asObjects []map[string]interface{}
	if err := decObj.Decode(&asObjects); err == nil {
		rows := make([][]string, 0, len(asObjects))
		for _, obj := range asObjects {
			row := make([]string, len(headers))
			for i, h := range headers {
				if obj != nil {
					if val, ok := obj[h]; ok {
						cell, err := stringifyTableCell(val)
						if err != nil {
							return nil, err
						}
						row[i] = cell
					}
				}
			}
			rows = append(rows, row)
		}
		return rows, nil
	}

	return nil, arrayErr
}

func stringifyTableCell(val interface{}) (string, error) {
	switch v := val.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	default:
		return "", fmt.Errorf("cannot unmarshal %T into table cell string", val)
	}
}

func normalizeTableRows(headers []string, rows [][]string) [][]string {
	colCount := len(headers)
	out := make([][]string, len(rows))
	for r, row := range rows {
		norm := make([]string, colCount)
		for c := 0; c < colCount && c < len(row); c++ {
			norm[c] = row[c]
		}
		out[r] = norm
	}
	return out
}

func tableExportTitle(data TableData) string {
	if title := strings.TrimSpace(data.Title); title != "" {
		return title
	}
	return "Data results"
}

func ExportToExcel(data TableData) ([]byte, error) {
	return xlsx.ExportTable(xlsx.TableInput{
		Headers: data.Headers,
		Rows:    normalizeTableRows(data.Headers, data.Rows),
	})
}

func ExportToPdf(data TableData) ([]byte, error) {
	const (
		marginLeft   = 10.0
		marginTop    = 10.0
		marginRight  = 10.0
		marginBottom = 12.0
		tableWidth   = 190.0
		lineH        = 5.0
		padY         = 1.5
	)

	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(marginLeft, marginTop, marginRight)
	pdf.SetAutoPageBreak(false, marginBottom)
	pdf.AddPage()

	fontFamily := "Arial"
	isUTF8Font := false
	if registerDataAgentPDFFonts(pdf) {
		fontFamily = "msyh"
		isUTF8Font = true
	}
	prepareText := makePDFTextPreparer(pdf, isUTF8Font)

	pdf.SetFont(fontFamily, "B", 16)
	pdf.MultiCell(tableWidth, 8, prepareText(tableExportTitle(data)), "", "L", false)
	pdf.Ln(2)

	if len(data.Headers) == 0 {
		buf := new(bytes.Buffer)
		if err := pdf.Output(buf); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	colCount := len(data.Headers)
	colWidth := tableWidth / float64(colCount)
	padX := math.Min(1.5, colWidth*0.1)
	wrapWidth := math.Max(0.5, colWidth-2*padX)
	_, pageH := pdf.GetPageSize()
	maxY := pageH - marginBottom

	wrapCell := func(raw string) []string {
		text := prepareText(raw)
		paragraphs := strings.Split(text, "\n")
		lines := make([]string, 0, len(paragraphs))
		for _, p := range paragraphs {
			lines = append(lines, wrapPDFParagraph(pdf, p, wrapWidth)...)
		}
		if len(lines) == 0 {
			return []string{""}
		}
		return lines
	}

	pdf.SetFont(fontFamily, "B", 10)
	headerCols := make([][]string, colCount)
	for i, h := range data.Headers {
		headerCols[i] = wrapCell(h)
	}

	drawHeader := func() {
		pdf.SetFont(fontFamily, "B", 10)
		pdf.SetFillColor(200, 200, 200)
		renderPDFTableRow(pdf, headerCols, colWidth, padX, padY, lineH, marginLeft, marginTop, maxY, true, "C", nil)
	}
	drawHeader()

	normRows := normalizeTableRows(data.Headers, data.Rows)
	for _, row := range normRows {
		pdf.SetFont(fontFamily, "", 10)
		rowCols := make([][]string, colCount)
		for i := 0; i < colCount; i++ {
			rowCols[i] = wrapCell(row[i])
		}
		pdf.SetFillColor(255, 255, 255)
		renderPDFTableRow(pdf, rowCols, colWidth, padX, padY, lineH, marginLeft, marginTop, maxY, false, "L", func() {
			drawHeader()
			pdf.SetFont(fontFamily, "", 10)
			pdf.SetFillColor(255, 255, 255)
		})
	}

	buf := new(bytes.Buffer)
	if err := pdf.Output(buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func registerDataAgentPDFFonts(pdf *gofpdf.Fpdf) bool {
	fontBytes, err := external_format.CJKFontBytes()
	if err != nil {
		return false
	}
	pdf.AddUTF8FontFromBytes("msyh", "", bytes.Clone(fontBytes))
	pdf.AddUTF8FontFromBytes("msyh", "B", bytes.Clone(fontBytes))
	pdf.SetFont("msyh", "", 10)
	if pdf.Error() != nil {
		pdf.ClearError()
		return false
	}
	pdf.SetFont("msyh", "B", 10)
	if pdf.Error() != nil {
		pdf.ClearError()
		return false
	}
	return true
}

func makePDFTextPreparer(pdf *gofpdf.Fpdf, isUTF8Font bool) func(string) string {
	var translate func(string) string
	if !isUTF8Font {
		translate = pdf.UnicodeTranslatorFromDescriptor("")
	}
	return func(raw string) string {
		s := strings.ReplaceAll(raw, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		s = strings.ReplaceAll(s, "\t", "    ")
		if isUTF8Font {
			var b strings.Builder
			b.Grow(len(s))
			for len(s) > 0 {
				r, size := utf8.DecodeRuneInString(s)
				if r == utf8.RuneError && size == 1 {
					b.WriteRune(utf8.RuneError)
					s = s[1:]
					continue
				}
				if r > 0xFFFF {
					fmt.Fprintf(&b, `\u{%04X}`, r)
				} else {
					b.WriteRune(r)
				}
				s = s[size:]
			}
			return b.String()
		}
		return translate(s)
	}
}

func wrapPDFParagraph(pdf *gofpdf.Fpdf, text string, maxWidth float64) []string {
	if text == "" {
		return []string{""}
	}
	runes := []rune(text)
	var lines []string
	start := 0
	lastSpace := -1
	for i := 0; i < len(runes); i++ {
		if unicode.IsSpace(runes[i]) {
			lastSpace = i
		}
		cand := string(runes[start : i+1])
		if pdf.GetStringWidth(cand) > maxWidth && i > start {
			if lastSpace > start {
				lines = append(lines, string(runes[start:lastSpace]))
				start = lastSpace + 1
				i = start - 1
				lastSpace = -1
			} else {
				lines = append(lines, string(runes[start:i]))
				start = i
				i--
				lastSpace = -1
			}
		}
	}
	if start < len(runes) {
		lines = append(lines, string(runes[start:]))
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func renderPDFTableRow(
	pdf *gofpdf.Fpdf,
	cols [][]string,
	colWidth, padX, padY, lineH, marginLeft, marginTop, maxY float64,
	header bool,
	align string,
	redrawHeader func(),
) {
	maxLines := 1
	for _, lines := range cols {
		if len(lines) > maxLines {
			maxLines = len(lines)
		}
	}
	usableH := maxY - marginTop
	lineOffset := 0
	for lineOffset < maxLines {
		rem := maxLines - lineOffset
		avail := maxY - pdf.GetY()
		fit := int(math.Floor((avail - 2*padY) / lineH))
		needWholePage := lineOffset == 0 && float64(rem)*lineH+2*padY > avail && float64(rem)*lineH+2*padY <= usableH
		if fit < 1 || needWholePage {
			pdf.AddPage()
			if !header && redrawHeader != nil {
				redrawHeader()
			}
			avail = maxY - pdf.GetY()
			fit = int(math.Floor((avail - 2*padY) / lineH))
			if fit < 1 {
				fit = 1
			}
		}
		take := rem
		if take > fit {
			take = fit
		}
		sliceH := float64(take)*lineH + 2*padY
		startY := pdf.GetY()
		rectStyle := "D"
		if header {
			rectStyle = "FD"
		}
		for c, lines := range cols {
			cellX := marginLeft + float64(c)*colWidth
			pdf.Rect(cellX, startY, colWidth, sliceH, rectStyle)
			end := lineOffset + take
			if end > len(lines) {
				end = len(lines)
			}
			for li := lineOffset; li < end; li++ {
				y := startY + padY + float64(li-lineOffset)*lineH
				pdf.SetXY(cellX+padX, y)
				pdf.CellFormat(colWidth-2*padX, lineH, lines[li], "", 0, align, false, 0, "")
			}
		}
		pdf.SetXY(marginLeft, startY+sliceH)
		lineOffset += take
	}
}

func escapeMarkdownCell(cell string) string {
	cell = strings.ReplaceAll(cell, "\r\n", "\n")
	cell = strings.ReplaceAll(cell, "\r", "\n")
	cell = strings.ReplaceAll(cell, "|", `\|`)
	cell = strings.ReplaceAll(cell, "\n", "<br>")
	return cell
}

func ExportToMarkdown(data TableData) ([]byte, error) {
	var builder strings.Builder

	builder.WriteString("# " + tableExportTitle(data) + "\n")
	if len(data.Headers) == 0 {
		return []byte(builder.String()), nil
	}

	builder.WriteString("\n")
	escapedHeaders := make([]string, len(data.Headers))
	for i, h := range data.Headers {
		escapedHeaders[i] = escapeMarkdownCell(h)
	}
	builder.WriteString("| " + strings.Join(escapedHeaders, " | ") + " |\n")

	separator := make([]string, len(data.Headers))
	for i := range separator {
		separator[i] = "---"
	}
	builder.WriteString("|" + strings.Join(separator, "|") + "|\n")

	for _, row := range normalizeTableRows(data.Headers, data.Rows) {
		cells := make([]string, len(data.Headers))
		for i, cell := range row {
			cells[i] = escapeMarkdownCell(cell)
		}
		builder.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}

	return []byte(builder.String()), nil
}
