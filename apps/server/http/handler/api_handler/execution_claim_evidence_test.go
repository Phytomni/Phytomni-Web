package api_handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/citation"
	"phytomni-server/common/i18n"
	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"
	"phytomni-server/service/api_service"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func readHandlerVendoredC3Fixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "external", "bot", "testdata", "head", "claim-evidence", "v2", "fixtures", "valid", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return raw
}

func TestExecutionTargetContentClaimEvidenceProxy(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "handler-test-token")
	t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")

	rawInv := readHandlerVendoredC3Fixture(t, "evidence_page_inventory.json")
	rawRenew := readHandlerVendoredC3Fixture(t, "view_renewal_v2.json")
	streamBody := `{"canonical":"ok"}`
	wantSHA := strings.Repeat("a", 64)
	var seenOwner string
	var seenView string
	revoked := false
	tamperPage := false
	badHeader := false
	crossExec := false

	fakeBot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Token") != "handler-test-token" {
			http.Error(w, `{"error":{"type":"auth","code":401,"message":"unauthorized"}}`, http.StatusUnauthorized)
			return
		}
		seenOwner = r.Header.Get("X-Phyto-Owner")
		if r.URL.Path == "/v2/executions/exec-s5-001/targets/artifact/art-s5-001" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"exec-s5-001","target":{"kind":"artifact","id":"art-s5-001"},"resolution":"authorized","delivery_available":true,"name":"claim-evidence.json","media_type":"application/json","size_bytes":18}`))
			return
		}
		if r.URL.Path == "/v2/executions/exec-s5-001/targets/artifact/art-s5-001/content" {
			seenView = r.URL.Query().Get("view")
			if revoked && seenView == "inventory" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"type":"claim_evidence","code":403,"message":"claim_view_authorization_changed"}}`))
				return
			}
			switch seenView {
			case "inventory":
				w.Header().Set("Content-Type", "application/json")
				if badHeader {
					w.Header().Set("X-Claim-Evidence-Sha256", strings.Repeat("f", 64))
				}
				if tamperPage {
					tampered := strings.Replace(string(rawInv), "OsSYN1 boosts stem length.", "TAMPERED", 1)
					_, _ = w.Write([]byte(tampered))
					return
				}
				if crossExec {
					body := strings.Replace(string(rawInv), `"execution_id": "exec-s5-001"`, `"execution_id": "exec-other"`, 1)
					_, _ = w.Write([]byte(body))
					return
				}
				_, _ = w.Write(rawInv)
			case "renew":
				w.Header().Set("Content-Type", "application/json")
				if badHeader {
					w.Header().Set("X-Claim-Evidence-View-Id", "view-wrong")
				}
				if crossExec {
					body := strings.Replace(string(rawRenew), `"execution_id": "exec-s5-001"`, `"execution_id": "exec-other"`, 1)
					_, _ = w.Write([]byte(body))
					return
				}
				_, _ = w.Write(rawRenew)
			default:
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
				w.Header().Set("X-Claim-Evidence-Sha256", wantSHA)
				w.Header().Set("X-Claim-Evidence-View-Id", "view-s5-owner")
				_, _ = w.Write([]byte(streamBody))
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer fakeBot.Close()

	prevCfg := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{BaseURL: fakeBot.URL, ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = prevCfg })

	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := gdb.AutoMigrate(&model.QuestionAgentExecutionAdmission{}); err != nil {
		t.Fatal(err)
	}
	runID := "run-handler-s5"
	now := time.Now().UTC()
	if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: "exec-s5-001", RequestFingerprint: strings.Repeat("d", 64),
		FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	db.Set("phytomni-server", gdb)

	call := func(authUser, kind, targetPath string) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, targetPath, nil)
		c.Request.Header.Set("X-Phyto-Owner", "alice")
		c.Params = gin.Params{
			{Key: "execution_id", Value: "exec-s5-001"},
			{Key: "kind", Value: kind},
			{Key: "target_id", Value: "art-s5-001"},
		}
		c.Set("username", authUser)
		i18n.Localize()(c)
		NewHandler().ExecutionTargetContent(c)
		return w
	}

	// Cross-account download, paging, and renewal rejected even with spoofed query/header owner.
	for _, path := range []string{
		"/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?owner=alice",
		"/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory&owner=alice",
		"/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=renew&owner=alice",
	} {
		if w := call("mallory", "artifact", path); w.Code != http.StatusNotFound {
			t.Fatalf("mallory %s status=%d body=%s", path, w.Code, w.Body.String())
		}
	}

	// Invalid query combinations rejected with 400.
	for _, bad := range []struct {
		kind string
		path string
	}{
		{"artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory&claim_id=c1"},
		{"artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=detail"},
		{"artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=renew&page_size=5"},
		{"report", "/api/v1/executions/exec-s5-001/targets/report/art-s5-001/content?view=inventory"},
		{"artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?page_size=2"},
	} {
		if w := call("alice", bad.kind, bad.path); w.Code != http.StatusBadRequest {
			t.Fatalf("bad query %s status=%d body=%s", bad.path, w.Code, w.Body.String())
		}
	}

	// Authorized streaming download forwards C3 digest/view headers.
	streamResp := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content")
	if streamResp.Code != http.StatusOK || streamResp.Body.String() != streamBody ||
		streamResp.Header().Get("X-Claim-Evidence-Sha256") != wantSHA ||
		streamResp.Header().Get("X-Claim-Evidence-View-Id") != "view-s5-owner" ||
		streamResp.Header().Get("Cache-Control") != "private, no-store" ||
		seenOwner != "alice" {
		t.Fatalf("stream resp code=%d headers=%v body=%s", streamResp.Code, streamResp.Header(), streamResp.Body.String())
	}

	// Authorized inventory paging succeeds and returns untouched validated bytes and integrity headers.
	invResp := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory&page_size=2")
	if invResp.Code != http.StatusOK || invResp.Body.String() != string(rawInv) ||
		invResp.Header().Get("Cache-Control") != "private, no-store" ||
		invResp.Header().Get("X-Claim-Evidence-Sha256") != "de1ea2fa76ea3df1fe302cbcecc016e21a4c813f337ff6d52a6f0bf85a547533" ||
		invResp.Header().Get("X-Claim-Evidence-View-Id") != "view-s5-owner" {
		t.Fatalf("inventory resp code=%d headers=%v body=%s", invResp.Code, invResp.Header(), invResp.Body.String())
	}

	// Tampered page_sha256 fails closed with 502.
	tamperPage = true
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory"); w.Code != http.StatusBadGateway {
		t.Fatalf("tampered page status=%d body=%s", w.Code, w.Body.String())
	}
	tamperPage = false

	// Header digest/view mismatch and cross-execution payloads fail closed with 502.
	badHeader = true
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory"); w.Code != http.StatusBadGateway {
		t.Fatalf("inventory bad header status=%d body=%s", w.Code, w.Body.String())
	}
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=renew"); w.Code != http.StatusBadGateway {
		t.Fatalf("renew bad header status=%d body=%s", w.Code, w.Body.String())
	}
	badHeader = false
	crossExec = true
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory"); w.Code != http.StatusBadGateway {
		t.Fatalf("inventory cross-execution status=%d body=%s", w.Code, w.Body.String())
	}
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=renew"); w.Code != http.StatusBadGateway {
		t.Fatalf("renew cross-execution status=%d body=%s", w.Code, w.Body.String())
	}
	crossExec = false

	// Permission-revoked replay returns 403; renewal returns renewed view reference.
	revoked = true
	if w := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=inventory"); w.Code != http.StatusForbidden {
		t.Fatalf("revoked replay status=%d body=%s", w.Code, w.Body.String())
	}
	renewResp := call("alice", "artifact", "/api/v1/executions/exec-s5-001/targets/artifact/art-s5-001/content?view=renew")
	if renewResp.Code != http.StatusOK || renewResp.Body.String() != string(rawRenew) ||
		renewResp.Header().Get("X-Claim-Evidence-Sha256") != "de1ea2fa76ea3df1fe302cbcecc016e21a4c813f337ff6d52a6f0bf85a547533" ||
		renewResp.Header().Get("X-Claim-Evidence-View-Id") != "view-s5-redacted" {
		t.Fatalf("renew resp code=%d headers=%v body=%s", renewResp.Code, renewResp.Header(), renewResp.Body.String())
	}
}

func TestExecutionClaimEvidenceExportHandler(t *testing.T) {
	t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "handler-export-token")
	t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")

	rawFixture := readHandlerVendoredC3Fixture(t, "s5_contradict_and_unsupported_bundle.json")
	bundle, err := citation.DecodeEvidenceBundle(rawFixture)
	if err != nil {
		t.Fatalf("decode fixture bundle: %v", err)
	}
	canon, err := citation.CanonicalC3(bundle)
	if err != nil {
		t.Fatalf("canonicalize fixture bundle: %v", err)
	}
	sum := sha256.Sum256(canon)
	bundleSHA := hex.EncodeToString(sum[:])
	execID := bundle.AnswerIdentity.ExecutionID
	msgID := bundle.AnswerIdentity.MessageID
	rev := *bundle.AnswerIdentity.OutputRevision
	ansSHA := bundle.AnswerIdentity.AnswerSHA256
	ref := citation.EvidenceRef{
		Kind:           "artifact",
		ID:             "art-s5-001",
		ArtifactType:   "claim_evidence",
		SchemaVersion:  2,
		AnswerIdentity: bundle.AnswerIdentity,
		VerificationID: bundle.VerificationID,
		ViewID:         "view-export-handler",
		ClaimCount:     bundle.ClaimCount,
		RowCount:       bundle.RowCount,
		SizeBytes:      int64(len(canon)),
		ContentSHA256:  bundleSHA,
	}

	revoked := false
	fakeBot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Phyto-Owner") != "alice" {
			http.Error(w, `{"error":{"type":"auth","code":403,"message":"forbidden"}}`, http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v2/executions/"+execID+"/targets/artifact/"+ref.ID {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"` + execID + `","target":{"kind":"artifact","id":"` + ref.ID + `"},"resolution":"authorized","delivery_available":true,"name":"claim-evidence.json","media_type":"application/json","size_bytes":10}`))
			return
		}
		if r.URL.Path == "/v2/executions/"+execID+"/targets/artifact/"+ref.ID+"/content" {
			if revoked {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"type":"claim_evidence","code":403,"message":"claim_view_authorization_changed"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
			w.Header().Set("X-Claim-Evidence-Sha256", bundleSHA)
			w.Header().Set("X-Claim-Evidence-View-Id", ref.ViewID)
			_, _ = w.Write(canon)
			return
		}
		http.NotFound(w, r)
	}))
	defer fakeBot.Close()

	prevCfg := rxBot.BotConfig
	rxBot.BotConfig = &rxBot.Config{BaseURL: fakeBot.URL, ProxyEnabled: true, TimeoutSeconds: 5}
	t.Cleanup(func() { rxBot.BotConfig = prevCfg })

	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := gdb.AutoMigrate(
		&model.QuestionAgentExecutionAdmission{},
		&model.QuestionAgentExecutionEventV2{},
		&model.ConversationMessageV2{},
	); err != nil {
		t.Fatal(err)
	}
	runID := "run-export-handler"
	now := time.Now().UTC()
	if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: execID, RequestFingerprint: strings.Repeat("e", 64),
		FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	recBytes, err := citation.MarshalJSONNoEscape(api_service.C3MessageClaimEvidenceRecord{
		SchemaVersion:    2,
		OutputRevision:   rev,
		AnswerSHA256:     ansSHA,
		DeliveryState:    citation.C3DeliveryReference,
		ClaimEvidenceRef: &ref,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.ConversationMessageV2{
		MessageID: msgID, UserName: "alice", DialogueID: "dlg-h-1", MessageIndex: 1,
		ExecutionID: execID, SourceMessageID: msgID, MessageType: "assistant", Role: "assistant",
		Visibility: "user", ContentRevision: rev, ContentSHA256: ansSHA, Content: "answer",
		ClaimEvidenceJSON: string(recBytes), Status: "complete", OccurredAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	eventRaw, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"execution_id":   execID,
		"event_id":       "evt-h-1",
		"seq":            1,
		"type":           "message.completed",
		"source":         "bot",
		"occurred_at":    now.Format(time.RFC3339),
		"trace_id":       "trace-h-1",
		"public_payload": map[string]any{
			"message_id":           msgID,
			"output_revision":      rev,
			"content_sha256":       ansSHA,
			"chunk_index":          0,
			"chunk_count":          1,
			"claim_evidence_state": citation.C3DeliveryReference,
			"claim_evidence_ref":   ref,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
		UserName: "alice", ExecutionID: execID, EventID: "evt-h-1", Seq: 1,
		EventType: "message.completed", EventJSON: string(eventRaw), CreatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	db.Set("phytomni-server", gdb)

	call := func(authUser string, hasAuth bool, targetPath string) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, targetPath, nil)
		c.Request.Header.Set("X-Phyto-Owner", "alice")
		c.Params = gin.Params{{Key: "execution_id", Value: execID}}
		if hasAuth {
			c.Set("username", authUser)
		}
		i18n.Localize()(c)
		NewHandler().ExecutionClaimEvidenceExport(c)
		return w
	}

	// Unauthenticated request rejected with 401.
	if w := call("", false, "/api/v1/executions/"+execID+"/claim-evidence/export"); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d body=%s", w.Code, w.Body.String())
	}
	// Cross-account request rejected with 404 even with spoofed owner query/header.
	if w := call("mallory", true, "/api/v1/executions/"+execID+"/claim-evidence/export?owner=alice"); w.Code != http.StatusNotFound {
		t.Fatalf("mallory status=%d body=%s", w.Code, w.Body.String())
	}
	// Invalid query values rejected with 400.
	if w := call("alice", true, "/api/v1/executions/"+execID+"/claim-evidence/export?scope=invalid"); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid scope status=%d body=%s", w.Code, w.Body.String())
	}
	if w := call("alice", true, "/api/v1/executions/"+execID+"/claim-evidence/export?output_revision=-1"); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid rev status=%d body=%s", w.Code, w.Body.String())
	}
	// Revoked upstream view rejected with 403 and no NDJSON leaked.
	revoked = true
	if w := call("alice", true, "/api/v1/executions/"+execID+"/claim-evidence/export"); w.Code != http.StatusForbidden {
		t.Fatalf("revoked status=%d body=%s", w.Code, w.Body.String())
	}
	revoked = false

	// Authorized dual-provenance export streams valid NDJSON with hardened headers.
	resp := call("alice", true, "/api/v1/executions/"+execID+"/claim-evidence/export?scope=both")
	if resp.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Content-Type"); got != "application/x-ndjson; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := resp.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := resp.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	records, err := citation.DecodeClaimExportJSONL(resp.Body.Bytes())
	if err != nil {
		t.Fatalf("DecodeClaimExportJSONL failed: %v\nbody:\n%s", err, resp.Body.String())
	}
	if len(records) != 2 || records[0].Header.ProvenanceScope != "stream" || records[1].Header.ProvenanceScope != "history" {
		t.Fatalf("unexpected exported records: %+v", records)
	}

	// Pre-cancelled context must NOT commit HTTP 200 OK with empty body.
	gin.SetMode(gin.TestMode)
	cancelW := httptest.NewRecorder()
	cancelC, _ := gin.CreateTestContext(cancelW)
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelC.Request = httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/claim-evidence/export?scope=both", nil).WithContext(cancelledCtx)
	cancelC.Params = gin.Params{{Key: "execution_id", Value: execID}}
	cancelC.Set("username", "alice")
	i18n.Localize()(cancelC)
	NewHandler().ExecutionClaimEvidenceExport(cancelC)
	if cancelW.Code == http.StatusOK {
		t.Fatalf("pre-cancelled export returned 200 OK (body=%q)", cancelW.Body.String())
	}

	// >1 MiB reference bundle streams cleanly over the HTTP handler without hitting the 1 MiB inline cap.
	largeExec := "exec-http-large-1"
	largeMsg := "msg-http-large-1"
	largeRev := int64(0)
	largeAns := "OsSYN1 regulates stem height."
	largeAnsSum := sha256.Sum256([]byte(largeAns))
	largeAnsSHA := hex.EncodeToString(largeAnsSum[:])
	largeOcc := "occ-hl-1"
	ver := "v1"
	verSrc := "upstream"
	origin := "auto_suggested"
	pad := strings.Repeat("y", 220)
	largeRows := make([]citation.C3ClaimEvidenceRow, 0, 3300)
	for i := 0; i < 3300; i++ {
		docID := fmt.Sprintf("doc-hl-%05d", i)
		loc := fmt.Sprintf("section:results#p%d", i)
		snip := fmt.Sprintf("Row %05d %s", i, pad)
		title := fmt.Sprintf("Paper %05d", i)
		largeRows = append(largeRows, citation.C3ClaimEvidenceRow{
			ClaimID: "claim-hl-1", Text: largeAns, DocID: &docID, Version: &ver, VersionSource: &verSrc,
			Locator: &loc, Relation: "supports", Snippet: &snip, DocTitle: &title, VerificationOrigin: &origin,
			Associations: []citation.C3EvidenceAssociation{{OccurrenceID: &largeOcc, SourceScope: "same_round_other"}},
		})
	}
	largeBundle := citation.EvidenceBundle{
		SchemaVersion: 2,
		AnswerIdentity: citation.C3AnswerIdentity{
			Kind: "v2", ExecutionID: largeExec, MessageID: largeMsg, OutputRevision: &largeRev, AnswerSHA256: largeAnsSHA,
		},
		VerificationID: "ver-hl-1", RecordKind: "initial", ScopeSummary: "Large HTTP stream.",
		InventoryStatus: "complete", VerificationStatus: "complete",
		ClaimCount: 1, RowCount: 3300, MaterialSummary: []citation.C3MaterialSummaryEntry{},
		ClaimInventory: []citation.C3ClaimInventoryItem{{
			ClaimID: "claim-hl-1", Text: largeAns, Qualifiers: []string{}, InTargetScope: true,
			ScopeStatus: "in_scope", CheckStatus: "complete",
			Occurrences: []citation.C3ClaimOccurrence{{
				OccurrenceID: largeOcc, Quote: largeAns, Context: largeAns, Start: 0, End: int64(len([]rune(largeAns))),
				CandidateLocators: []citation.C3CandidateLocator{}, OriginalCitations: []citation.C3OriginalCitationCheck{},
			}},
		}},
		ClaimEvidence: largeRows,
	}
	largeCanon, err := citation.CanonicalC3(largeBundle)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(largeCanon)) <= api_service.MaxInlineClaimEvidenceBytes {
		t.Fatalf("large HTTP bundle size = %d, want > %d", len(largeCanon), api_service.MaxInlineClaimEvidenceBytes)
	}
	largeSum := sha256.Sum256(largeCanon)
	largeSHA := hex.EncodeToString(largeSum[:])
	largeRef := citation.EvidenceRef{
		Kind: "artifact", ID: "art-hl-1", ArtifactType: "claim_evidence", SchemaVersion: 2,
		AnswerIdentity: largeBundle.AnswerIdentity, VerificationID: "ver-hl-1", ViewID: "view-hl-1",
		ClaimCount: 1, RowCount: 3300, SizeBytes: int64(len(largeCanon)), ContentSHA256: largeSHA,
	}
	largeBot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/executions/"+largeExec+"/targets/artifact/art-hl-1" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"` + largeExec + `","target":{"kind":"artifact","id":"art-hl-1"},"resolution":"authorized","delivery_available":true,"name":"claim-evidence.json","media_type":"application/json","size_bytes":` + fmt.Sprintf("%d", len(largeCanon)) + `}`))
			return
		}
		if r.URL.Path == "/v2/executions/"+largeExec+"/targets/artifact/art-hl-1/content" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
			w.Header().Set("X-Claim-Evidence-Sha256", largeSHA)
			w.Header().Set("X-Claim-Evidence-View-Id", "view-hl-1")
			_, _ = w.Write(largeCanon)
			return
		}
		http.NotFound(w, r)
	}))
	defer largeBot.Close()
	rxBot.BotConfig = &rxBot.Config{BaseURL: largeBot.URL, ProxyEnabled: true, TimeoutSeconds: 10}
	if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
		UserName: "alice", ExecutionID: largeExec, RequestFingerprint: strings.Repeat("f", 64),
		FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	largeRecBytes, err := citation.MarshalJSONNoEscape(api_service.C3MessageClaimEvidenceRecord{
		SchemaVersion: 2, OutputRevision: largeRev, AnswerSHA256: largeAnsSHA,
		DeliveryState: citation.C3DeliveryReference, ClaimEvidenceRef: &largeRef,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.ConversationMessageV2{
		MessageID: largeMsg, UserName: "alice", DialogueID: "dlg-hl", MessageIndex: 1,
		ExecutionID: largeExec, SourceMessageID: largeMsg, MessageType: "assistant", Role: "assistant",
		Visibility: "user", ContentRevision: largeRev, ContentSHA256: largeAnsSHA, Content: largeAns,
		ClaimEvidenceJSON: string(largeRecBytes), Status: "complete", OccurredAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	hlW := httptest.NewRecorder()
	hlC, _ := gin.CreateTestContext(hlW)
	hlC.Request = httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+largeExec+"/claim-evidence/export?scope=history", nil)
	hlC.Params = gin.Params{{Key: "execution_id", Value: largeExec}}
	hlC.Set("username", "alice")
	i18n.Localize()(hlC)
	NewHandler().ExecutionClaimEvidenceExport(hlC)
	if hlW.Code != http.StatusOK {
		t.Fatalf("large HTTP export status=%d body=%s", hlW.Code, hlW.Body.String())
	}
	hlRecs, err := citation.DecodeClaimExportJSONL(hlW.Body.Bytes())
	if err != nil || len(hlRecs) != 1 || hlRecs[0].Header.RowCount != 3300 {
		t.Fatalf("large HTTP export decode failed: recs=%d err=%v", len(hlRecs), err)
	}
}
