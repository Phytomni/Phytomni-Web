package citation

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func Format(source Source) Presentation {
	imported := importCitation(source.Formatted)

	var presentation Presentation
	if formatReady(source) {
		presentation = formatStructured(source)
		transferTitleEmphasis(&presentation, source, imported)
	} else if strings.TrimSpace(PlainText(imported)) != "" {
		presentation = imported
	} else {
		presentation = formatStructured(source)
	}

	presentation.Links = citationLinks(source, imported.Links)
	return presentation
}

func formatReady(source Source) bool {
	title := strings.TrimSpace(source.TI)
	if title == "" {
		title = strings.TrimSpace(source.Title)
	}
	return strings.TrimSpace(source.AU) != "" && title != "" &&
		strings.TrimSpace(source.SO) != "" && strings.TrimSpace(source.PY) != "" &&
		strings.TrimSpace(source.VL) != "" &&
		(strings.TrimSpace(source.BP) != "" || strings.TrimSpace(source.AR) != "")
}

func formatStructured(source Source) Presentation {
	presentation := Presentation{Runs: []Run{}, Links: []Link{}}
	authors := formatAuthors(source.AU)
	title := selectedTitle(source)
	titlePresentation := importCitation(title)
	title = strings.TrimSpace(PlainText(titlePresentation))
	journal := strings.TrimSpace(source.SO)
	volume := strings.TrimSpace(source.VL)
	locator := formatLocator(source.BP, source.EP, source.AR)
	year := strings.TrimSpace(source.PY)
	hasPublication := journal != "" || volume != "" || locator != ""

	if authors == "" && title == "" && !hasPublication && year == "" {
		presentation.Runs = append(presentation.Runs, Run{Text: "Reference details unavailable."})
		return presentation
	}

	appendRun(&presentation, Run{Text: authors})
	if authors != "" && (title != "" || hasPublication || year != "") {
		if title != "" && !endsWithSentencePunctuation(authors) {
			appendRun(&presentation, Run{Text: "."})
		}
		appendRun(&presentation, Run{Text: " "})
	}

	if title != "" {
		for _, run := range trimRuns(titlePresentation.Runs) {
			appendRun(&presentation, run)
		}
		if !endsWithSentencePunctuation(title) {
			appendRun(&presentation, Run{Text: "."})
		}
		if hasPublication || year != "" {
			appendRun(&presentation, Run{Text: " "})
		}
	}

	appendRun(&presentation, Run{Text: journal, Italic: journal != ""})
	if volume != "" {
		if journal != "" {
			appendRun(&presentation, Run{Text: " "})
		}
		appendRun(&presentation, Run{Text: volume, Bold: true})
	}
	if locator != "" {
		if journal != "" || volume != "" {
			appendRun(&presentation, Run{Text: ", "})
		}
		appendRun(&presentation, Run{Text: locator})
	}
	if year != "" {
		if hasPublication {
			appendRun(&presentation, Run{Text: " "})
		}
		appendRun(&presentation, Run{Text: "(" + year + ")"})
	}

	if !endsWithSentencePunctuation(PlainText(presentation)) {
		appendRun(&presentation, Run{Text: "."})
	}
	return presentation
}

func selectedTitle(source Source) string {
	if title := strings.TrimSpace(source.TI); title != "" {
		return title
	}
	return strings.TrimSpace(source.Title)
}

func trimRuns(runs []Run) []Run {
	trimmed := make([]Run, len(runs))
	copy(trimmed, runs)
	for len(trimmed) > 0 {
		// Whitespace inside an accepted script belongs to its scientific text.
		if trimmed[0].Vertical != "" {
			break
		}
		trimmed[0].Text = strings.TrimLeft(trimmed[0].Text, " \t\r\n")
		if trimmed[0].Text != "" {
			break
		}
		trimmed = trimmed[1:]
	}
	for len(trimmed) > 0 {
		last := len(trimmed) - 1
		if trimmed[last].Vertical != "" {
			break
		}
		trimmed[last].Text = strings.TrimRight(trimmed[last].Text, " \t\r\n")
		if trimmed[last].Text != "" {
			break
		}
		trimmed = trimmed[:last]
	}
	return trimmed
}

func transferTitleEmphasis(presentation *Presentation, source Source, imported Presentation) {
	selected := PlainText(importCitation(selectedTitle(source)))
	title := strings.TrimSpace(selected)
	if title == "" {
		return
	}
	importedText := PlainText(imported)
	start := strings.Index(importedText, title)
	if start < 0 || strings.Contains(importedText[start+len(title):], title) {
		return
	}
	titleRuns := sliceRuns(imported.Runs, start, start+len(title))
	styled := false
	for _, run := range titleRuns {
		styled = styled || run.Bold || run.Italic || run.Vertical != ""
	}
	if !styled {
		return
	}

	authors := formatAuthors(source.AU)
	structuredStart := len(authors)
	if authors != "" {
		if !endsWithSentencePunctuation(authors) {
			structuredStart++
		}
		structuredStart++
	}
	// Match trimmed title text without replacing source-authored script-edge
	// whitespace or beginning a byte slice inside a multibyte character.
	structuredStart += len(selected) - len(strings.TrimLeftFunc(selected, unicode.IsSpace))
	presentation.Runs = replaceRunRange(presentation.Runs, structuredStart, structuredStart+len(title), titleRuns)
}

func sliceRuns(runs []Run, start, end int) []Run {
	var out []Run
	offset := 0
	for _, run := range runs {
		runEnd := offset + len(run.Text)
		if runEnd > start && offset < end {
			from := max(start-offset, 0)
			to := min(end-offset, len(run.Text))
			run.Text = run.Text[from:to]
			appendRunToSlice(&out, run)
		}
		offset = runEnd
	}
	return out
}

func replaceRunRange(runs []Run, start, end int, replacement []Run) []Run {
	out := sliceRuns(runs, 0, start)
	for _, run := range replacement {
		appendRunToSlice(&out, run)
	}
	total := len(PlainText(Presentation{Runs: runs}))
	for _, run := range sliceRuns(runs, end, total) {
		appendRunToSlice(&out, run)
	}
	return out
}

func appendRunToSlice(runs *[]Run, run Run) {
	if run.Text == "" {
		return
	}
	last := len(*runs) - 1
	if last >= 0 && (*runs)[last].Bold == run.Bold && (*runs)[last].Italic == run.Italic && (*runs)[last].Vertical == run.Vertical {
		(*runs)[last].Text += run.Text
		return
	}
	*runs = append(*runs, run)
}

func PlainText(p Presentation) string {
	var out strings.Builder
	for _, run := range p.Runs {
		out.WriteString(run.Text)
	}
	return out.String()
}

func appendRun(presentation *Presentation, run Run) {
	appendRunToSlice(&presentation.Runs, run)
}

func formatLocator(rawBeginning, rawEnding, rawArticle string) string {
	beginning := strings.TrimSpace(rawBeginning)
	ending := strings.TrimSpace(rawEnding)
	article := strings.TrimSpace(rawArticle)

	if beginning != "" {
		if ending != "" && ending != "+" && ending != beginning {
			return beginning + "–" + ending
		}
		return beginning
	}
	if ending != "" && ending != "+" {
		return ending
	}
	return article
}

func endsWithSentencePunctuation(text string) bool {
	trimmed := strings.TrimSpace(text)
	for trimmed != "" {
		r, size := utf8.DecodeLastRuneInString(trimmed)
		switch r {
		case '.', '!', '?', '。', '！', '？', '…':
			return true
		case '\'', '"', '’', '”', ')', ']', '}':
			trimmed = strings.TrimSpace(trimmed[:len(trimmed)-size])
		default:
			return false
		}
	}
	return false
}

// NormalizeClaimRelation validates and normalizes a legacy v1 flat-row relation.
// Any missing locator or unrecognized relation falls back safely to "unlocated".
// C3 v2 payloads must never call this function; use PreserveC3Relation instead.
func NormalizeClaimRelation(relation, locator string) string {
	if strings.TrimSpace(locator) == "" {
		return ClaimRelationUnlocated
	}
	switch strings.ToLower(strings.TrimSpace(relation)) {
	case ClaimRelationSupports:
		return ClaimRelationSupports
	case ClaimRelationConflicts:
		return ClaimRelationConflicts
	case ClaimRelationRelated:
		return ClaimRelationRelated
	case ClaimRelationUnlocated:
		return ClaimRelationUnlocated
	default:
		return ClaimRelationUnlocated
	}
}

// IsC3V2Relation reports whether relation is one of the four closed C3 v2 values.
func IsC3V2Relation(relation string) bool {
	switch relation {
	case C3RelationSupports, C3RelationContradicts, C3RelationRelatedOnly, C3RelationUnsupported:
		return true
	default:
		return false
	}
}

// PreserveC3Relation validates a C3 v2 relation without coercing or rewriting it.
func PreserveC3Relation(relation string) (string, error) {
	if !IsC3V2Relation(relation) {
		return "", newC3Error(C3ReasonInvalidFormat, "relation", "invalid C3 v2 relation %q", relation)
	}
	return relation, nil
}
