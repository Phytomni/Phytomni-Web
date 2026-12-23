package bot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/citation"
)

func TestExecutionRuntimeV2TargetDeliveryUsesServiceScopedContent(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Service-Token") != "test-service-token" || request.Header.Get("X-Phyto-Owner") != "alice" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch request.URL.Path {
		case "/v2/executions/turn-1/targets/artifact/artifact-report":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"turn-1","target":{"kind":"artifact","id":"artifact-report"},"resolution":"authorized","delivery_available":true,"name":"report.md","media_type":"text/markdown","size_bytes":12}`))
		case "/v2/executions/turn-1/targets/artifact/artifact-report/content":
			w.Header().Set("Content-Type", "text/markdown")
			w.Header().Set("Content-Disposition", `attachment; filename="report.md"`)
			_, _ = w.Write([]byte("hello report"))
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), baseURL: server.URL}

	resolution, _, err := client.ResolveExecutionTargetV2(context.Background(), "alice", "turn-1", "artifact", "artifact-report")
	if err != nil || !resolution.DeliveryAvailable || resolution.Name != "report.md" || resolution.MediaType != "text/markdown" || resolution.SizeBytes != 12 {
		t.Fatalf("resolution=%#v err=%v", resolution, err)
	}
	body, metadata, _, err := client.OpenExecutionTargetContentV2(context.Background(), "alice", "turn-1", "artifact", "artifact-report")
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	raw := new(strings.Builder)
	if _, err := io.Copy(raw, body); err != nil {
		t.Fatal(err)
	}
	if raw.String() != "hello report" || metadata.MediaType != "text/markdown" || metadata.FileName != "report.md" {
		t.Fatalf("body=%q metadata=%#v", raw.String(), metadata)
	}
}

func TestExecutionServiceAuthenticationPreflight(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")

	t.Run("matching credential reaches owner-scoped not found", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			if request.Header.Get("X-Service-Token") != "test-service-token" || request.Header.Get("X-Phyto-Owner") == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			http.Error(w, "not found", http.StatusNotFound)
		}))
		defer server.Close()
		client := &Client{http: server.Client(), baseURL: server.URL}
		if err := client.ValidateExecutionServiceAuthentication(context.Background()); err != nil {
			t.Fatalf("matching credential preflight err=%v", err)
		}
	})

	t.Run("rejected credential fails preflight", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}))
		defer server.Close()
		client := &Client{http: server.Client(), baseURL: server.URL}
		err := client.ValidateExecutionServiceAuthentication(context.Background())
		if err == nil || errors.Is(err, ErrExecutionServiceTokenMissing) {
			t.Fatalf("rejected credential preflight err=%v", err)
		}
	})
}

func TestExecutionServiceTokenAcceptsCanonicalBotEnvironmentName(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "")
	t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "shared-service-token")

	if token := executionServiceToken(); token != "shared-service-token" {
		t.Fatalf("executionServiceToken()=%q", token)
	}
}

func TestExecutionRuntimeV2ClientRejectsMalformedProjectionAndTarget(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	tests := []struct {
		name string
		body string
	}{
		{
			name: "unknown target",
			body: `{"schema_version":2,"execution_id":"turn-1","status":"running","latest_seq":0,"output_revision":0,"output_offset":0,"operation_revision":0,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[{"kind":"direct_url","id":"target-1"}],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"terminal":null}`,
		},
		{
			name: "unsupported status",
			body: `{"schema_version":2,"execution_id":"turn-1","status":"almost_done","latest_seq":0,"output_revision":0,"output_offset":0,"operation_revision":0,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"terminal":null}`,
		},
		{
			name: "unsafe target id",
			body: `{"schema_version":2,"execution_id":"turn-1","status":"running","latest_seq":0,"output_revision":0,"output_offset":0,"operation_revision":0,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[{"kind":"artifact","id":"https://evil.example/x"}],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"terminal":null}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := &Client{http: server.Client(), baseURL: server.URL}
			if _, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-1"); err == nil {
				t.Fatal("malformed projection was accepted")
			}
		})
	}
}

func TestExecutionRuntimeV2ClientAcceptsRevisionedInputProjection(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"turn-1","status":"waiting_input","latest_seq":4,"output_revision":1,"output_offset":2,"operation_revision":7,"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":{"surface_id":"surface-1","widget":"confirm","action_revision":7},"terminal":null}`))
	}))
	defer server.Close()
	client := &Client{http: server.Client(), baseURL: server.URL}
	projection, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-1")
	if err != nil {
		t.Fatal(err)
	}
	if projection.OperationRevision != 7 || projection.InputRequired == nil || projection.InputRequired.ActionRevision != 7 {
		t.Fatalf("projection=%#v", projection)
	}
}

func TestExecutionRuntimeV2OperationProjectionDetailAndVersionFallback(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	operation := `{"schema_version":1,"operation_id":"operation-1","work_unit_id":"work-1","operation_key":"knowledge.search","label_key":"execution.operation.knowledge.search","fallback_label":"Search knowledge","status":"running","started_at":"2026-08-22T08:00:00Z","last_observation_at":"2026-08-22T08:00:01Z","completed_at":null,"duration_ms":1000,"current_attempt":1,"attempts":[{"attempt":1,"status":"running","started_at":"2026-08-22T08:00:00Z","completed_at":null,"duration_ms":1000,"failure":null,"retry":null}],"progress":{"completed":1,"total":2,"unit":"repositories"},"detail":{"repository_count":2},"summary":null,"target":null}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Phyto-Owner") != "alice" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/v2/executions/turn-operations":
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"turn-operations","agent_slug":"knowledge","status":"running","latest_seq":2,"output_revision":0,"output_offset":0,"operation_revision":0,"operations":[` + operation + `],"execution_stage":{"stage":"scientific_execution","child_status":null,"root_status":"running","answer_available":false,"todos":[{"id":"planning","status":"completed"},{"id":"analysis","status":"in_progress"},{"id":"consolidation","status":"pending"},{"id":"response","status":"pending"}],"pending_status_key":"execution.pending.running","clocks":{"last_execution_fact_at":"2026-08-22T08:00:01Z","last_provider_contact_at":null,"last_stream_contact_at":null}},"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":null}`))
		case "/v2/executions/turn-operations/operations/operation-1":
			_, _ = w.Write([]byte(operation))
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), baseURL: server.URL}

	projection, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-operations")
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Operations) != 1 || projection.ExecutionStage == nil || projection.ExecutionStage.Stage != "scientific_execution" {
		t.Fatalf("projection=%#v", projection)
	}
	detail, _, err := client.GetExecutionOperationV2(context.Background(), "alice", "turn-operations", "operation-1")
	if err != nil || detail.OperationKey != "knowledge.search" || detail.Progress == nil || detail.Progress.Completed != 1 {
		t.Fatalf("detail=%#v err=%v", detail, err)
	}

	t.Run("unknown operation version is ignorable", func(t *testing.T) {
		unknown := strings.Replace(operation, `"schema_version":1`, `"schema_version":99`, 1)
		fallbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"turn-fallback","status":"running","latest_seq":2,"output_revision":0,"output_offset":0,"operation_revision":0,"operations":[` + unknown + `],"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":null}`))
		}))
		defer fallbackServer.Close()
		fallbackClient := &Client{http: fallbackServer.Client(), baseURL: fallbackServer.URL}
		fallback, _, fallbackErr := fallbackClient.GetExecutionSnapshotV2(context.Background(), "alice", "turn-fallback")
		if fallbackErr != nil || len(fallback.Operations) != 0 {
			t.Fatalf("fallback=%#v err=%v", fallback, fallbackErr)
		}
	})
}

func TestExecutionRuntimeV2RejectsMalformedOperationAndStageDetail(t *testing.T) {
	valid := ExecutionOperationRecordV2{
		SchemaVersion: 1, OperationID: "operation-1", WorkUnitID: "work-1",
		OperationKey: "knowledge.search", LabelKey: "execution.operation.knowledge.search",
		FallbackLabel: "Search knowledge", Status: "running",
		StartedAt: "2026-08-22T08:00:00Z", LastObservationAt: "2026-08-22T08:00:01Z",
		DurationMS: 1000, CurrentAttempt: 1, Detail: map[string]any{"repository_count": float64(2)},
		Attempts: []ExecutionOperationAttemptV2{{
			Attempt: 1, Status: "running", StartedAt: "2026-08-22T08:00:00Z", DurationMS: 1000,
		}},
	}
	if err := validateExecutionOperationV2(valid); err != nil {
		t.Fatalf("valid operation rejected: %v", err)
	}
	malformed := valid
	malformed.Attempts = make([]ExecutionOperationAttemptV2, 9)
	if err := validateExecutionOperationV2(malformed); err == nil {
		t.Fatal("unbounded attempt history accepted")
	}
	malformed = valid
	malformed.Detail = map[string]any{"sql": "SELECT * FROM private_table"}
	if err := validateExecutionOperationV2(malformed); err == nil {
		t.Fatal("private operation detail accepted")
	}
	booleanDetail := valid
	booleanDetail.OperationKey = "design.validate_target"
	booleanDetail.Detail = map[string]any{"target_validated": true}
	if err := validateExecutionOperationV2(booleanDetail); err != nil {
		t.Fatalf("valid boolean operation detail rejected: %v", err)
	}
	booleanDetail.Detail = map[string]any{"target_validated": "true"}
	if err := validateExecutionOperationV2(booleanDetail); err == nil {
		t.Fatal("string accepted for boolean operation detail")
	}
	stage := ExecutionStageStateV2{
		Stage: "scientific_execution", RootStatus: "running",
		Todos: []ExecutionStageTodoV2{
			{ID: "planning", Status: "completed"},
			{ID: "analysis", Status: "in_progress"},
			{ID: "consolidation", Status: "pending"},
			{ID: "response", Status: "pending"},
		},
	}
	if err := validateExecutionStageV2(stage); err != nil {
		t.Fatalf("valid stage rejected: %v", err)
	}
	stage.Stage = "regressed_private_stage"
	if err := validateExecutionStageV2(stage); err == nil {
		t.Fatal("unknown execution stage accepted")
	}
}

func TestExecutionRuntimeV2OperationRegistryMatchesSharedContract(t *testing.T) {
	path := filepath.Join(
		"..", "..", "..", "..", "docs", "reference",
		"execution-runtime.v2.fixtures.json",
	)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared execution runtime fixture: %v", err)
	}
	var fixtures struct {
		Capabilities struct {
			OperationRecords struct {
				UnknownPresenter struct {
					OperationKey        string            `json:"operation_key"`
					AllowedDetailFields map[string]string `json:"allowed_detail_fields"`
				} `json:"unknown_presenter"`
				Presenters []struct {
					OperationKey        string            `json:"operation_key"`
					AllowedDetailFields map[string]string `json:"allowed_detail_fields"`
				} `json:"presenters"`
			} `json:"operation_records"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("decode shared execution runtime fixture: %v", err)
	}

	want := map[string]map[string]string{}
	operationRecords := fixtures.Capabilities.OperationRecords
	want[operationRecords.UnknownPresenter.OperationKey] = operationRecords.UnknownPresenter.AllowedDetailFields
	for _, presenter := range operationRecords.Presenters {
		want[presenter.OperationKey] = presenter.AllowedDetailFields
	}
	if !reflect.DeepEqual(executionV2OperationDetailFields, want) {
		t.Fatalf("operation registry drifted from shared contract\ngot:  %#v\nwant: %#v", executionV2OperationDetailFields, want)
	}
}

func TestExecutionRuntimeV2AcceptsBoundedReconstructibleMessageChunk(t *testing.T) {
	text := strings.Repeat("a", 8192)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	event := ExecutionEventV2{
		SchemaVersion: 2,
		EventID:       "event-message-1",
		ExecutionID:   "turn-1",
		Seq:           1,
		Type:          "message.completed",
		Status:        "succeeded",
		OccurredAt:    time.Now().UTC().Format(time.RFC3339Nano),
		Source:        "message",
		SpanID:        "root",
		Attempt:       1,
		Summary:       ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
		PublicPayload: map[string]any{
			"output_revision": float64(1), "message_id": "msg-assistant-1", "source_message_id": "msg-assistant-1",
			"base_offset": float64(0), "offset": float64(8192), "total_length": float64(8192),
			"chunk_index": float64(0), "chunk_count": float64(1), "content_sha256": digest, "text": text,
			"references": []any{
				map[string]any{
					"title": "Drought epigenetics", "di": "10.1000/safe-doi",
					"formatted_citation": "Rich *citation*.",
					"citation": map[string]any{
						"runs":  []any{map[string]any{"text": "forged"}},
						"links": []any{map[string]any{"label": "Article", "href": "https://evil.example/private"}},
					},
				},
				nil,
			},
		},
	}
	if err := validateExecutionEventV2(event, event.ExecutionID); err != nil {
		t.Fatalf("valid reconstructible message chunk rejected: %v", err)
	}
	references, ok := event.PublicPayload["references"].([]any)
	if !ok || len(references) != 2 {
		t.Fatalf("canonical references=%#v", event.PublicPayload["references"])
	}
	first, ok := references[0].(map[string]any)
	if !ok || first["formatted_citation"] != "Rich *citation*." {
		t.Fatalf("canonical first reference=%#v", references[0])
	}
	encodedCitation, _ := json.Marshal(first["citation"])
	if bytes.Contains(encodedCitation, []byte("forged")) || bytes.Contains(encodedCitation, []byte("evil.example")) ||
		!bytes.Contains(encodedCitation, []byte("Rich")) || !bytes.Contains(encodedCitation, []byte("https://doi.org/10.1000/safe-doi")) {
		t.Fatalf("citation was not safely rebuilt: %s", encodedCitation)
	}
	second, ok := references[1].(map[string]any)
	if !ok {
		t.Fatalf("neutral slot shifted: %#v", references)
	}
	encodedNeutral, _ := json.Marshal(second["citation"])
	if !bytes.Contains(encodedNeutral, []byte("Reference details unavailable.")) {
		t.Fatalf("neutral slot lost: %s", encodedNeutral)
	}

	for _, forbidden := range []map[string]any{
		{"title": "unsafe", "dl": "https://evil.example/reference"},
		{"title": "private", "file_id": "secret"},
		{"title": "unknown", "private": "secret"},
		{"title": "https://evil.example/smuggled"},
	} {
		candidate := event
		candidate.PublicPayload = maps.Clone(event.PublicPayload)
		candidate.PublicPayload["references"] = []any{forbidden}
		if err := validateExecutionEventV2(candidate, candidate.ExecutionID); err == nil {
			t.Fatalf("unsafe citation reference accepted: %#v", forbidden)
		}
	}
	event.PublicPayload["references"] = []any{map[string]any{"title": "Drought epigenetics", "di": "10.1000/safe-doi"}}
	event.PublicPayload["text"] = text + "x"
	event.PublicPayload["offset"] = float64(8193)
	event.PublicPayload["total_length"] = float64(8193)
	if err := validateExecutionEventV2(event, event.ExecutionID); err == nil {
		t.Fatal("oversized message chunk accepted")
	}
}

func TestExecutionRuntimeV2AcceptsAndValidatesClaimEvidence(t *testing.T) {
	text := "Answer with claims"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	longClaim := strings.Repeat("a", 650)
	baseEvent := func(claims any) ExecutionEventV2 {
		return ExecutionEventV2{
			SchemaVersion: 2,
			EventID:       "event-claim-1",
			ExecutionID:   "turn-1",
			Seq:           2,
			Type:          "message.completed",
			Status:        "succeeded",
			OccurredAt:    time.Now().UTC().Format(time.RFC3339Nano),
			Source:        "message",
			SpanID:        "root",
			Attempt:       1,
			Summary:       ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
			PublicPayload: map[string]any{
				"output_revision": float64(1), "message_id": "msg-assistant-1", "source_message_id": "msg-assistant-1",
				"base_offset": float64(0), "offset": float64(len([]rune(text))), "total_length": float64(len([]rune(text))),
				"chunk_index": float64(0), "chunk_count": float64(1), "content_sha256": digest, "text": text,
				"claim_evidence": claims,
			},
		}
	}

	valid := baseEvent([]any{
		map[string]any{
			"claim_id": "c1", "claim_text": longClaim, "doc_id": "doc-1", "version": "v1",
			"locator": "sec. 1", "relation": "supports", "ref_index": 1,
		},
		map[string]any{
			"claim_id": "c1", "text": longClaim, "doc_id": "doc-1", "version": "v1",
			"locator": "sec. 2", "relation": "conflicts",
		},
	})
	if err := validateExecutionEventV2(valid, valid.ExecutionID); err != nil {
		t.Fatalf("valid >512-char claim_evidence rejected: %v", err)
	}
	items, ok := valid.PublicPayload["claim_evidence"].([]citation.ClaimEvidenceItem)
	if !ok || len(items) != 2 || items[0].Text != longClaim || items[1].Locator != "sec. 2" {
		t.Fatalf("normalized claim_evidence = %#v", valid.PublicPayload["claim_evidence"])
	}

	for _, bad := range []any{
		"not-an-array",
		[]any{map[string]any{"claim_id": "c1", "text": "t", "doc_id": "d1", "locator": "p1", "relation": "supports", "file_id": "secret"}},
		[]any{map[string]any{"claim_id": "c1", "text": "t", "doc_id": "d1", "locator": "p1", "relation": "supports", "url": "https://evil.example"}},
		[]any{map[string]any{"claim_id": "c1", "text": "See https://evil.example", "doc_id": "d1", "locator": "p1", "relation": "supports"}},
		[]any{map[string]any{"claim_id": "c1", "text": "javascript:alert(1)", "doc_id": "d1", "locator": "p1", "relation": "supports"}},
		[]any{map[string]any{"claim_id": "c1", "text": "t", "doc_id": "d1", "locator": "p1", "relation": "supports", "ref_index": 0}},
		[]any{map[string]any{"claim_id": "c1", "text": strings.Repeat("x", DefaultExecutionEventLimits.MaxEventBytes+1), "doc_id": "d1", "locator": "p1", "relation": "supports"}},
	} {
		candidate := baseEvent(bad)
		if err := validateExecutionEventV2(candidate, candidate.ExecutionID); err == nil {
			t.Fatalf("unsafe/oversized claim_evidence accepted: %#v", bad)
		}
	}

	// Combined text (~8KB) + claim_evidence (~10KB) exceeds 16KB MaxEventBytes even
	// though each field individually fits within its own ceiling.
	largeText := strings.Repeat("a", 8192)
	largeDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(largeText)))
	combinedClaims := make([]any, 0, 10)
	for i := 0; i < 10; i++ {
		combinedClaims = append(combinedClaims, map[string]any{
			"claim_id": fmt.Sprintf("c-%d", i),
			"text":     strings.Repeat("b", 1000),
			"doc_id":   "doc-1",
			"version":  "v1",
			"locator":  fmt.Sprintf("sec. %d", i+1),
			"relation": "supports",
		})
	}
	oversizedCombined := ExecutionEventV2{
		SchemaVersion: 2,
		EventID:       "event-claim-combined",
		ExecutionID:   "turn-1",
		Seq:           3,
		Type:          "message.completed",
		Status:        "succeeded",
		OccurredAt:    time.Now().UTC().Format(time.RFC3339Nano),
		Source:        "message",
		SpanID:        "root",
		Attempt:       1,
		Summary:       ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
		PublicPayload: map[string]any{
			"output_revision": float64(1), "message_id": "msg-assistant-1", "source_message_id": "msg-assistant-1",
			"base_offset": float64(0), "offset": float64(len([]rune(largeText))), "total_length": float64(len([]rune(largeText))),
			"chunk_index": float64(0), "chunk_count": float64(1), "content_sha256": largeDigest, "text": largeText,
			"claim_evidence": combinedClaims,
		},
	}
	if err := validateExecutionEventV2(oversizedCombined, oversizedCombined.ExecutionID); err == nil {
		t.Fatal("combined text + claim_evidence exceeding MaxEventBytes was accepted")
	}
}

func TestExecutionRuntimeV2ClaimEvidenceFixturesMatchSharedContract(t *testing.T) {
	path := filepath.Join(
		"..", "..", "..", "..", "docs", "reference",
		"execution-runtime.v2.fixtures.json",
	)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared execution runtime fixture: %v", err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("decode shared execution runtime fixture: %v", err)
	}

	rawRefEvent, ok := fixtures["claim_evidence_reference_event"]
	if !ok || len(bytes.TrimSpace(rawRefEvent)) == 0 {
		t.Fatal("shared fixture missing claim_evidence_reference_event")
	}
	if err := validateRawExecutionClaimEvidenceRefV2(rawRefEvent); err != nil {
		t.Fatalf("raw claim_evidence_reference_event failed strict C3 check: %v", err)
	}
	var refEvent ExecutionEventV2
	if err := json.Unmarshal(rawRefEvent, &refEvent); err != nil {
		t.Fatalf("unmarshal claim_evidence_reference_event: %v", err)
	}
	if err := validateExecutionEventV2(refEvent, refEvent.ExecutionID); err != nil {
		t.Fatalf("validateExecutionEventV2(claim_evidence_reference_event): %v", err)
	}
	if _, hasInline := refEvent.PublicPayload["claim_evidence"]; hasInline {
		t.Fatal("claim_evidence_reference_event must not embed inline claim_evidence")
	}
	refState, err := ExtractExecutionClaimEvidenceStateV2(refEvent)
	if err != nil || refState == nil || refState.State != citation.C3DeliveryReference || refState.Ref == nil {
		t.Fatalf("unexpected reference C3 state: state=%#v err=%v", refState, err)
	}
	if refState.Ref.ID != "art-s5-001" ||
		refState.Ref.VerificationID != "ver-s5-001" ||
		refState.Ref.AnswerIdentity.Kind != "v2" ||
		refState.Ref.AnswerIdentity.ExecutionID != "exec-s5-001" ||
		refState.Ref.AnswerIdentity.MessageID != "msg-s5-001" ||
		refState.Ref.AnswerIdentity.OutputRevision == nil ||
		*refState.Ref.AnswerIdentity.OutputRevision != 1 ||
		refState.Ref.ClaimCount != 6 ||
		refState.Ref.RowCount != 4 ||
		refState.Ref.SizeBytes != 6949 {
		t.Fatalf("unexpected claim_evidence_ref fields: %#v", refState.Ref)
	}

	rawUnavailableEvent, ok := fixtures["claim_evidence_unavailable_event"]
	if !ok || len(bytes.TrimSpace(rawUnavailableEvent)) == 0 {
		t.Fatal("shared fixture missing claim_evidence_unavailable_event")
	}
	var unavailableEvent ExecutionEventV2
	if err := json.Unmarshal(rawUnavailableEvent, &unavailableEvent); err != nil {
		t.Fatalf("unmarshal claim_evidence_unavailable_event: %v", err)
	}
	if err := validateExecutionEventV2(unavailableEvent, unavailableEvent.ExecutionID); err != nil {
		t.Fatalf("validateExecutionEventV2(claim_evidence_unavailable_event): %v", err)
	}
	if _, hasInline := unavailableEvent.PublicPayload["claim_evidence"]; hasInline {
		t.Fatal("claim_evidence_unavailable_event must not embed inline claim_evidence")
	}
	if _, hasRef := unavailableEvent.PublicPayload["claim_evidence_ref"]; hasRef {
		t.Fatal("claim_evidence_unavailable_event must not include claim_evidence_ref")
	}
	unavailableState, err := ExtractExecutionClaimEvidenceStateV2(unavailableEvent)
	if err != nil || unavailableState == nil ||
		unavailableState.State != citation.C3DeliveryUnavailable ||
		unavailableState.Ref != nil ||
		unavailableState.UnavailableReason == nil ||
		*unavailableState.UnavailableReason != "artifact_expired" {
		t.Fatalf("unexpected unavailable C3 state: state=%#v err=%v", unavailableState, err)
	}
}

func TestExecutionRuntimeV2SnapshotSupportsClaimEvidenceFields(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "test-service-token")
	validRefJSON := `{"kind":"artifact","id":"art-c3-snap-1","artifact_type":"claim_evidence","schema_version":2,"answer_identity":{"kind":"v2","execution_id":"turn-c3-snap","message_id":"msg-snap-1","output_revision":1,"answer_sha256":"` + strings.Repeat("a", 64) + `"},"verification_id":"20261223T060819Z-ver-cb406515","view_id":"view-912f8d935e840f9b","claim_count":3,"row_count":4,"size_bytes":512,"content_sha256":"` + strings.Repeat("b", 64) + `"}`
	basePrefix := `{"schema_version":2,"execution_id":"turn-c3-snap","agent_slug":"knowledge","status":"succeeded","latest_seq":10,"output_revision":1,"output_offset":42,"operation_revision":0,"operations":[],"tracking_health":"healthy","active_span_ids":[],"todo_declared":false,"todos":[],"results":[],"targets":[],"failed_work_unit_ids":[],"warnings":[],"input_required":null,"context_stage":null,"terminal":{"status":"succeeded","event_id":"evt-10","result_revision":1},`

	t.Run("accepts null C3 fields emitted by Bot", func(t *testing.T) {
		body := basePrefix + `"claim_evidence_ref":null,"claim_evidence_state":null,"claim_evidence_unavailable_reason":null}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		client := &Client{http: server.Client(), baseURL: server.URL}
		proj, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-c3-snap")
		if err != nil {
			t.Fatalf("null C3 snapshot rejected: %v", err)
		}
		if proj.ClaimEvidenceState != nil || proj.ClaimEvidenceRef != nil || proj.ClaimEvidenceUnavailableReason != nil {
			t.Fatalf("expected nil C3 fields, got %#v", proj)
		}
	})

	t.Run("accepts reference state with matching v2 EvidenceRef", func(t *testing.T) {
		body := basePrefix + `"claim_evidence_ref":` + validRefJSON + `,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		client := &Client{http: server.Client(), baseURL: server.URL}
		proj, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-c3-snap")
		if err != nil {
			t.Fatalf("reference C3 snapshot rejected: %v", err)
		}
		if proj.ClaimEvidenceState == nil || *proj.ClaimEvidenceState != citation.C3DeliveryReference || proj.ClaimEvidenceRef == nil || proj.ClaimEvidenceRef.ID != "art-c3-snap-1" {
			t.Fatalf("unexpected reference C3 projection: %#v", proj)
		}
	})

	t.Run("accepts unavailable state with safe reason", func(t *testing.T) {
		body := basePrefix + `"claim_evidence_ref":null,"claim_evidence_state":"unavailable","claim_evidence_unavailable_reason":"claim_evidence_store_unavailable"}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		client := &Client{http: server.Client(), baseURL: server.URL}
		proj, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-c3-snap")
		if err != nil {
			t.Fatalf("unavailable C3 snapshot rejected: %v", err)
		}
		if proj.ClaimEvidenceState == nil || *proj.ClaimEvidenceState != citation.C3DeliveryUnavailable || proj.ClaimEvidenceUnavailableReason == nil || *proj.ClaimEvidenceUnavailableReason != "claim_evidence_store_unavailable" {
			t.Fatalf("unexpected unavailable C3 projection: %#v", proj)
		}
	})

	invalidCases := []struct {
		name string
		tail string
	}{
		{
			name: "ref without state",
			tail: `"claim_evidence_ref":` + validRefJSON + `,"claim_evidence_state":null,"claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "reference missing ref",
			tail: `"claim_evidence_ref":null,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "reference with unavailable reason",
			tail: `"claim_evidence_ref":` + validRefJSON + `,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":"stale"}`,
		},
		{
			name: "reference execution mismatch",
			tail: `"claim_evidence_ref":` + strings.Replace(validRefJSON, `"turn-c3-snap"`, `"turn-other"`, 1) + `,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "reference non_v2 identity",
			tail: `"claim_evidence_ref":{"kind":"artifact","id":"art-c3-snap-1","artifact_type":"claim_evidence","schema_version":2,"answer_identity":{"kind":"non_v2","answer_id":"ans-1","answer_sha256":"` + strings.Repeat("a", 64) + `"},"verification_id":"ver-1","view_id":"view-1","claim_count":1,"row_count":1,"size_bytes":64,"content_sha256":"` + strings.Repeat("b", 64) + `"},"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "reference future output revision",
			tail: `"claim_evidence_ref":` + strings.Replace(validRefJSON, `"output_revision":1`, `"output_revision":2`, 1) + `,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "unavailable with ref",
			tail: `"claim_evidence_ref":` + validRefJSON + `,"claim_evidence_state":"unavailable","claim_evidence_unavailable_reason":"expired"}`,
		},
		{
			name: "unavailable blank reason",
			tail: `"claim_evidence_ref":null,"claim_evidence_state":"unavailable","claim_evidence_unavailable_reason":"   "}`,
		},
		{
			name: "unavailable unsafe url reason",
			tail: `"claim_evidence_ref":null,"claim_evidence_state":"unavailable","claim_evidence_unavailable_reason":"https://evil.example/leak"}`,
		},
		{
			name: "unknown state value",
			tail: `"claim_evidence_ref":null,"claim_evidence_state":"inline","claim_evidence_unavailable_reason":null}`,
		},
		{
			name: "unknown nested field in ref",
			tail: `"claim_evidence_ref":` + strings.Replace(validRefJSON, `"artifact_type":"claim_evidence"`, `"artifact_type":"claim_evidence","extra":"x"`, 1) + `,"claim_evidence_state":"reference","claim_evidence_unavailable_reason":null}`,
		},
	}
	for _, tc := range invalidCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(basePrefix + tc.tail))
			}))
			defer server.Close()
			client := &Client{http: server.Client(), baseURL: server.URL}
			if _, _, err := client.GetExecutionSnapshotV2(context.Background(), "alice", "turn-c3-snap"); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestExecutionRuntimeV2AllowsDerivedCitationExpansionPastWireLimit(t *testing.T) {
	// A wire message.completed event <= 16 KiB carrying 15 raw references plus
	// claim_evidence_ref expands beyond 16 KiB once Web derives citation presentation
	// runs and resolver links; the 16 KiB wire bound must govern raw incoming bytes,
	// not Web's own post-normalization citation expansion (independently bounded at 64 KiB).
	text := strings.Repeat("a", 5000)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	refs := make([]any, 0, 15)
	for i := 0; i < 15; i++ {
		refs = append(refs, map[string]any{
			"title": fmt.Sprintf("doc-%02d", i+1),
			"au":    "Liu, YT; Wang, J; Liu, B; Xu, ZY",
			"ti":    fmt.Sprintf("Dynamic regulation of DNA methylation and histone modifications in drought stress %d", i+1),
			"so":    "JOURNAL OF INTEGRATIVE PLANT BIOLOGY",
			"vl":    "64",
			"bp":    "2252",
			"ep":    "2274",
			"py":    "2022",
			"di":    fmt.Sprintf("10.1111/jipb.%05d", 13368+i),
			"pm":    fmt.Sprintf("%d", 36149776+i),
		})
	}
	event := ExecutionEventV2{
		SchemaVersion: 2,
		EventID:       "event-c3-refs-expand",
		ExecutionID:   "turn-c3-expand",
		Seq:           46,
		Type:          "message.completed",
		Status:        "succeeded",
		OccurredAt:    time.Now().UTC().Format(time.RFC3339Nano),
		Source:        "message",
		SpanID:        "root",
		Attempt:       1,
		Summary:       ExecutionSafeSummaryV2{Key: "message.completed", Text: "Answer completed"},
		PublicPayload: map[string]any{
			"output_revision":      float64(1),
			"message_id":           "msg-assistant-1",
			"source_message_id":    "msg-assistant-1",
			"base_offset":          float64(0),
			"offset":               float64(len(text)),
			"total_length":         float64(len(text)),
			"chunk_index":          float64(0),
			"chunk_count":          float64(1),
			"content_sha256":       digest,
			"text":                 text,
			"references":           refs,
			"claim_evidence_state": "reference",
			"claim_evidence_ref": map[string]any{
				"kind":           "artifact",
				"id":             "art-expand-1",
				"artifact_type":  "claim_evidence",
				"schema_version": float64(2),
				"answer_identity": map[string]any{
					"kind":            "v2",
					"execution_id":    "turn-c3-expand",
					"message_id":      "msg-assistant-1",
					"output_revision": float64(1),
					"answer_sha256":   digest,
				},
				"verification_id": "20261223T084445Z-ver-8885d2d9",
				"view_id":         "view-expand-1",
				"claim_count":     float64(76),
				"row_count":       float64(1064),
				"size_bytes":      float64(904095),
				"content_sha256":  strings.Repeat("b", 64),
			},
		},
	}
	rawWire, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal raw event: %v", err)
	}
	if len(rawWire) > DefaultExecutionEventLimits.MaxEventBytes {
		t.Fatalf("test fixture wire size %d exceeds %d", len(rawWire), DefaultExecutionEventLimits.MaxEventBytes)
	}
	if err := validateExecutionEventV2(event, event.ExecutionID); err != nil {
		t.Fatalf("valid <=16KiB wire event with 15 references rejected: %v", err)
	}
	expanded, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal expanded event: %v", err)
	}
	if len(expanded) <= DefaultExecutionEventLimits.MaxEventBytes {
		t.Fatalf("expected derived citation expansion > %d bytes, got %d", DefaultExecutionEventLimits.MaxEventBytes, len(expanded))
	}

	// Raw wire event exceeding 16 KiB must still be rejected.
	oversized := event
	oversized.PublicPayload = maps.Clone(event.PublicPayload)
	oversized.PublicPayload["references"] = refs
	oversizedText := strings.Repeat("z", 8192)
	oversizedDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(oversizedText)))
	oversized.PublicPayload["text"] = oversizedText
	oversized.PublicPayload["offset"] = float64(len(oversizedText))
	oversized.PublicPayload["total_length"] = float64(len(oversizedText))
	oversized.PublicPayload["content_sha256"] = oversizedDigest
	oversizedRefs := make([]any, 0, 40)
	for i := 0; i < 40; i++ {
		oversizedRefs = append(oversizedRefs, refs[i%len(refs)])
	}
	oversized.PublicPayload["references"] = oversizedRefs
	if err := validateExecutionEventV2(oversized, oversized.ExecutionID); err == nil {
		t.Fatal("expected raw >16KiB wire event to be rejected")
	}
}
