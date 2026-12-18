package document_format

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"phytomni-server/common/citation"
)

const citedDownloadAnswer = `{"content":"# Plant report\n\nEvidence [1].","doc_list":[{"au":"Doe, JA","ti":"A plant study","so":"Plant Journal","vl":"12","bp":"45","ep":"49","py":"2024"}]}`

func TestDownloadsDoNotDependOnProcessWorkingDirectory(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(wd)
	})
	agent, err := NewAgent("ChatAgent")
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := agent.Download("Word", "cwd-independent fixture")
	if err != nil {
		t.Fatalf("Word from empty cwd: %v", err)
	}
	if !bytes.HasPrefix(content, []byte("PK")) {
		t.Fatal("Word from empty cwd is not a docx")
	}
}

func TestChatAgentDownloadsWordAndPDF(t *testing.T) {
	agent, err := NewAgent("ChatAgent")
	if err != nil {
		t.Fatal(err)
	}
	answer := "# Rice genomics\n\nA **short** fixture for download regression."
	for _, format := range []string{"Word", "PDF"} {
		content, filename, err := agent.Download(format, answer)
		if err != nil {
			t.Fatalf("%s download failed: %v", format, err)
		}
		if len(content) == 0 {
			t.Fatalf("%s download returned empty body", format)
		}
		if format == "Word" && !bytes.HasPrefix(content, []byte("PK")) {
			t.Fatalf("Word payload is not a zip/docx, filename=%s", filename)
		}
		if format == "PDF" && !bytes.HasPrefix(content, []byte("%PDF")) {
			t.Fatalf("PDF payload missing %%PDF header, filename=%s", filename)
		}
		if bytes.Contains(content, []byte("# Rice genomics")) {
			t.Fatalf("%s still contains raw markdown heading", format)
		}
		if format == "Word" {
			assertWordHeadingStyleID(t, content)
		}
		if format == "PDF" && !bytes.Contains(content, []byte("/Outlines")) {
			t.Fatal("ChatAgent PDF missing heading outline")
		}
	}
}

func TestKnowledgeAgentDownloadsWordAndPDFFromMarkdownAnswer(t *testing.T) {
	agent, err := NewAgentWithOptions("KnowledgeAgent", AgentOptions{FontDir: requiredAcademicFontDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	answer := "# Protein design\n\nA markdown report stored as the conversation answer."
	for _, format := range []string{"Word", "PDF"} {
		content, filename, err := agent.Download(format, answer)
		if err != nil {
			t.Fatalf("%s download failed on markdown answer: %v", format, err)
		}
		if len(content) == 0 {
			t.Fatalf("%s download returned empty body, filename=%s", format, filename)
		}
		if format == "Word" {
			assertAcademicWordHeadingStyleID(t, content)
		}
		if format == "PDF" && !bytes.Contains(content, []byte("/Outlines")) {
			t.Fatal("KnowledgeAgent PDF missing heading outline")
		}
	}
}

func TestKnowledgeAgentDownloadsWordAndPDFFromLegacyJSON(t *testing.T) {
	agent, err := NewAgentWithOptions("KnowledgeAgent", AgentOptions{FontDir: requiredAcademicFontDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	answer := `{"content":"Legacy JSON knowledge body","doc_list":[{"title":"Doc A"}]}`
	for _, format := range []string{"Word", "PDF"} {
		content, _, err := agent.Download(format, answer)
		if err != nil {
			t.Fatalf("%s download failed on JSON answer: %v", format, err)
		}
		if len(content) == 0 {
			t.Fatalf("%s download returned empty body", format)
		}
	}
}

func TestReviewAgentDownloadsWordAndPDFFromMarkdownAnswer(t *testing.T) {
	agent, err := NewAgentWithOptions("ReviewAgent", AgentOptions{FontDir: requiredAcademicFontDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"Word", "PDF"} {
		content, filename, err := agent.Download(format, "# Review\n\nMarkdown body.")
		if err != nil {
			t.Fatalf("%s download failed on markdown answer: %v", format, err)
		}
		if len(content) == 0 {
			t.Fatalf("%s download returned empty body, filename=%s", format, filename)
		}
		if format == "Word" {
			assertAcademicWordHeadingStyleID(t, content)
		}
		if format == "PDF" && !bytes.Contains(content, []byte("/Outlines")) {
			t.Fatal("ReviewAgent PDF missing heading outline")
		}
	}
}

func TestDeepGenomeAgentDownloadsPDFFromCitedAnswer(t *testing.T) {
	agent, err := NewAgentWithOptions("DeepGenomeAgent", AgentOptions{FontDir: requiredAcademicFontDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	answer := `{"content":"# Deep genome report\n\nA cited fixture.","doc_list":[{"title":"Source A"}]}`
	content, filename, err := agent.Download("PDF", answer)
	if err != nil {
		t.Fatalf("DeepGenome PDF download failed: %v", err)
	}
	if !bytes.HasPrefix(content, []byte("%PDF")) {
		t.Fatalf("DeepGenome PDF missing %%PDF header, filename=%s", filename)
	}
	if bytes.Contains(content, []byte("# Deep genome report")) {
		t.Fatal("DeepGenome PDF still contains raw markdown heading")
	}
	if !strings.HasPrefix(filename, "deepgenome_") || !strings.HasSuffix(filename, ".pdf") {
		t.Fatalf("DeepGenome PDF filename = %q, want deepgenome_*.pdf", filename)
	}
	if !bytes.Contains(content, []byte("/Outlines")) {
		t.Fatal("DeepGenome PDF missing heading outline")
	}
}

func TestCitedDownloadsUseCanonicalAcademicWriters(t *testing.T) {
	fontDir := requiredAcademicFontDir(t)
	for _, fixture := range []struct {
		name       string
		filePrefix string
	}{
		{name: "KnowledgeAgent", filePrefix: "knowledge_"},
		{name: "BriefGeneAgent", filePrefix: "review_"},
		{name: "ReviewAgent", filePrefix: "review_"},
		{name: "DeepGenomeAgent", filePrefix: "deepgenome_"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			withoutFonts, err := NewAgentWithOptions(fixture.name, AgentOptions{})
			if err != nil {
				t.Fatal(err)
			}
			markdown, filename, err := withoutFonts.Download("Markdown", citedDownloadAnswer)
			if err != nil {
				t.Fatalf("Markdown: %v", err)
			}
			assertDownloadFilename(t, filename, fixture.filePrefix, ".md")
			if !bytes.Contains(markdown, []byte(`*Plant Journal* **12**, 45–49 \(2024\).`)) {
				t.Fatalf("Markdown did not use canonical bibliography: %q", markdown)
			}

			word, filename, err := withoutFonts.Download("Word", citedDownloadAnswer)
			if err != nil {
				t.Fatalf("Word without PDF fonts: %v", err)
			}
			assertDownloadFilename(t, filename, fixture.filePrefix, ".docx")
			if !bytes.HasPrefix(word, []byte("PK")) {
				t.Fatal("Word payload is not a docx")
			}
			xmlBody := wordDocumentXML(t, word)
			if !strings.Contains(wordText(t, xmlBody), "Doe, J. A. A plant study. Plant Journal 12, 45–49 (2024).") {
				t.Fatalf("Word did not contain canonical bibliography: %s", wordText(t, xmlBody))
			}
			if !strings.Contains(wordPackagePart(t, word, "word/styles.xml"), "Times New Roman") {
				t.Fatal("Word did not use the academic font family")
			}
			assertWordReferenceEmphasis(t, xmlBody)

			data, filename, err := withoutFonts.Download("PDF", citedDownloadAnswer)
			assertCitedPDFDispatchDoesNotRequireCompleteFontSet(t, data, filename, err)

			withFonts, err := NewAgentWithOptions(fixture.name, AgentOptions{FontDir: fontDir})
			if err != nil {
				t.Fatal(err)
			}
			pdf, filename, err := withFonts.Download("PDF", citedDownloadAnswer)
			if err != nil {
				t.Fatalf("PDF with genuine fonts: %v", err)
			}
			assertDownloadFilename(t, filename, fixture.filePrefix, ".pdf")
			if !bytes.HasPrefix(pdf, []byte("%PDF")) || !bytes.Contains(pdf, []byte("/Outlines")) {
				t.Fatal("PDF payload is not a genuine outlined PDF")
			}
		})
	}
}

func TestFormatDownloadCitedPDFDoesNotRequireCompleteFontSet(t *testing.T) {
	sourceDir := requiredAcademicFontDir(t)
	dir := t.TempDir()
	copyDownloadTestFont(t, filepath.Join(sourceDir, "times.ttf"), filepath.Join(dir, "times.ttf"))
	copyDownloadTestFont(t, filepath.Join(sourceDir, "timesbd.ttf"), filepath.Join(dir, "timesbd.ttf"))
	copyDownloadTestFont(t, filepath.Join(sourceDir, "timesi.ttf"), filepath.Join(dir, "timesi.ttf"))

	agent, err := NewAgentWithOptions("KnowledgeAgent", AgentOptions{FontDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	data, filename, err := agent.Download("PDF", citedDownloadAnswer)
	assertCitedPDFDispatchDoesNotRequireCompleteFontSet(t, data, filename, err)
}

func TestFormatDownloadCitedPDFUsesLoadedTimesNewRomanFaces(t *testing.T) {
	agent, err := NewAgentWithOptions("KnowledgeAgent", AgentOptions{FontDir: requiredAcademicFontDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	data, filename, err := agent.Download("PDF", citedDownloadAnswer)
	if err != nil {
		t.Fatalf("PDF with genuine fonts: %v", err)
	}
	assertDownloadFilename(t, filename, "knowledge_", ".pdf")
	if !bytes.HasPrefix(data, []byte("%PDF")) || !bytes.Contains(data, []byte("/Outlines")) {
		t.Fatal("PDF payload is not a genuine outlined PDF")
	}
}

func TestCitedDownloadScientificScriptsSurviveIncompleteFonts(t *testing.T) {
	const answer = `{"content":"# Plant hormones\n\nGibberellin GA₂₀ GA₁ 10⁻⁶.","doc_list":[{"au":"Doe, JA","ti":"A plant study","py":"2024"}]}`
	for _, tc := range []struct {
		name string
		dir  string
	}{
		{name: "complete", dir: requiredAcademicFontDir(t)},
		{name: "missing_directory", dir: ""},
		{name: "empty_directory", dir: t.TempDir()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent, err := NewAgentWithOptions("ReviewAgent", AgentOptions{FontDir: tc.dir})
			if err != nil {
				t.Fatal(err)
			}
			for _, format := range []string{"PDF", "Word"} {
				data, filename, err := agent.Download(format, answer)
				if err != nil || len(data) == 0 {
					t.Fatalf("%s: data=%d err=%v", format, len(data), err)
				}
				switch format {
				case "PDF":
					assertDownloadFilename(t, filename, "review_", ".pdf")
					if !bytes.HasPrefix(data, []byte("%PDF")) {
						t.Fatal("PDF payload is not a PDF")
					}
				case "Word":
					assertDownloadFilename(t, filename, "review_", ".docx")
					if !bytes.HasPrefix(data, []byte("PK")) {
						t.Fatal("Word payload is not a DOCX archive")
					}
				}
			}
		})
	}
}

func TestCitedDownloadRejectsMalformedReferences(t *testing.T) {
	agent, err := NewAgent("ReviewAgent")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = agent.Download("Markdown", `{"content":"report","doc_list":{}}`)
	if !errors.Is(err, citation.ErrInvalidReferences) {
		t.Fatalf("malformed doc_list error = %v", err)
	}
}

func TestCitedPlainMarkdownDoesNotRewriteLiteralEscapes(t *testing.T) {
	agent, err := NewAgent("KnowledgeAgent")
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := agent.Download("Markdown", `literal \\n and \\"quote\\"`)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`literal \\n and \\"quote\\"`)) {
		t.Fatalf("plain Markdown literal escapes were rewritten: %q", data)
	}
}

func TestDataAgentDownloadsMixedScalarsNullsPipesMultilineAndDuplicateHeaders(t *testing.T) {
	agent, err := NewAgent("DataAgent")
	if err != nil {
		t.Fatal(err)
	}
	answer := `{"title":"水稻双编号表","headers":["Gene ID","Gene ID","Score","Verified"],"rows":[["Os01g0101000","LOC_Os01g01010",12.4,true],["Os02g0202000",null,0,false],["Os03g0303000","line1\nline2 | pipe"]]}`

	md, mdName, err := agent.Download("Markdown", answer)
	if err != nil {
		t.Fatalf("DataAgent Markdown failed: %v", err)
	}
	assertDownloadFilename(t, mdName, "data_", ".md")
	mdText := string(md)
	if !strings.Contains(mdText, "| Gene ID | Gene ID | Score | Verified |") {
		t.Errorf("Markdown lost duplicate header order: %s", mdText)
	}
	if !strings.Contains(mdText, `| Os03g0303000 | line1<br>line2 \| pipe |  |  |`) {
		t.Errorf("Markdown did not escape/pad multiline+pipe row: %s", mdText)
	}

	pdf, pdfName, err := agent.Download("PDF", answer)
	if err != nil {
		t.Fatalf("DataAgent PDF failed: %v", err)
	}
	assertDownloadFilename(t, pdfName, "data_", ".pdf")
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("DataAgent PDF invalid header")
	}

	xlsxBytes, xlsxName, err := agent.Download("Xlsx", answer)
	if err != nil {
		t.Fatalf("DataAgent Xlsx failed: %v", err)
	}
	assertDownloadFilename(t, xlsxName, "data_", ".xlsx")
	if !bytes.HasPrefix(xlsxBytes, []byte("PK")) {
		t.Fatalf("DataAgent Xlsx invalid zip header")
	}
	xf, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if err != nil {
		t.Fatalf("excelize.OpenReader failed: %v", err)
	}
	defer xf.Close()
	xRows, err := xf.GetRows("Sheet1")
	if err != nil {
		t.Fatalf("GetRows failed: %v", err)
	}
	if len(xRows) != 4 {
		t.Fatalf("xlsx rows = %d, want 4 (%#v)", len(xRows), xRows)
	}
	if got := xRows[0]; len(got) != 4 || got[0] != "Gene ID" || got[1] != "Gene ID" || got[2] != "Score" || got[3] != "Verified" {
		t.Errorf("xlsx headers = %#v", got)
	}
	if v, _ := xf.GetCellValue("Sheet1", "C2"); v != "12.4" {
		t.Errorf("C2 = %q, want 12.4", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "D2"); v != "true" {
		t.Errorf("D2 = %q, want true", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "B3"); v != "" {
		t.Errorf("B3 = %q, want empty for null", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "C3"); v != "0" {
		t.Errorf("C3 = %q, want 0", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "D3"); v != "false" {
		t.Errorf("D3 = %q, want false", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "B4"); v != "line1\nline2 | pipe" {
		t.Errorf("B4 = %q, want multiline+pipe preserved", v)
	}
	if v, _ := xf.GetCellValue("Sheet1", "C4"); v != "" {
		t.Errorf("C4 = %q, want padded empty cell", v)
	}

	emptyPDF, _, err := agent.Download("PDF", `{"headers":[],"rows":[]}`)
	if err != nil || !bytes.HasPrefix(emptyPDF, []byte("%PDF")) {
		t.Fatalf("DataAgent empty headers PDF failed: err=%v len=%d", err, len(emptyPDF))
	}
}

func requiredAcademicFontDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("PHYTOMNI_REPORT_FONT_DIR")
	if dir == "" {
		t.Fatal("PHYTOMNI_REPORT_FONT_DIR is required for genuine Times New Roman tests")
	}
	return dir
}

func copyDownloadTestFont(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read test font: %v", err)
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		t.Fatalf("write test font: %v", err)
	}
}

func assertCitedPDFDispatchDoesNotRequireCompleteFontSet(t *testing.T, data []byte, filename string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("cited PDF dispatch failed without a complete TNR set: %v", err)
	}
	if !strings.HasSuffix(filename, ".pdf") {
		t.Fatalf("filename = %q, want *.pdf", filename)
	}
	if len(data) == 0 || !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatalf("PDF payload missing %%PDF header, filename=%s bytes=%d", filename, len(data))
	}
}

func assertDownloadFilename(t *testing.T, filename, prefix, suffix string) {
	t.Helper()
	if !strings.HasPrefix(filename, prefix) || !strings.HasSuffix(filename, suffix) {
		t.Fatalf("filename = %q, want %s*%s", filename, prefix, suffix)
	}
}

func wordDocumentXML(t *testing.T, body []byte) string {
	t.Helper()
	return wordPackagePart(t, body, "word/document.xml")
}

func wordPackagePart(t *testing.T, body []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(raw)
	}
	t.Fatalf("%s missing", name)
	return ""
}

func wordText(t *testing.T, documentXML string) string {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(documentXML))
	var text strings.Builder
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return text.String()
		}
		if err != nil {
			t.Fatalf("decode document.xml: %v", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "t" {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			t.Fatalf("decode Word text: %v", err)
		}
		text.WriteString(value)
	}
}

func assertWordReferenceEmphasis(t *testing.T, documentXML string) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(documentXML))
	var journalItalic, volumeBold bool
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("decode document.xml: %v", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "r" {
			continue
		}
		var run struct {
			Properties struct {
				Bold   *struct{} `xml:"b"`
				Italic *struct{} `xml:"i"`
			} `xml:"rPr"`
			Text []string `xml:"t"`
		}
		if err := decoder.DecodeElement(&run, &start); err != nil {
			t.Fatalf("decode Word run: %v", err)
		}
		value := strings.Join(run.Text, "")
		journalItalic = journalItalic || value == "Plant Journal" && run.Properties.Italic != nil
		volumeBold = volumeBold || value == "12" && run.Properties.Bold != nil
	}
	if !journalItalic || !volumeBold {
		t.Fatalf("Word reference emphasis: journalItalic=%v volumeBold=%v", journalItalic, volumeBold)
	}
}

func assertWordHeadingStyleID(t *testing.T, body []byte) {
	assertWordHeadingStyle(t, body, "Heading1")
}

func assertAcademicWordHeadingStyleID(t *testing.T, body []byte) {
	assertWordHeadingStyle(t, body, "Academic1")
}

func assertWordHeadingStyle(t *testing.T, body []byte, expected string) {
	t.Helper()
	xml := wordDocumentXML(t, body)
	vals := regexp.MustCompile(`w:pStyle[^>]*w:val="([^"]+)"`).FindAllStringSubmatch(xml, -1)
	found := false
	for _, m := range vals {
		if m[1] == expected {
			found = true
		}
		if strings.Contains(m[1], " ") {
			t.Fatalf("Word heading styleId %q is not a built-in OOXML id", m[1])
		}
	}
	if !found {
		t.Fatalf("missing %s styleId in Word download, xml=%s", expected, xml)
	}
}

func TestCitedDownloadsIncludeClaimEvidenceAndFailClosedRedaction(t *testing.T) {
	const claimAnswer = `{
		"content":"# Drought response\n\nOsDREB2A improves survival [1].",
		"doc_list":[{"title":"Rice drought study","di":"10.1000/rice.1"},{"title":"Review article"}],
		"claim_evidence":[
			{"claim_id":"c1","claim_text":"OsDREB2A enhances drought tolerance.","doc_id":"doc-rice-1","version":"v2","locator":"sec. 2","relation":"supports","evidence_excerpt":"Secret authorized excerpt alpha","ref_index":1},
			{"claim_id":"c1","text":"OsDREB2A enhances drought tolerance.","doc_id":"doc-rice-1","version":"v2","locator":"table 1","relation":"conflicts","evidence_excerpt":"Secret authorized excerpt beta","ref_index":1},
			{"claim_id":"c2","text":"Root growth correlates with expression.","doc_id":"doc-rice-2","locator":"fig. 3","relation":"related","evidence_excerpt":"Secret unauthorized excerpt gamma","ref_index":2},
			{"claim_id":"c3","text":"Unlocated background claim.","doc_id":"unknown","locator":"","relation":"supports","evidence_excerpt":"Secret unknown excerpt delta","ref_index":1}
		]
	}`

	fontDir := requiredAcademicFontDir(t)
	failClosedAgent, err := NewAgentWithOptions("KnowledgeAgent", AgentOptions{FontDir: fontDir})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"Markdown", "Word", "PDF"} {
		data, filename, err := failClosedAgent.Download(format, claimAnswer)
		if err != nil || len(data) == 0 || filename == "" {
			t.Fatalf("fail-closed %s: len=%d err=%v", format, len(data), err)
		}
		var extracted string
		switch format {
		case "Markdown":
			extracted = string(data)
		case "Word":
			extracted = wordText(t, wordDocumentXML(t, data))
		case "PDF":
			var buf strings.Builder
			for _, item := range contractPDFPaint(t, data) {
				buf.WriteString(item.text)
			}
			extracted = buf.String()
		}
		for _, want := range []string{
			"Claims & Evidence Verification",
			"OsDREB2A enhances drought tolerance.",
			"sec. 2",
			"table 1",
			"conflicts",
			"related",
			"unlocated",
			"Unlocated (no verifiable source passage)",
			"Redacted",
		} {
			if !strings.Contains(extracted, want) {
				t.Fatalf("fail-closed %s missing %q in:\n%s", format, want, extracted)
			}
		}
		for _, secret := range []string{
			"Secret authorized excerpt alpha",
			"Secret authorized excerpt beta",
			"Secret unauthorized excerpt gamma",
			"Secret unknown excerpt delta",
		} {
			if strings.Contains(extracted, secret) || bytes.Contains(data, []byte(secret)) {
				t.Fatalf("fail-closed %s leaked secret excerpt %q", format, secret)
			}
		}
		if strings.Contains(extracted, "Unlocated background claim. [1]") {
			t.Fatalf("fail-closed %s linked unknown doc_id to first reference", format)
		}
	}

	// Authorized policy for doc-rice-1 only: doc-rice-1 excerpts appear, doc-rice-2 & unknown stay redacted.
	scopedAgent, err := NewAgentWithOptions("ReviewAgent", AgentOptions{
		FontDir: fontDir,
		CanViewSourceExcerpt: func(docID string) bool {
			return docID == "doc-rice-1"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"Markdown", "Word", "PDF"} {
		data, _, err := scopedAgent.Download(format, claimAnswer)
		if err != nil {
			t.Fatalf("scoped %s: %v", format, err)
		}
		var extracted string
		switch format {
		case "Markdown":
			extracted = string(data)
		case "Word":
			extracted = wordText(t, wordDocumentXML(t, data))
		case "PDF":
			var buf strings.Builder
			for _, item := range contractPDFPaint(t, data) {
				buf.WriteString(item.text)
			}
			extracted = buf.String()
		}
		if !strings.Contains(extracted, "Secret authorized excerpt alpha") || !strings.Contains(extracted, "Secret authorized excerpt beta") {
			t.Fatalf("scoped %s omitted authorized doc-rice-1 excerpts:\n%s", format, extracted)
		}
		for _, secret := range []string{"Secret unauthorized excerpt gamma", "Secret unknown excerpt delta"} {
			if strings.Contains(extracted, secret) || bytes.Contains(data, []byte(secret)) {
				t.Fatalf("scoped %s leaked unauthorized excerpt %q", format, secret)
			}
		}
	}

	// Malformed claim_evidence returns ErrInvalidClaimEvidence.
	_, _, err = failClosedAgent.Download("Markdown", `{"content":"x","claim_evidence":{}}`)
	if !errors.Is(err, citation.ErrInvalidClaimEvidence) {
		t.Fatalf("malformed claim_evidence error = %v, want ErrInvalidClaimEvidence", err)
	}

	// Legacy doc_list-only export remains unchanged when claim_evidence is omitted.
	legacyMD, _, err := failClosedAgent.Download("Markdown", citedDownloadAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(legacyMD, []byte("Claims & Evidence Verification")) {
		t.Fatalf("legacy doc_list-only export unexpectedly rendered Claims section: %s", legacyMD)
	}
}
