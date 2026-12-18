package api_service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
)

type fakeStreamExecutionEventClient struct {
	streamBody string
	streamErr  error
}

func (f *fakeStreamExecutionEventClient) GetRunEvents(context.Context, string, int64, int) (*rxBot.ExecutionEventPageV1, error) {
	return &rxBot.ExecutionEventPageV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) GetRunEventProjection(context.Context, string) (*rxBot.RunEventProjectionV1, error) {
	return &rxBot.RunEventProjectionV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) GetRunEvent(context.Context, string, string) (*rxBot.ExecutionEventV1, error) {
	return &rxBot.ExecutionEventV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) OpenRunEventStream(context.Context, string, int64) (io.ReadCloser, rxBot.ResponseMeta, error) {
	if f.streamErr != nil {
		return nil, rxBot.ResponseMeta{}, f.streamErr
	}
	return io.NopCloser(strings.NewReader(f.streamBody)), rxBot.ResponseMeta{}, nil
}

func (f *fakeStreamExecutionEventClient) GetExecutionEvents(context.Context, string, int64, int) (*rxBot.ExecutionEventPageV1, error) {
	return &rxBot.ExecutionEventPageV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) GetExecutionEventProjection(context.Context, string) (*rxBot.RunEventProjectionV1, error) {
	return &rxBot.RunEventProjectionV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) GetExecutionEvent(context.Context, string, string) (*rxBot.ExecutionEventV1, error) {
	return &rxBot.ExecutionEventV1{SchemaVersion: 1}, nil
}

func (f *fakeStreamExecutionEventClient) OpenExecutionEventStream(context.Context, string, int64) (io.ReadCloser, rxBot.ResponseMeta, error) {
	if f.streamErr != nil {
		return nil, rxBot.ResponseMeta{}, f.streamErr
	}
	return io.NopCloser(strings.NewReader(f.streamBody)), rxBot.ResponseMeta{}, nil
}

func TestQueryStreamNormalizesAndRedactsClaimEvidenceFrames(t *testing.T) {
	gdb := setupExpertTestDB(t)
	if err := gdb.AutoMigrate(
		&model.QuestionAgentExecutionAdmission{},
		&model.ConversationTurnV2{},
		&model.ConversationTurnSequenceV2{},
		&model.ConversationMessageV2{},
		&model.QuestionAgentExecutionOutbox{},
		&model.QuestionAgentExecutionEventV2{},
	); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'KnowledgeAgent')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('admin', '1'), ('admin', '2')`).Error; err != nil {
		t.Fatal(err)
	}
	oldConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true}
	t.Cleanup(func() { rxBot.BotConfig = oldConfig })

	streamBody := strings.Join([]string{
		`event: RunStarted` + "\n" + `data: {"type":"RunStarted","run_id":"run-qs-1"}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.references","value":{"doc_list":[{"title":"Plant Study","di":"10.1000/plant"}]}}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.claim_evidence","value":{"claim_evidence":[{"claim_id":"c1","claim_text":"Claim A","doc_id":"doc-1","locator":"sec. 1","relation":"supports","evidence_excerpt":"Private excerpt","ref_index":1},{"claim_id":"c1","text":"Claim A","doc_id":"doc-1","locator":"sec. 1","relation":"supports","evidence_excerpt":"Private excerpt"}]}}`,
		`event: RunFinished` + "\n" + `data: {"type":"RunFinished","run_id":"run-qs-1"}`,
		"",
	}, "\n\n")

	svc := &Service{eventClient: &fakeStreamExecutionEventClient{streamBody: streamBody}}
	var frames [][]byte
	_, err := svc.QueryStream(context.Background(), "alice", QueryInput{
		Query: "plant drought?", Mode: "expert", Tool: "KnowledgeAgent", ClientTurnID: "turn-qs-claim-ok",
	}, nil, func(frame []byte) error {
		frames = append(frames, append([]byte(nil), frame...))
		return nil
	})
	if err != nil {
		t.Fatalf("QueryStream failed: %v", err)
	}
	if len(frames) != 4 {
		t.Fatalf("frames len = %d, want 4", len(frames))
	}
	if bytes.Contains(frames[2], []byte("Private excerpt")) || !bytes.Contains(frames[2], []byte(`"excerpt_redacted":true`)) {
		t.Fatalf("claim_evidence frame not redacted: %s", frames[2])
	}
	ev, ok := rxBot.ParseAGUIFrame(frames[2])
	if !ok {
		t.Fatal("normalized claim_evidence frame did not parse")
	}
	var parsed struct {
		ClaimEvidence []struct {
			ClaimID         string `json:"claim_id"`
			Text            string `json:"text"`
			ExcerptRedacted bool   `json:"excerpt_redacted"`
		} `json:"claim_evidence"`
	}
	if err := json.Unmarshal(ev.Data["value"], &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.ClaimEvidence) != 1 || parsed.ClaimEvidence[0].Text != "Claim A" || !parsed.ClaimEvidence[0].ExcerptRedacted {
		t.Fatalf("unexpected parsed claim_evidence: %#v", parsed.ClaimEvidence)
	}
}

func TestQueryStreamFailsClosedOnMalformedClaimEvidenceFrame(t *testing.T) {
	gdb := setupExpertTestDB(t)
	if err := gdb.AutoMigrate(
		&model.QuestionAgentExecutionAdmission{},
		&model.ConversationTurnV2{},
		&model.ConversationTurnSequenceV2{},
		&model.ConversationMessageV2{},
		&model.QuestionAgentExecutionOutbox{},
		&model.QuestionAgentExecutionEventV2{},
	); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO tool_names (id, tool_name) VALUES (1, 'ChatAgent'), (2, 'KnowledgeAgent')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO user_tool_names (code, tool_id) VALUES ('admin', '1'), ('admin', '2')`).Error; err != nil {
		t.Fatal(err)
	}
	oldConfig := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{ProxyEnabled: true}
	t.Cleanup(func() { rxBot.BotConfig = oldConfig })

	streamBody := strings.Join([]string{
		`event: RunStarted` + "\n" + `data: {"type":"RunStarted","run_id":"run-qs-bad"}`,
		`event: Custom` + "\n" + `data: {"type":"Custom","name":"phyto.claim_evidence","value":{"claim_evidence":"not-an-array"}}`,
		"",
	}, "\n\n")

	svc := &Service{eventClient: &fakeStreamExecutionEventClient{streamBody: streamBody}}
	var frames [][]byte
	_, err := svc.QueryStream(context.Background(), "alice", QueryInput{
		Query: "plant drought?", Mode: "expert", Tool: "KnowledgeAgent", ClientTurnID: "turn-qs-claim-bad",
	}, nil, func(frame []byte) error {
		frames = append(frames, append([]byte(nil), frame...))
		return nil
	})
	if err == nil {
		t.Fatal("expected error for malformed phyto.claim_evidence frame")
	}
	if len(frames) != 1 {
		t.Fatalf("malformed frame must not be forwarded; forwarded %d frames", len(frames))
	}
	var ledger model.ReliabilityLedgerRecord
	if err := gdb.Where("execution_id = ?", "turn-qs-claim-bad").Take(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if ledger.DeliveryOutcome != ReliabilityDeliveryDegraded {
		t.Fatalf("delivery_outcome = %q, want %q", ledger.DeliveryOutcome, ReliabilityDeliveryDegraded)
	}
}
