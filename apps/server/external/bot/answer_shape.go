package bot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"phytomni-server/common/citation"
)

// ShapeAnswer rewrites a Bot reply into the JSON-string-in-answer contract
// the Web app's JSON.parse(answer) expects, keyed by agent slug. cited families
// (knowledge/review/deep_genome) become {content, doc_list}; data becomes
// {headers, rows} with positional rows; chat/analyst (and any unknown slug)
// pass through as a plain string. answerText is the display answer already
// sourced from the right Bot field. Malformed reference roots are rejected.
func ShapeAnswer(slug string, answerText string, f *Formatted) (string, error) {
	switch slug {
	case "knowledge", "review", "deep_genome", "brief_gene":
		return citedAnswer(answerText, f)
	case "data":
		return tableAnswer(f), nil
	default:
		return answerText, nil
	}
}

// ChatAnswerText returns the display answer for a chat-family completion.
// Default-mode chat/completions moves the normalized answer into
// choices[0].message.content and drops formatted.answer, so prefer the choice
// content; fall back to formatted.answer (present only in debug mode).
func ChatAnswerText(resp *ChatCompletionResponse) string {
	if resp == nil {
		return ""
	}
	if len(resp.Choices) > 0 && resp.Choices[0].Message.Content != "" {
		return resp.Choices[0].Message.Content
	}
	return resp.Formatted.Answer
}

// citedAnswer preserves source positions and regenerates canonical presentation.
// C3 v2 payloads and delivery envelopes are validated strictly and kept verbatim
// without passing through generic citation or legacy v1 normalization rules.
func citedAnswer(answerText string, f *Formatted) (string, error) {
	var raw json.RawMessage
	var rawClaims json.RawMessage
	if f != nil {
		raw = f.References
		rawClaims = f.ClaimEvidence
	}
	references, err := citation.NormalizeRows(raw)
	if err != nil {
		return "", err
	}
	baseEnvelope := map[string]any{"content": answerText, "doc_list": references}
	baseBytes, err := json.Marshal(baseEnvelope)
	if err != nil {
		return "", citation.ErrInvalidReferences
	}
	normalizedBase, err := NormalizeCitedAnswer(string(baseBytes))
	if err != nil {
		return "", err
	}

	if hasFormattedC3V2Signals(f) {
		return attachFormattedC3V2(normalizedBase, f)
	}
	trimmed := bytes.TrimSpace(rawClaims)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return normalizedBase, nil
	}
	if citation.IsC3V2Payload(trimmed) {
		validated, err := citation.ValidateC3V2Payload(trimmed)
		if err != nil {
			return "", err
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal([]byte(normalizedBase), &env); err != nil {
			return "", citation.ErrInvalidReferences
		}
		env["claim_evidence"] = validated
		out, err := json.Marshal(env)
		if err != nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		return string(out), nil
	}
	claims, err := citation.NormalizeClaimEvidenceRows(trimmed)
	if err != nil {
		return "", err
	}
	if len(claims) == 0 {
		return normalizedBase, nil
	}
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(normalizedBase), &env); err != nil {
		return "", citation.ErrInvalidReferences
	}
	encodedClaims, err := json.Marshal(claims)
	if err != nil {
		return "", citation.ErrInvalidClaimEvidence
	}
	env["claim_evidence"] = encodedClaims
	out, err := json.Marshal(env)
	if err != nil {
		return "", citation.ErrInvalidClaimEvidence
	}
	return string(out), nil
}

func hasFormattedC3V2Signals(f *Formatted) bool {
	if f == nil {
		return false
	}
	return f.ClaimEvidenceSchemaVersion != nil ||
		f.ClaimEvidenceDeliveryState != "" ||
		len(bytes.TrimSpace(f.ClaimEvidenceInventory)) > 0 ||
		len(bytes.TrimSpace(f.ClaimEvidenceRef)) > 0 ||
		len(bytes.TrimSpace(f.ClaimEvidenceTransportMeta)) > 0 ||
		f.ClaimEvidenceUnavailable != nil
}

func attachFormattedC3V2(normalizedBase string, f *Formatted) (string, error) {
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(normalizedBase), &env); err != nil {
		return "", citation.ErrInvalidReferences
	}
	switch f.ClaimEvidenceDeliveryState {
	case citation.C3DeliveryReference:
		if len(bytes.TrimSpace(f.ClaimEvidence)) > 0 ||
			len(bytes.TrimSpace(f.ClaimEvidenceInventory)) > 0 ||
			len(bytes.TrimSpace(f.ClaimEvidenceTransportMeta)) > 0 ||
			f.ClaimEvidenceUnavailable != nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		refBytes := bytes.TrimSpace(f.ClaimEvidenceRef)
		if _, err := citation.DecodeEvidenceRef(refBytes); err != nil {
			return "", err
		}
		env["delivery_state"], _ = json.Marshal(citation.C3DeliveryReference)
		env["claim_evidence_ref"] = append(json.RawMessage(nil), refBytes...)
	case citation.C3DeliveryUnavailable:
		if len(bytes.TrimSpace(f.ClaimEvidence)) > 0 ||
			len(bytes.TrimSpace(f.ClaimEvidenceInventory)) > 0 ||
			len(bytes.TrimSpace(f.ClaimEvidenceTransportMeta)) > 0 ||
			len(bytes.TrimSpace(f.ClaimEvidenceRef)) > 0 ||
			f.ClaimEvidenceUnavailable == nil ||
			strings.TrimSpace(*f.ClaimEvidenceUnavailable) == "" {
			return "", citation.ErrInvalidClaimEvidence
		}
		env["delivery_state"], _ = json.Marshal(citation.C3DeliveryUnavailable)
		env["unavailable_reason"], _ = json.Marshal(*f.ClaimEvidenceUnavailable)
	case "", citation.C3DeliveryInline:
		if len(bytes.TrimSpace(f.ClaimEvidenceRef)) > 0 || f.ClaimEvidenceUnavailable != nil {
			return "", citation.ErrInvalidClaimEvidence
		}
		trimmed := bytes.TrimSpace(f.ClaimEvidence)
		if citation.IsC3V2Payload(trimmed) {
			validated, err := citation.ValidateC3V2Payload(trimmed)
			if err != nil {
				return "", err
			}
			env["claim_evidence"] = validated
		} else if len(trimmed) > 0 || len(bytes.TrimSpace(f.ClaimEvidenceInventory)) > 0 {
			if f.ClaimEvidenceSchemaVersion == nil || *f.ClaimEvidenceSchemaVersion != 2 {
				return "", citation.ErrInvalidClaimEvidence
			}
			inv := bytes.TrimSpace(f.ClaimEvidenceInventory)
			if len(inv) == 0 || len(trimmed) == 0 {
				return "", citation.ErrInvalidClaimEvidence
			}
			if err := validateSiblingC3V2Tables(inv, trimmed); err != nil {
				return "", err
			}
			env["schema_version"], _ = json.Marshal(*f.ClaimEvidenceSchemaVersion)
			env["claim_inventory"] = append(json.RawMessage(nil), inv...)
			env["claim_evidence"] = append(json.RawMessage(nil), trimmed...)
			if meta := bytes.TrimSpace(f.ClaimEvidenceTransportMeta); len(meta) > 0 {
				if _, err := citation.DecodeStrictC3JSON(meta, "transport_metadata"); err != nil {
					return "", err
				}
				env["transport_metadata"] = append(json.RawMessage(nil), meta...)
			}
			if f.ClaimEvidenceDeliveryState != "" {
				env["delivery_state"], _ = json.Marshal(f.ClaimEvidenceDeliveryState)
			}
		} else {
			return "", citation.ErrInvalidClaimEvidence
		}
	default:
		return "", citation.ErrInvalidClaimEvidence
	}
	out, err := json.Marshal(env)
	if err != nil {
		return "", citation.ErrInvalidClaimEvidence
	}
	return string(out), nil
}

func validateSiblingC3V2Tables(rawInventory, rawEvidence json.RawMessage) error {
	invParsed, err := citation.DecodeStrictC3JSON(rawInventory, "claim_inventory")
	if err != nil {
		return err
	}
	if _, ok := invParsed.([]any); !ok {
		return citation.ErrInvalidClaimEvidence
	}
	evParsed, err := citation.DecodeStrictC3JSON(rawEvidence, "claim_evidence")
	if err != nil {
		return err
	}
	rows, ok := evParsed.([]any)
	if !ok {
		return citation.ErrInvalidClaimEvidence
	}
	for _, item := range rows {
		obj, ok := item.(map[string]any)
		if !ok {
			return citation.ErrInvalidClaimEvidence
		}
		for _, alias := range []string{"claim_text", "doc_version", "evidence_excerpt", "claims"} {
			if _, exists := obj[alias]; exists {
				return citation.ErrInvalidClaimEvidence
			}
		}
		rel, ok := obj["relation"].(string)
		if !ok {
			return citation.ErrInvalidClaimEvidence
		}
		if _, err := citation.PreserveC3Relation(rel); err != nil {
			return err
		}
	}
	return nil
}

// tableAnswer emits {"headers": [...], "rows": [[...]]} and, when Bot sends one,
// an optional "title". The table lives in Bot's formatted.tabular; rows are
// normalized to positional arrays aligned to headers (the Web app indexes
// row[i] by header position). formatted.answer is a count sentence such as
// "2 rows x 2 columns" and is not a caption. A missing or undecodable tabular
// still yields valid JSON, because the Web app's Data history branch has no
// try/catch and must never throw.
func tableAnswer(f *Formatted) string {
	headers := []string{}
	rows := [][]interface{}{}
	title := ""
	if f != nil && len(f.Tabular) > 0 {
		var tab struct {
			Title   string          `json:"title"`
			Headers []string        `json:"headers"`
			Rows    json.RawMessage `json:"rows"`
		}
		if err := json.Unmarshal(f.Tabular, &tab); err == nil {
			title = strings.TrimSpace(tab.Title)
			if tab.Headers != nil {
				headers = tab.Headers
			}
			rows = normalizeRows(tab.Rows, headers)
		}
	}
	payload := map[string]interface{}{"headers": headers, "rows": rows}
	if title != "" {
		payload["title"] = title
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return `{"headers":[],"rows":[]}`
	}
	return string(out)
}

// normalizeRows coerces Bot's tabular rows into positional arrays aligned to
// len(headers), padding short or missing cells with "" while preserving
// explicit nil/empty/boolean/number cells and duplicate header positions.
// Anything undecodable yields an empty slice.
func normalizeRows(raw json.RawMessage, headers []string) [][]interface{} {
	rows := [][]interface{}{}
	if len(raw) == 0 {
		return rows
	}
	var asArrays [][]interface{}
	if err := json.Unmarshal(raw, &asArrays); err == nil {
		rows = make([][]interface{}, 0, len(asArrays))
		for _, rawRow := range asArrays {
			row := make([]interface{}, len(headers))
			for i := range headers {
				if i < len(rawRow) {
					row[i] = rawRow[i]
				} else {
					row[i] = ""
				}
			}
			rows = append(rows, row)
		}
		return rows
	}
	var asObjects []map[string]interface{}
	if err := json.Unmarshal(raw, &asObjects); err == nil {
		rows = make([][]interface{}, 0, len(asObjects))
		for _, obj := range asObjects {
			row := make([]interface{}, len(headers))
			for i, h := range headers {
				if obj != nil {
					if val, ok := obj[h]; ok {
						row[i] = val
						continue
					}
				}
				row[i] = ""
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// ParseRunFormatted lifts the formatted envelope out of a RunRecord.Result
// ({formatted, raw}, with raw stripped in default mode) so the read paths
// reshape Bot content the same way the live dispatch does, instead of using
// the flat RunRecord.Answer. ok is false when result carries no formatted
// block (e.g. a still-running run).
func ParseRunFormatted(raw json.RawMessage) (*Formatted, string, bool) {
	if len(raw) == 0 {
		return nil, "", false
	}
	var env struct {
		Formatted *Formatted `json:"formatted"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Formatted == nil {
		return nil, "", false
	}
	return env.Formatted, env.Formatted.Answer, true
}

// ParseRunFinalReport lifts result.final_report out of a RunRecord.Result.
// Bot's deep_genome poll path persists the assembled markdown report there
// (the terminal run aggregate carries no formatted envelope), so the read
// paths and the freshness cron fall back to it when ParseRunFormatted finds no
// formatted block. ok is false when the field is absent or empty.
func ParseRunFinalReport(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var env struct {
		FinalReport string `json:"final_report"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.FinalReport == "" {
		return "", false
	}
	return env.FinalReport, true
}

// ParseRunArtifacts lifts result.artifacts[] out of a RunRecord.Result. Each
// entry is one finished sub-task's outputs ({task_id, output_dir, paths}). It
// returns the non-empty output_dirs (the first becomes the representative
// gallery prefix written into download_path) and the flattened object paths
// across all tasks (the full multi-directory set). ok is false when there are
// no artifacts. A sub-task with an empty paths slice (best-effort OBS glob) is
// tolerated. No image filtering here — the gallery handler owns the .png filter.
func ParseRunArtifacts(raw json.RawMessage) (dirs []string, paths []string, ok bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var env struct {
		Artifacts []struct {
			OutputDir string   `json:"output_dir"`
			Paths     []string `json:"paths"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Artifacts) == 0 {
		return nil, nil, false
	}
	for _, a := range env.Artifacts {
		dir := a.OutputDir
		if dir != "" {
			if err := ValidateProjectionOBSPath(dir); err != nil {
				continue
			}
			dirs = append(dirs, dir)
		}
		for _, artifactPath := range a.Paths {
			if err := ValidateProjectionOBSPath(artifactPath); err != nil {
				continue
			}
			if dir == "" || !artifactPathWithinDirectory(dir, artifactPath) {
				continue
			}
			paths = append(paths, artifactPath)
		}
	}
	return dirs, paths, true
}

// BoundedRunProgress is the public counter subset accepted from a Bot run.
// Unknown/provider-specific progress fields are intentionally ignored.
type BoundedRunProgress struct {
	Completed       int64
	Total           int64
	Failed          int64
	Pending         int64
	BriefGeneStatus string
}

const (
	// These limits keep progress and report projections small enough for a Web
	// row while leaving ample room for the release's normal analysis fan-out.
	MaxProjectionProgressCounter = int64(1_000_000_000)
	MaxProjectionReportLength    = 1 << 20
	MaxProjectionArtifactCount   = 64
	MaxProjectionArtifactPaths   = 256
	MaxProjectionArtifactPathLen = 512
	MaxProjectionArtifactNameLen = 128
)

// ParseRunProgress strictly decodes the bounded progress counters used by the
// Web projection. A missing/null progress object is a valid zero projection;
// negative, over-cap, or structurally malformed counters are rejected.
func ParseRunProgress(raw json.RawMessage) (BoundedRunProgress, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return BoundedRunProgress{}, nil
	}
	var payload struct {
		Completed       *int64 `json:"completed"`
		CompletedCount  *int64 `json:"completed_count"`
		Total           *int64 `json:"total"`
		TotalCount      *int64 `json:"total_count"`
		Failed          *int64 `json:"failed"`
		FailedCount     *int64 `json:"failed_count"`
		Pending         *int64 `json:"pending"`
		PendingCount    *int64 `json:"pending_count"`
		BriefGeneStatus string `json:"brief_gene_status"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return BoundedRunProgress{}, fmt.Errorf("progress must be an object with integer counters: %w", err)
	}
	progress := BoundedRunProgress{
		Completed:       chooseProgressCounter(payload.Completed, payload.CompletedCount),
		Total:           chooseProgressCounter(payload.Total, payload.TotalCount),
		Failed:          chooseProgressCounter(payload.Failed, payload.FailedCount),
		Pending:         chooseProgressCounter(payload.Pending, payload.PendingCount),
		BriefGeneStatus: strings.TrimSpace(payload.BriefGeneStatus),
	}
	for name, value := range map[string]int64{
		"completed": progress.Completed,
		"total":     progress.Total,
		"failed":    progress.Failed,
		"pending":   progress.Pending,
	} {
		if value < 0 {
			return BoundedRunProgress{}, fmt.Errorf("progress %s is negative", name)
		}
		if value > MaxProjectionProgressCounter {
			return BoundedRunProgress{}, fmt.Errorf("progress %s exceeds %d", name, MaxProjectionProgressCounter)
		}
	}
	if progress.Total > 0 && progress.Completed > progress.Total {
		return BoundedRunProgress{}, fmt.Errorf("progress completed exceeds total")
	}
	if len([]rune(progress.BriefGeneStatus)) > MaxProjectionFailureField {
		return BoundedRunProgress{}, fmt.Errorf("brief_gene_status exceeds %d characters", MaxProjectionFailureField)
	}
	return progress, nil
}

// DecodeProjectionProgress is the explicit decoder-named alias used by
// service callers that treat progress as a projection boundary.
func DecodeProjectionProgress(raw json.RawMessage) (BoundedRunProgress, error) {
	return ParseRunProgress(raw)
}

func chooseProgressCounter(primary, fallback *int64) int64 {
	if primary != nil {
		return *primary
	}
	if fallback != nil {
		return *fallback
	}
	return 0
}

// BoundedRunArtifact is one output directory and its validated OBS paths.
// Task ids and provider metadata are deliberately not represented.
type BoundedRunArtifact struct {
	OutputDir string
	Paths     []string
}

// ParseRunProjectionArtifacts strictly decodes terminal artifact outputs. It
// accepts OBS URI references and the legacy /obs/ mount form, rejects remote
// URLs/traversal/control characters, and permits an empty path list when the
// provider's best-effort glob found no files.
func ParseRunProjectionArtifacts(raw json.RawMessage) ([]BoundedRunArtifact, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	type artifactEntry struct {
		OutputDir string   `json:"output_dir"`
		Paths     []string `json:"paths"`
	}
	var entries []artifactEntry
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		var payload struct {
			Artifacts []artifactEntry `json:"artifacts"`
		}
		if objectErr := json.Unmarshal(trimmed, &payload); objectErr != nil {
			return nil, fmt.Errorf("artifacts must be an array or object: %w", err)
		}
		entries = payload.Artifacts
	}
	if len(entries) > MaxProjectionArtifactCount {
		return nil, fmt.Errorf("artifact count exceeds %d", MaxProjectionArtifactCount)
	}
	artifacts := make([]BoundedRunArtifact, 0, len(entries))
	totalPaths := 0
	for index, item := range entries {
		if item.OutputDir != strings.TrimSpace(item.OutputDir) {
			return nil, fmt.Errorf("artifact %d output_dir: path contains surrounding whitespace", index)
		}
		dir := item.OutputDir
		if dir != "" {
			if err := validateProjectionOBSPath(dir); err != nil {
				return nil, fmt.Errorf("artifact %d output_dir: %w", index, err)
			}
		}
		if dir == "" && len(item.Paths) > 0 {
			return nil, fmt.Errorf("artifact %d has paths without output_dir", index)
		}
		paths := make([]string, 0, len(item.Paths))
		for pathIndex, path := range item.Paths {
			if path != strings.TrimSpace(path) {
				return nil, fmt.Errorf("artifact %d path %d: path contains surrounding whitespace", index, pathIndex)
			}
			if err := validateProjectionOBSPath(path); err != nil {
				return nil, fmt.Errorf("artifact %d path %d: %w", index, pathIndex, err)
			}
			if !artifactPathWithinDirectory(dir, path) {
				return nil, fmt.Errorf("artifact %d path %d: path is outside output_dir", index, pathIndex)
			}
			paths = append(paths, path)
		}
		totalPaths += len(paths)
		if totalPaths > MaxProjectionArtifactPaths {
			return nil, fmt.Errorf("artifact path count exceeds %d", MaxProjectionArtifactPaths)
		}
		artifacts = append(artifacts, BoundedRunArtifact{OutputDir: dir, Paths: paths})
	}
	return artifacts, nil
}

// DecodeProjectionArtifacts is the explicit decoder-named alias for the strict
// terminal artifact helper.
func DecodeProjectionArtifacts(raw json.RawMessage) ([]BoundedRunArtifact, error) {
	return ParseRunProjectionArtifacts(raw)
}

// ValidateProjectionOBSPath is the shared Bot/Web artifact path boundary.
// It accepts only the documented internal /obs mount form or an obs:// URI;
// browser URLs, traversal, query strings, and control characters are rejected.
func ValidateProjectionOBSPath(value string) error {
	return validateProjectionOBSPath(value)
}

func validateProjectionOBSPath(value string) error {
	if value == "" {
		return fmt.Errorf("path is empty")
	}
	if value != strings.TrimSpace(value) {
		return fmt.Errorf("path contains surrounding whitespace")
	}
	if len([]rune(value)) > MaxProjectionArtifactPathLen {
		return fmt.Errorf("path exceeds %d characters", MaxProjectionArtifactPathLen)
	}
	for _, r := range value {
		if r == 0 || r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == '\\' {
			return fmt.Errorf("path contains whitespace or control characters")
		}
	}
	if strings.HasPrefix(value, "/obs/") {
		segments := strings.Split(value, "/")
		if len(segments) < 4 || segments[2] == "" {
			return fmt.Errorf("path must include a bucket and key")
		}
		for _, segment := range segments[2:] {
			if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "?#:%") {
				return fmt.Errorf("path traversal or delimiters are not allowed")
			}
		}
		return nil
	}
	if !strings.HasPrefix(value, "obs://") {
		return fmt.Errorf("path is not an OBS reference")
	}
	rest := strings.TrimPrefix(value, "obs://")
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 || slash == len(rest)-1 {
		return fmt.Errorf("path must include a key")
	}
	authority := rest[:slash]
	if strings.ContainsAny(authority, "@?#:%") {
		return fmt.Errorf("path contains userinfo or delimiters")
	}
	for _, segment := range strings.Split(rest[slash+1:], "/") {
		if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "?#:%") {
			return fmt.Errorf("path traversal or delimiters are not allowed")
		}
	}
	return nil
}

func artifactPathWithinDirectory(directory, artifactPath string) bool {
	if directory == artifactPath || strings.HasPrefix(artifactPath, directory+"/") {
		return true
	}
	base, err := url.Parse(directory)
	if err != nil || base.Scheme != "obs" {
		return false
	}
	item, err := url.Parse(artifactPath)
	if err != nil || item.Scheme != "obs" || item.Host != base.Host {
		return false
	}
	return item.Path == base.Path || strings.HasPrefix(item.Path, strings.TrimSuffix(base.Path, "/")+"/")
}
