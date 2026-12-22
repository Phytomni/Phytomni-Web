package bot

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"phytomni-server/common/citation"
)

// NormalizeExecutionEventFrameV2 validates one browser-facing execution SSE
// event, replaces citation references with Web-derived canonical rows, and
// fail-closed redacts unauthorized claim_evidence excerpts. All non-execution
// frames (including comments and heartbeats) pass byte-for-byte.
func NormalizeExecutionEventFrameV2(frame []byte, expectedExecutionID string) ([]byte, error) {
	return NormalizeExecutionEventFrameV2WithPolicy(frame, expectedExecutionID, nil)
}

// NormalizeExecutionEventFrameV2WithPolicy validates one browser-facing execution
// SSE event and applies canViewSourceExcerpt redaction to claim_evidence excerpts.
func NormalizeExecutionEventFrameV2WithPolicy(frame []byte, expectedExecutionID string, canViewSourceExcerpt func(docID string) bool) ([]byte, error) {
	var eventName string
	var dataLines []string
	for _, raw := range bytes.Split(frame, []byte("\n")) {
		line := strings.TrimRight(string(raw), "\r")
		switch {
		case strings.HasPrefix(line, "event:"):
			eventName = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimPrefix(line[len("data:"):], " "))
		}
	}
	if eventName != "execution_event" {
		return frame, nil
	}
	if !executionV2Identifier.MatchString(expectedExecutionID) {
		return nil, errors.New("invalid execution event frame v2 identity")
	}
	data := []byte(strings.Join(dataLines, "\n"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("invalid execution event frame v2")
	}
	if err := validateRawExecutionClaimEvidenceRefV2(data); err != nil {
		return nil, err
	}
	var event ExecutionEventV2
	if err := decodeFiniteV2(data, &event); err != nil {
		return nil, err
	}
	if err := validateExecutionEventV2(event, expectedExecutionID); err != nil {
		return nil, err
	}
	if event.PublicPayload != nil {
		if rawClaims, ok := event.PublicPayload["claim_evidence"]; ok {
			normalizedClaims, err := NormalizeExecutionClaimEvidenceV2(rawClaims)
			if err != nil {
				return nil, err
			}
			event.PublicPayload["claim_evidence"] = citation.RedactClaimEvidence(normalizedClaims, canViewSourceExcerpt)
		}
	}
	normalized, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	return replaceSSEData(frame, normalized), nil
}

func replaceSSEData(frame, data []byte) []byte {
	lines := bytes.SplitAfter(frame, []byte("\n"))
	lastData := -1
	for index, line := range lines {
		if bytes.HasPrefix(line, []byte("data:")) {
			lastData = index
		}
	}
	var out bytes.Buffer
	for index, line := range lines {
		if !bytes.HasPrefix(line, []byte("data:")) {
			out.Write(line)
			continue
		}
		if index != lastData {
			continue
		}
		out.WriteString("data: ")
		out.Write(data)
		switch {
		case bytes.HasSuffix(line, []byte("\r\n")):
			out.WriteString("\r\n")
		case bytes.HasSuffix(line, []byte("\n")):
			out.WriteByte('\n')
		case bytes.HasSuffix(line, []byte("\r")):
			out.WriteByte('\r')
		}
	}
	return out.Bytes()
}

// NormalizeReferenceFrame rewrites only the known phyto.references payload.
// Non-data lines and the last data line's ending retain their original bytes.
func NormalizeReferenceFrame(frame []byte) ([]byte, error) {
	event, ok := ParseAGUIFrame(frame)
	if !ok || event.Type != "Custom" || stringField(event.Data, "name") != "phyto.references" {
		return frame, nil
	}
	value, changed, err := normalizeReferenceField(event.Data["value"], "doc_list")
	if err != nil {
		return nil, err
	}
	if !changed {
		return frame, nil
	}
	event.Data["value"] = value
	data, err := json.Marshal(event.Data)
	if err != nil {
		return nil, citation.ErrInvalidReferences
	}
	return replaceSSEData(frame, data), nil
}

// NormalizeClaimEvidenceFrame validates and normalizes a phyto.claim_evidence
// SSE frame and fail-closed redacts unauthorized excerpts before forwarding.
func NormalizeClaimEvidenceFrame(frame []byte) ([]byte, error) {
	return NormalizeClaimEvidenceFrameWithPolicy(frame, nil)
}

// NormalizeClaimEvidenceFrameWithPolicy validates and normalizes a
// phyto.claim_evidence SSE frame while applying canViewSourceExcerpt redaction.
func NormalizeClaimEvidenceFrameWithPolicy(frame []byte, canViewSourceExcerpt func(docID string) bool) ([]byte, error) {
	event, ok := ParseAGUIFrame(frame)
	if !ok || event.Type != "Custom" || stringField(event.Data, "name") != "phyto.claim_evidence" {
		return frame, nil
	}
	value, changed, err := normalizeClaimEvidenceField(event.Data["value"], "claim_evidence", canViewSourceExcerpt)
	if err != nil {
		return nil, err
	}
	if !changed {
		return frame, nil
	}
	event.Data["value"] = value
	data, err := json.Marshal(event.Data)
	if err != nil {
		return nil, citation.ErrInvalidClaimEvidence
	}
	return replaceSSEData(frame, data), nil
}

// NormalizeActionReferences preserves the terminal action envelope and widgets,
// normalizing references/claim_evidence and separating only their owned bibliography.
func NormalizeActionReferences(body json.RawMessage) (json.RawMessage, error) {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(body, &envelope) != nil || envelope == nil {
		return nil, citation.ErrInvalidReferences
	}
	var result map[string]json.RawMessage
	if raw := envelope["result"]; len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return body, nil
	} else if json.Unmarshal(raw, &result) != nil || result == nil {
		return nil, citation.ErrInvalidReferences
	}
	formatted, changedRefs, err := normalizeReferenceField(result["formatted"], "references")
	if err != nil {
		return nil, err
	}
	formattedWithClaims, changedClaims, err := normalizeClaimEvidenceField(formatted, "claim_evidence", nil)
	if err != nil {
		return nil, err
	}
	if !changedRefs && !changedClaims {
		return body, nil
	}
	result["formatted"] = formattedWithClaims
	envelope["result"], err = json.Marshal(result)
	if err != nil {
		return nil, citation.ErrInvalidReferences
	}
	return json.Marshal(envelope)
}

func normalizeClaimEvidenceField(raw json.RawMessage, key string, canViewSourceExcerpt func(docID string) bool) (json.RawMessage, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return raw, false, nil
	}
	if citation.IsC3V2Payload(trimmed) {
		if _, err := citation.ValidateC3V2Payload(trimmed); err != nil {
			return nil, false, err
		}
		return raw, false, nil
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(trimmed, &envelope) != nil || envelope == nil {
		return nil, false, citation.ErrInvalidClaimEvidence
	}
	claimsRaw, exists := envelope[key]
	if !exists {
		return raw, false, nil
	}
	items, err := citation.NormalizeClaimEvidenceRows(claimsRaw)
	if err != nil {
		return nil, false, err
	}
	redacted := citation.RedactClaimEvidence(items, canViewSourceExcerpt)
	normalized, err := json.Marshal(redacted)
	if err != nil {
		return nil, false, citation.ErrInvalidClaimEvidence
	}
	envelope[key] = normalized
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return nil, false, citation.ErrInvalidClaimEvidence
	}
	return encoded, true, nil
}

func normalizeReferenceField(raw json.RawMessage, key string) (json.RawMessage, bool, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return raw, false, nil
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || envelope == nil {
		return nil, false, citation.ErrInvalidReferences
	}
	references, exists := envelope[key]
	if !exists {
		return raw, false, nil
	}
	normalized, err := citation.NormalizeRows(references)
	if err != nil {
		return nil, false, err
	}
	envelope[key] = normalized
	if key == "references" {
		if err := separateCitedBody(envelope, "answer", references); err != nil {
			return nil, false, err
		}
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return nil, false, citation.ErrInvalidReferences
	}
	return encoded, true, nil
}
