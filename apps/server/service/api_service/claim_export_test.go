package api_service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"phytomni-server/common/citation"
	"phytomni-server/db"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func loadC3ExportFixtureBundle(t *testing.T, name string) (citation.EvidenceBundle, []byte, string) {
	t.Helper()
	path := filepath.Join("..", "..", "external", "bot", "testdata", "head", "claim-evidence", "v2", "fixtures", "valid", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	bundle, err := citation.DecodeEvidenceBundle(raw)
	if err != nil {
		t.Fatalf("decode bundle %s: %v", name, err)
	}
	canon, err := citation.CanonicalC3(bundle)
	if err != nil {
		t.Fatalf("canonicalize bundle %s: %v", name, err)
	}
	sum := sha256.Sum256(canon)
	return bundle, canon, hex.EncodeToString(sum[:])
}

func rebuildExportedBundleCanonical(t *testing.T, rec citation.ClaimExportRecord, orig citation.EvidenceBundle) ([]byte, string) {
	t.Helper()
	rebuilt := citation.EvidenceBundle{
		SchemaVersion:        rec.Header.SchemaVersion,
		AnswerIdentity:       rec.Header.AnswerIdentity,
		VerificationID:       *rec.Header.VerificationID,
		RecordKind:           *rec.Header.RecordKind,
		ParentVerificationID: rec.Header.ParentVerificationID,
		ScopeSummary:         orig.ScopeSummary,
		InventoryStatus:      rec.Header.InventoryStatus,
		VerificationStatus:   rec.Header.VerificationStatus,
		IncompleteReason:     rec.Header.IncompleteReason,
		ClaimCount:           rec.Header.ClaimCount,
		RowCount:             rec.Header.RowCount,
		MaterialSummary:      orig.MaterialSummary,
		ClaimInventory:       rec.Claims,
		ClaimEvidence:        rec.Evidence,
	}
	canon, err := citation.CanonicalC3(rebuilt)
	if err != nil {
		t.Fatalf("CanonicalC3(rebuilt): %v", err)
	}
	sum := sha256.Sum256(canon)
	return canon, hex.EncodeToString(sum[:])
}

func assertEveryLineDeletionFails(t *testing.T, raw []byte) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 JSONL lines, got %d", len(lines))
	}
	for i := range lines {
		subset := make([]string, 0, len(lines)-1)
		subset = append(subset, lines[:i]...)
		subset = append(subset, lines[i+1:]...)
		if _, err := citation.DecodeClaimExportJSONL([]byte(strings.Join(subset, "\n"))); err == nil {
			t.Fatalf("deleting line %d of %d unexpectedly still passed DecodeClaimExportJSONL", i+1, len(lines))
		}
	}
}

func TestC3ExportCompleteness(t *testing.T) {
	s4Bundle, _, s4SHA := loadC3ExportFixtureBundle(t, "s4_two_claims_same_doc_bundle.json")
	s5Bundle, s5Canon, s5SHA := loadC3ExportFixtureBundle(t, "s5_contradict_and_unsupported_bundle.json")
	emptyBundle, emptyCanon, emptySHA := loadC3ExportFixtureBundle(t, "empty_inventory_bundle.json")

	t.Run("EmptyBundleExplicitStateAndDigest", func(t *testing.T) {
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-empty-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "history",
					Bundle:          &emptyBundle,
				},
			},
		})
		if err != nil {
			t.Fatalf("WriteClaimExport empty failed: %v", err)
		}
		records, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL failed: %v\noutput:\n%s", err, buf.String())
		}
		if len(records) != 1 {
			t.Fatalf("record count = %d, want 1", len(records))
		}
		rec := records[0]
		if rec.BundleState != "empty" || rec.LineCount != 2 || rec.Header.ClaimCount != 0 || rec.Header.RowCount != 0 {
			t.Fatalf("unexpected empty record: %+v", rec)
		}
		if rec.Header.ContentSHA256 == nil || *rec.Header.ContentSHA256 != emptySHA {
			t.Fatalf("content_sha256 = %v, want %s", rec.Header.ContentSHA256, emptySHA)
		}
		rebuiltCanon, rebuiltSHA := rebuildExportedBundleCanonical(t, rec, emptyBundle)
		if !bytes.Equal(rebuiltCanon, emptyCanon) || rebuiltSHA != emptySHA {
			t.Fatalf("rebuilt empty bundle mismatch: sha=%s want=%s", rebuiltSHA, emptySHA)
		}
		assertEveryLineDeletionFails(t, buf.Bytes())
	})

	t.Run("LegacyUncollectedExplicitUnverified", func(t *testing.T) {
		rev := int64(0)
		legacy := citation.LegacyUncollectedEnvelope{
			Status: "unverified",
			Reason: "legacy_not_collected",
			AnswerIdentity: citation.C3AnswerIdentity{
				Kind:           "v2",
				ExecutionID:    "exec-s6-legacy",
				MessageID:      "msg-s6-legacy",
				OutputRevision: &rev,
				AnswerSHA256:   strings.Repeat("5", 64),
			},
		}
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-legacy-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "history",
					Legacy:          &legacy,
				},
			},
		})
		if err != nil {
			t.Fatalf("WriteClaimExport legacy failed: %v", err)
		}
		records, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL failed: %v\noutput:\n%s", err, buf.String())
		}
		if len(records) != 1 {
			t.Fatalf("record count = %d, want 1", len(records))
		}
		rec := records[0]
		if rec.BundleState != "unverified" ||
			rec.Header.InventoryStatus != "not_collected" ||
			rec.Header.VerificationStatus != "not_requested" ||
			rec.Header.IncompleteReason == nil || *rec.Header.IncompleteReason != "legacy_not_collected" ||
			rec.Header.VerificationID != nil || rec.Header.RecordKind != nil ||
			rec.Header.ContentSHA256 != nil || rec.LineCount != 2 ||
			rec.Header.ClaimCount != 0 || rec.Header.RowCount != 0 {
			t.Fatalf("unexpected unverified legacy record: %+v", rec.Header)
		}
		assertEveryLineDeletionFails(t, buf.Bytes())
	})

	t.Run("D32InaccessibleOriginalCitationPreserved", func(t *testing.T) {
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-d32-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "stream",
					Bundle:          &s5Bundle,
				},
			},
		})
		if err != nil {
			t.Fatalf("WriteClaimExport D32 failed: %v", err)
		}
		records, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL failed: %v", err)
		}
		if len(records) != 1 {
			t.Fatalf("record count = %d, want 1", len(records))
		}
		rec := records[0]
		foundInaccessible := false
		for _, claim := range rec.Claims {
			for _, occ := range claim.Occurrences {
				for _, origCite := range occ.OriginalCitations {
					if origCite.Accessibility == "inaccessible" &&
						origCite.InaccessibleReason != nil && *origCite.InaccessibleReason != "" &&
						origCite.Relation == nil && claim.CheckStatus == "complete" {
						foundInaccessible = true
					}
				}
			}
		}
		if !foundInaccessible {
			t.Fatalf("D32 confirmed inaccessible original citation was not preserved in export")
		}
		rebuiltCanon, rebuiltSHA := rebuildExportedBundleCanonical(t, rec, s5Bundle)
		if !bytes.Equal(rebuiltCanon, s5Canon) || rebuiltSHA != s5SHA {
			t.Fatalf("rebuilt S5/D32 canonical bytes mismatch: sha=%s want=%s", rebuiltSHA, s5SHA)
		}
		assertEveryLineDeletionFails(t, buf.Bytes())
	})

	t.Run("DualProvenanceSameRevisionNeverSpliced", func(t *testing.T) {
		streamBundle := s5Bundle
		historyBundle := s5Bundle
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-dual-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{Owner: "alice", ProvenanceScope: "stream", Bundle: &streamBundle},
				{Owner: "alice", ProvenanceScope: "history", Bundle: &historyBundle},
			},
		})
		if err != nil {
			t.Fatalf("WriteClaimExport dual provenance failed: %v", err)
		}
		if strings.Contains(buf.String(), `\u003c`) || strings.Contains(buf.String(), `\u003e`) || strings.Contains(buf.String(), `\u0026`) {
			t.Fatalf("HTML escaping leaked into canonical JSONL output")
		}
		records, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL dual failed: %v", err)
		}
		if len(records) != 2 {
			t.Fatalf("record count = %d, want 2", len(records))
		}
		if records[0].Header.ProvenanceScope != "stream" || records[0].RecordSeq != 1 {
			t.Fatalf("record 0 scope/seq = %s/%d, want stream/1", records[0].Header.ProvenanceScope, records[0].RecordSeq)
		}
		if records[1].Header.ProvenanceScope != "history" || records[1].RecordSeq != 2 {
			t.Fatalf("record 1 scope/seq = %s/%d, want history/2", records[1].Header.ProvenanceScope, records[1].RecordSeq)
		}
		for i, rec := range records {
			rebuiltCanon, rebuiltSHA := rebuildExportedBundleCanonical(t, rec, s5Bundle)
			if !bytes.Equal(rebuiltCanon, s5Canon) || rebuiltSHA != s5SHA {
				t.Fatalf("record %d rebuilt mismatch: sha=%s want=%s", i, rebuiltSHA, s5SHA)
			}
		}
		assertEveryLineDeletionFails(t, buf.Bytes())

		// Splicing a history page into a stream paged record must abort without end line.
		var spliced bytes.Buffer
		splicedErr := WriteClaimExport(context.Background(), &spliced, ExportSnapshot{
			BatchID:    "batch-c3-splice-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "stream",
					Paged: &ExportPagedBundleSource{
						Meta: ExportBundleMeta{
							AnswerIdentity:     s4Bundle.AnswerIdentity,
							VerificationID:     s4Bundle.VerificationID,
							RecordKind:         s4Bundle.RecordKind,
							ScopeSummary:       s4Bundle.ScopeSummary,
							InventoryStatus:    s4Bundle.InventoryStatus,
							VerificationStatus: s4Bundle.VerificationStatus,
							ClaimCount:         s4Bundle.ClaimCount,
							RowCount:           s4Bundle.RowCount,
							MaterialSummary:    s4Bundle.MaterialSummary,
							ContentSHA256:      s4SHA,
						},
						NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
							return ExportClaimPage{
								ProvenanceScope: "history",
								VerificationID:  s4Bundle.VerificationID,
								ContentSHA256:   s4SHA,
								Items:           s4Bundle.ClaimInventory,
							}, nil
						},
						NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
							return ExportEvidencePage{}, errors.New("should not read evidence after splice")
						},
					},
				},
			},
		})
		if splicedErr == nil {
			t.Fatalf("expected spliced provenance error, got nil")
		}
		if _, err := citation.DecodeClaimExportJSONL(spliced.Bytes()); err == nil {
			t.Fatalf("spliced aborted export unexpectedly passed DecodeClaimExportJSONL")
		}
	})

	t.Run("LastPageFailureAndCancellationEmitNoEndLine", func(t *testing.T) {
		var buf bytes.Buffer
		evPageCalls := 0
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-lastpage-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "stream",
					Paged: &ExportPagedBundleSource{
						Meta: ExportBundleMeta{
							AnswerIdentity:     s4Bundle.AnswerIdentity,
							VerificationID:     s4Bundle.VerificationID,
							RecordKind:         s4Bundle.RecordKind,
							ScopeSummary:       s4Bundle.ScopeSummary,
							InventoryStatus:    s4Bundle.InventoryStatus,
							VerificationStatus: s4Bundle.VerificationStatus,
							ClaimCount:         s4Bundle.ClaimCount,
							RowCount:           s4Bundle.RowCount,
							MaterialSummary:    s4Bundle.MaterialSummary,
							ContentSHA256:      s4SHA,
						},
						NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
							return ExportClaimPage{
								ProvenanceScope: "stream",
								VerificationID:  s4Bundle.VerificationID,
								ContentSHA256:   s4SHA,
								Items:           s4Bundle.ClaimInventory,
							}, nil
						},
						NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
							evPageCalls++
							if evPageCalls == 1 {
								return ExportEvidencePage{
									ProvenanceScope: "stream",
									VerificationID:  s4Bundle.VerificationID,
									ContentSHA256:   s4SHA,
									Items:           []citation.C3ClaimEvidenceRow{s4Bundle.ClaimEvidence[0]},
								}, nil
							}
							return ExportEvidencePage{}, errors.New("last page upstream timeout")
						},
					},
				},
			},
		})
		if err == nil {
			t.Fatalf("expected last-page read error, got nil")
		}
		if strings.Contains(buf.String(), `"line_type":"end"`) {
			t.Fatalf("aborted last-page export emitted end line:\n%s", buf.String())
		}
		if _, decErr := citation.DecodeClaimExportJSONL(buf.Bytes()); decErr == nil {
			t.Fatalf("truncated export after last-page failure unexpectedly validated")
		}

		// Mid-export context cancellation aborts cleanly with no valid end line.
		ctx, cancel := context.WithCancel(context.Background())
		var cancelledBuf bytes.Buffer
		cancelErr := WriteClaimExport(ctx, &cancelledBuf, ExportSnapshot{
			BatchID:    "batch-c3-cancel-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "history",
					Paged: &ExportPagedBundleSource{
						Meta: ExportBundleMeta{
							AnswerIdentity:     s4Bundle.AnswerIdentity,
							VerificationID:     s4Bundle.VerificationID,
							RecordKind:         s4Bundle.RecordKind,
							ScopeSummary:       s4Bundle.ScopeSummary,
							InventoryStatus:    s4Bundle.InventoryStatus,
							VerificationStatus: s4Bundle.VerificationStatus,
							ClaimCount:         s4Bundle.ClaimCount,
							RowCount:           s4Bundle.RowCount,
							MaterialSummary:    s4Bundle.MaterialSummary,
							ContentSHA256:      s4SHA,
						},
						NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
							if cursor == "" {
								return ExportClaimPage{
									ProvenanceScope: "history",
									VerificationID:  s4Bundle.VerificationID,
									ContentSHA256:   s4SHA,
									Items:           []citation.C3ClaimInventoryItem{s4Bundle.ClaimInventory[0]},
									NextCursor:      "page-2",
								}, nil
							}
							cancel()
							return ExportClaimPage{}, ctx.Err()
						},
						NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
							return ExportEvidencePage{}, nil
						},
					},
				},
			},
		})
		if !errors.Is(cancelErr, context.Canceled) {
			t.Fatalf("cancel err = %v, want context.Canceled", cancelErr)
		}
		if strings.Contains(cancelledBuf.String(), `"line_type":"end"`) {
			t.Fatalf("cancelled export emitted end line:\n%s", cancelledBuf.String())
		}
		if _, decErr := citation.DecodeClaimExportJSONL(cancelledBuf.Bytes()); decErr == nil {
			t.Fatalf("cancelled truncated export unexpectedly validated")
		}

		// Rebuilt digest mismatch fails BEFORE writing end line.
		var badDigestBuf bytes.Buffer
		badSHA := strings.Repeat("0", 64)
		digestErr := WriteClaimExport(context.Background(), &badDigestBuf, ExportSnapshot{
			BatchID:    "batch-c3-baddigest-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:                 "alice",
					ProvenanceScope:       "stream",
					Bundle:                &s4Bundle,
					ExpectedContentSHA256: badSHA,
				},
			},
		})
		if !errors.Is(digestErr, ErrClaimEvidenceIntegrity) {
			t.Fatalf("digest mismatch err = %v, want ErrClaimEvidenceIntegrity", digestErr)
		}
		if badDigestBuf.Len() != 0 {
			t.Fatalf("expected zero bytes written on digest mismatch, got:\n%s", badDigestBuf.String())
		}
	})

	t.Run("UnauthorizedCrossOwnerAndDisallowedFieldsRejected", func(t *testing.T) {
		var buf bytes.Buffer
		unauthErr := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-unauth-001",
			Owner:      "alice",
			Authorized: false,
			Records:    []ExportRecordSource{{Owner: "alice", ProvenanceScope: "history", Bundle: &s4Bundle}},
		})
		if !errors.Is(unauthErr, ErrExecutionRunOwnership) || buf.Len() != 0 {
			t.Fatalf("unauthorized err=%v bytes=%d, want ErrExecutionRunOwnership and 0 bytes", unauthErr, buf.Len())
		}

		crossOwnerErr := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-cross-001",
			Owner:      "mallory",
			Authorized: true,
			Records:    []ExportRecordSource{{Owner: "alice", ProvenanceScope: "history", Bundle: &s4Bundle}},
		})
		if !errors.Is(crossOwnerErr, ErrExecutionRunOwnership) || buf.Len() != 0 {
			t.Fatalf("cross-owner err=%v bytes=%d, want ErrExecutionRunOwnership and 0 bytes", crossOwnerErr, buf.Len())
		}

		// Second record owned by another user must fail pre-flight with ZERO leaked bytes from record 1.
		mixedOwnerErr := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-mixed-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{Owner: "alice", ProvenanceScope: "stream", Bundle: &s4Bundle},
				{Owner: "bob", ProvenanceScope: "history", Bundle: &s5Bundle},
			},
		})
		if !errors.Is(mixedOwnerErr, ErrExecutionRunOwnership) || buf.Len() != 0 {
			t.Fatalf("mixed-owner err=%v bytes=%d, want ErrExecutionRunOwnership and 0 bytes", mixedOwnerErr, buf.Len())
		}

		// Extra disallowed fields (e.g. private path / legacy alias) must fail closed with zero bytes.
		extraErr := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-extra-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "history",
					Bundle:          &s4Bundle,
					ExtraFields:     map[string]any{"internal_path": "/secret/path"},
				},
			},
		})
		if !errors.Is(extraErr, ErrClaimExportDisallowedField) || buf.Len() != 0 {
			t.Fatalf("extra fields err=%v bytes=%d, want ErrClaimExportDisallowedField and 0 bytes", extraErr, buf.Len())
		}
	})

	t.Run("ServiceBuildClaimExportSnapshotDualProvenanceAndLegacy", func(t *testing.T) {
		t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "export-service-token")
		t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")

		// Bundle HTML characters test no escaping through full service -> writer path.
		rawBundle := s5Canon
		bundleSHA := s5SHA
		ref := citation.EvidenceRef{
			Kind:           "artifact",
			ID:             "art-exp-001",
			ArtifactType:   "claim_evidence",
			SchemaVersion:  2,
			AnswerIdentity: s5Bundle.AnswerIdentity,
			VerificationID: s5Bundle.VerificationID,
			ViewID:         "view-exp-001",
			ClaimCount:     s5Bundle.ClaimCount,
			RowCount:       s5Bundle.RowCount,
			SizeBytes:      int64(len(rawBundle)),
			ContentSHA256:  bundleSHA,
		}
		execID := s5Bundle.AnswerIdentity.ExecutionID
		msgID := s5Bundle.AnswerIdentity.MessageID
		rev := *s5Bundle.AnswerIdentity.OutputRevision
		ansSHA := s5Bundle.AnswerIdentity.AnswerSHA256

		botCalls := 0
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
				botCalls++
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
				w.Header().Set("X-Claim-Evidence-Sha256", bundleSHA)
				w.Header().Set("X-Claim-Evidence-View-Id", ref.ViewID)
				_, _ = w.Write(rawBundle)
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
		db.Set("phytomni-server", gdb)

		runID := "run-exp-001"
		now := time.Now().UTC()
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: execID, RequestFingerprint: strings.Repeat("a", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		recBytes, err := citation.MarshalJSONNoEscape(C3MessageClaimEvidenceRecord{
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
			MessageID: msgID, UserName: "alice", DialogueID: "dlg-exp-1", MessageIndex: 1,
			ExecutionID: execID, SourceMessageID: msgID, MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: rev, ContentSHA256: ansSHA, Content: "answer",
			ClaimEvidenceJSON: string(recBytes), Status: "complete", OccurredAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		eventPayload := map[string]any{
			"schema_version": 2,
			"execution_id":   execID,
			"event_id":       "evt-exp-1",
			"seq":            1,
			"type":           "message.completed",
			"source":         "bot",
			"occurred_at":    now.Format(time.RFC3339),
			"trace_id":       "trace-1",
			"public_payload": map[string]any{
				"message_id":           msgID,
				"output_revision":      rev,
				"content_sha256":       ansSHA,
				"chunk_index":          0,
				"chunk_count":          1,
				"claim_evidence_state": citation.C3DeliveryReference,
				"claim_evidence_ref":   ref,
			},
		}
		eventRaw, err := json.Marshal(eventPayload)
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: execID, EventID: "evt-exp-1", Seq: 1,
			EventType: "message.completed", EventJSON: string(eventRaw), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}

		// Cross-owner rejected with 404 semantics.
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "mallory", execID, ClaimExportOptions{}); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("mallory snapshot err = %v, want ErrExecutionRunOwnership", err)
		}

		snapshot, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", execID, ClaimExportOptions{Scope: "both"})
		if err != nil {
			t.Fatalf("BuildClaimExportSnapshot failed: %v", err)
		}
		if botCalls != 2 {
			t.Fatalf("expected independent fetch per provenance source (2 calls), got %d", botCalls)
		}
		var out bytes.Buffer
		if err := WriteClaimExport(context.Background(), &out, snapshot); err != nil {
			t.Fatalf("WriteClaimExport from snapshot failed: %v", err)
		}
		records, err := citation.DecodeClaimExportJSONL(out.Bytes())
		if err != nil {
			t.Fatalf("DecodeClaimExportJSONL failed: %v", err)
		}
		if len(records) != 2 || records[0].Header.ProvenanceScope != "stream" || records[1].Header.ProvenanceScope != "history" {
			t.Fatalf("unexpected dual records: %+v", records)
		}
		assertEveryLineDeletionFails(t, out.Bytes())

		// Legacy uncollected execution message exports unverified/not_collected.
		legacyExecID := "exec-legacy-exp-1"
		legacyMsgID := "msg-legacy-exp-1"
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: legacyExecID, RequestFingerprint: strings.Repeat("b", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: legacyMsgID, UserName: "alice", DialogueID: "dlg-exp-2", MessageIndex: 1,
			ExecutionID: legacyExecID, SourceMessageID: legacyMsgID, MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: 0, Content: "legacy answer",
			ClaimEvidenceJSON: "", Status: "complete", OccurredAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		legSnap, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", legacyExecID, ClaimExportOptions{Scope: "history"})
		if err != nil {
			t.Fatalf("legacy snapshot failed: %v", err)
		}
		var legBuf bytes.Buffer
		if err := WriteClaimExport(context.Background(), &legBuf, legSnap); err != nil {
			t.Fatalf("legacy WriteClaimExport failed: %v", err)
		}
		legRecs, err := citation.DecodeClaimExportJSONL(legBuf.Bytes())
		if err != nil || len(legRecs) != 1 || legRecs[0].BundleState != "unverified" {
			t.Fatalf("legacy export unexpected: recs=%+v err=%v", legRecs, err)
		}
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", legacyExecID, ClaimExportOptions{Scope: "stream"}); !errors.Is(err, ErrExecutionRunOwnership) {
			t.Fatalf("missing stream scope err = %v, want ErrExecutionRunOwnership", err)
		}

		// S20 cross-revision & unavailable state: late older revision never overrides newer revision.
		s20ExecID := "exec-s20-exp-1"
		s20MsgID := "msg-s20-exp-1"
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: s20ExecID, RequestFingerprint: strings.Repeat("c", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		mkUnavailEvent := func(eventID string, seq, outputRev int64, reason string) string {
			raw, mErr := json.Marshal(map[string]any{
				"schema_version": 2,
				"execution_id":   s20ExecID,
				"event_id":       eventID,
				"seq":            seq,
				"type":           "message.completed",
				"source":         "bot",
				"occurred_at":    now.Format(time.RFC3339),
				"trace_id":       "trace-s20",
				"public_payload": map[string]any{
					"message_id":                        s20MsgID,
					"output_revision":                   outputRev,
					"content_sha256":                    strings.Repeat("2", 64),
					"chunk_index":                       0,
					"chunk_count":                       1,
					"claim_evidence_state":              citation.C3DeliveryUnavailable,
					"claim_evidence_unavailable_reason": reason,
				},
			})
			if mErr != nil {
				t.Fatal(mErr)
			}
			return string(raw)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: s20ExecID, EventID: "evt-s20-r2", Seq: 1,
			EventType: "message.completed", EventJSON: mkUnavailEvent("evt-s20-r2", 1, 2, "rev2_unavailable"), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: s20ExecID, EventID: "evt-s20-r1", Seq: 2,
			EventType: "message.completed", EventJSON: mkUnavailEvent("evt-s20-r1", 2, 1, "rev1_stale"), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		s20Snap, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", s20ExecID, ClaimExportOptions{Scope: "stream"})
		if err != nil {
			t.Fatalf("s20 snapshot failed: %v", err)
		}
		var s20Buf bytes.Buffer
		if err := WriteClaimExport(context.Background(), &s20Buf, s20Snap); err != nil {
			t.Fatalf("s20 WriteClaimExport failed: %v", err)
		}
		s20Recs, err := citation.DecodeClaimExportJSONL(s20Buf.Bytes())
		if err != nil || len(s20Recs) != 1 ||
			s20Recs[0].BundleState != "unverified" ||
			s20Recs[0].Header.VerificationStatus != "incomplete" ||
			s20Recs[0].Header.IncompleteReason == nil || *s20Recs[0].Header.IncompleteReason != "rev2_unavailable" ||
			s20Recs[0].Header.AnswerIdentity.OutputRevision == nil || *s20Recs[0].Header.AnswerIdentity.OutputRevision != 2 {
			t.Fatalf("s20 export unexpected: recs=%+v err=%v", s20Recs, err)
		}
	})

	t.Run("HTMLCharsUnescapedLiterally", func(t *testing.T) {
		answer := `Gene <tag>&"val" boosts growth [1].`
		ansSum := sha256.Sum256([]byte(answer))
		ansSHA := hex.EncodeToString(ansSum[:])
		quote := `Gene <tag>&"val" boosts growth [1].`
		ver := "v1"
		verSrc := "upstream"
		rel := "supports"
		secID := "sec-1"
		docID := "doc-html-1"
		loc := "section:abstract#p1"
		snippet := `Observed <tag>&"val" elevation.`
		title := `Study <A>&"B"`
		origin := "auto_suggested"
		occID := "occ-html-1"
		rev := int64(0)
		htmlBundle := citation.EvidenceBundle{
			SchemaVersion: 2,
			AnswerIdentity: citation.C3AnswerIdentity{
				Kind:           "v2",
				ExecutionID:    "exec-html-1",
				MessageID:      "msg-html-1",
				OutputRevision: &rev,
				AnswerSHA256:   ansSHA,
			},
			VerificationID:     "ver-html-1",
			RecordKind:         "initial",
			ScopeSummary:       `Check <tag>&"val".`,
			InventoryStatus:    "complete",
			VerificationStatus: "complete",
			ClaimCount:         1,
			RowCount:           1,
			MaterialSummary: []citation.C3MaterialSummaryEntry{
				{
					DocID:            docID,
					Version:          &ver,
					VersionSource:    &verSrc,
					MaterialType:     "paper",
					SourceChannels:   []string{"retrieval"},
					AcquisitionScope: "excerpt",
				},
			},
			ClaimInventory: []citation.C3ClaimInventoryItem{
				{
					ClaimID:       "claim-html-1",
					Text:          `Gene <tag>&"val" boosts growth.`,
					Qualifiers:    []string{},
					InTargetScope: true,
					ScopeStatus:   "in_scope",
					CheckStatus:   "complete",
					Occurrences: []citation.C3ClaimOccurrence{
						{
							OccurrenceID:      occID,
							Quote:             quote,
							Context:           answer,
							Start:             0,
							End:               int64(len([]rune(quote))),
							SectionID:         &secID,
							CandidateLocators: []citation.C3CandidateLocator{},
							OriginalCitations: []citation.C3OriginalCitationCheck{
								{
									CitationRef:   "[1]",
									DocID:         docID,
									Version:       &ver,
									VersionSource: &verSrc,
									Accessibility: "accessible",
									Relation:      &rel,
								},
							},
						},
					},
				},
			},
			ClaimEvidence: []citation.C3ClaimEvidenceRow{
				{
					ClaimID:            "claim-html-1",
					Text:               `Gene <tag>&"val" boosts growth.`,
					DocID:              &docID,
					Version:            &ver,
					VersionSource:      &verSrc,
					Locator:            &loc,
					Relation:           rel,
					Snippet:            &snippet,
					DocTitle:           &title,
					VerificationOrigin: &origin,
					Associations:       []citation.C3EvidenceAssociation{{OccurrenceID: &occID, SourceScope: "original_citation"}},
				},
			},
		}
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-html-001",
			Owner:      "alice",
			Authorized: true,
			Records:    []ExportRecordSource{{Owner: "alice", ProvenanceScope: "stream", Bundle: &htmlBundle}},
		})
		if err != nil {
			t.Fatalf("WriteClaimExport html failed: %v", err)
		}
		rawOut := buf.String()
		if !strings.Contains(rawOut, `<tag>&\"val\"`) {
			t.Fatalf("expected literal unescaped <tag>&\\\"val\\\" in output:\n%s", rawOut)
		}
		for _, esc := range []string{`\u003c`, `\u003e`, `\u0026`} {
			if strings.Contains(rawOut, esc) {
				t.Fatalf("found forbidden HTML escape %s in output:\n%s", esc, rawOut)
			}
		}
		recs, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil || len(recs) != 1 || recs[0].Claims[0].Text != `Gene <tag>&"val" boosts growth.` || *recs[0].Evidence[0].Snippet != snippet {
			t.Fatalf("html export decode mismatch: recs=%+v err=%v", recs, err)
		}
	})

	t.Run("PagedHappyPathAndMutatedRowAbort", func(t *testing.T) {
		var buf bytes.Buffer
		err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
			BatchID:    "batch-c3-paged-ok-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "stream",
					Paged: &ExportPagedBundleSource{
						Meta: ExportBundleMeta{
							AnswerIdentity:     s4Bundle.AnswerIdentity,
							VerificationID:     s4Bundle.VerificationID,
							RecordKind:         s4Bundle.RecordKind,
							ScopeSummary:       s4Bundle.ScopeSummary,
							InventoryStatus:    s4Bundle.InventoryStatus,
							VerificationStatus: s4Bundle.VerificationStatus,
							ClaimCount:         s4Bundle.ClaimCount,
							RowCount:           s4Bundle.RowCount,
							MaterialSummary:    s4Bundle.MaterialSummary,
							ContentSHA256:      s4SHA,
						},
						NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
							if cursor == "" {
								return ExportClaimPage{
									ProvenanceScope: "stream",
									VerificationID:  s4Bundle.VerificationID,
									ContentSHA256:   s4SHA,
									Items:           []citation.C3ClaimInventoryItem{s4Bundle.ClaimInventory[0]},
									NextCursor:      "c2",
								}, nil
							}
							return ExportClaimPage{
								ProvenanceScope: "stream",
								VerificationID:  s4Bundle.VerificationID,
								ContentSHA256:   s4SHA,
								Items:           []citation.C3ClaimInventoryItem{s4Bundle.ClaimInventory[1]},
							}, nil
						},
						NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
							for _, row := range s4Bundle.ClaimEvidence {
								if row.ClaimID == claimID {
									return ExportEvidencePage{
										ProvenanceScope: "stream",
										VerificationID:  s4Bundle.VerificationID,
										ContentSHA256:   s4SHA,
										Items:           []citation.C3ClaimEvidenceRow{row},
									}, nil
								}
							}
							return ExportEvidencePage{ProvenanceScope: "stream", VerificationID: s4Bundle.VerificationID, ContentSHA256: s4SHA}, nil
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("paged happy path failed: %v", err)
		}
		recs, err := citation.DecodeClaimExportJSONL(buf.Bytes())
		if err != nil || len(recs) != 1 {
			t.Fatalf("paged DecodeClaimExportJSONL failed: recs=%d err=%v", len(recs), err)
		}
		assertEveryLineDeletionFails(t, buf.Bytes())

		// Mutated row on second evidence call must fail rebuilt content_sha256 without end line.
		var mutated bytes.Buffer
		mutErr := WriteClaimExport(context.Background(), &mutated, ExportSnapshot{
			BatchID:    "batch-c3-paged-mut-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{
				{
					Owner:           "alice",
					ProvenanceScope: "history",
					Paged: &ExportPagedBundleSource{
						Meta: ExportBundleMeta{
							AnswerIdentity:     s4Bundle.AnswerIdentity,
							VerificationID:     s4Bundle.VerificationID,
							RecordKind:         s4Bundle.RecordKind,
							ScopeSummary:       s4Bundle.ScopeSummary,
							InventoryStatus:    s4Bundle.InventoryStatus,
							VerificationStatus: s4Bundle.VerificationStatus,
							ClaimCount:         s4Bundle.ClaimCount,
							RowCount:           s4Bundle.RowCount,
							MaterialSummary:    s4Bundle.MaterialSummary,
							ContentSHA256:      s4SHA,
						},
						NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
							return ExportClaimPage{
								ProvenanceScope: "history",
								VerificationID:  s4Bundle.VerificationID,
								ContentSHA256:   s4SHA,
								Items:           s4Bundle.ClaimInventory,
							}, nil
						},
						NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
							for idx, row := range s4Bundle.ClaimEvidence {
								if row.ClaimID == claimID {
									if idx == 1 {
										tampered := "TAMPERED snippet."
										row.Snippet = &tampered
									}
									return ExportEvidencePage{
										ProvenanceScope: "history",
										VerificationID:  s4Bundle.VerificationID,
										ContentSHA256:   s4SHA,
										Items:           []citation.C3ClaimEvidenceRow{row},
									}, nil
								}
							}
							return ExportEvidencePage{ProvenanceScope: "history", VerificationID: s4Bundle.VerificationID, ContentSHA256: s4SHA}, nil
						},
					},
				},
			},
		})
		if !errors.Is(mutErr, ErrClaimEvidenceIntegrity) {
			t.Fatalf("mutated row err = %v, want ErrClaimEvidenceIntegrity", mutErr)
		}
		if strings.Contains(mutated.String(), `"line_type":"end"`) {
			t.Fatalf("mutated paged export emitted end line:\n%s", mutated.String())
		}
		if _, err := citation.DecodeClaimExportJSONL(mutated.Bytes()); err == nil {
			t.Fatalf("mutated truncated export unexpectedly validated")
		}
	})

	t.Run("PreflightPagedMetaAndHugeCountsRejectedSafely", func(t *testing.T) {
		badMetas := []struct {
			name string
			meta ExportBundleMeta
		}{
			{
				name: "blank_scope_summary",
				meta: ExportBundleMeta{
					AnswerIdentity:     s4Bundle.AnswerIdentity,
					VerificationID:     s4Bundle.VerificationID,
					RecordKind:         "initial",
					ScopeSummary:       " ",
					InventoryStatus:    "complete",
					VerificationStatus: "complete",
					ClaimCount:         1,
					RowCount:           1,
					MaterialSummary:    s4Bundle.MaterialSummary,
					ContentSHA256:      s4SHA,
				},
			},
			{
				name: "invalid_inventory_status",
				meta: ExportBundleMeta{
					AnswerIdentity:     s4Bundle.AnswerIdentity,
					VerificationID:     s4Bundle.VerificationID,
					RecordKind:         "initial",
					ScopeSummary:       "ok",
					InventoryStatus:    "bogus",
					VerificationStatus: "complete",
					ClaimCount:         1,
					RowCount:           1,
					MaterialSummary:    s4Bundle.MaterialSummary,
					ContentSHA256:      s4SHA,
				},
			},
			{
				name: "zero_claims_positive_rows",
				meta: ExportBundleMeta{
					AnswerIdentity:     s4Bundle.AnswerIdentity,
					VerificationID:     s4Bundle.VerificationID,
					RecordKind:         "initial",
					ScopeSummary:       "ok",
					InventoryStatus:    "complete",
					VerificationStatus: "complete",
					ClaimCount:         0,
					RowCount:           1,
					MaterialSummary:    s4Bundle.MaterialSummary,
					ContentSHA256:      s4SHA,
				},
			},
			{
				name: "invalid_answer_identity",
				meta: ExportBundleMeta{
					AnswerIdentity:     citation.C3AnswerIdentity{Kind: "bogus"},
					VerificationID:     s4Bundle.VerificationID,
					RecordKind:         "initial",
					ScopeSummary:       "ok",
					InventoryStatus:    "complete",
					VerificationStatus: "complete",
					ClaimCount:         1,
					RowCount:           1,
					MaterialSummary:    s4Bundle.MaterialSummary,
					ContentSHA256:      s4SHA,
				},
			},
		}
		for _, tc := range badMetas {
			t.Run(tc.name, func(t *testing.T) {
				var buf bytes.Buffer
				err := WriteClaimExport(context.Background(), &buf, ExportSnapshot{
					BatchID:    "batch-c3-preflight-001",
					Owner:      "alice",
					Authorized: true,
					Records: []ExportRecordSource{{
						Owner:           "alice",
						ProvenanceScope: "stream",
						Paged: &ExportPagedBundleSource{
							Meta: tc.meta,
							NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
								return ExportClaimPage{}, errors.New("must not read")
							},
							NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
								return ExportEvidencePage{}, errors.New("must not read")
							},
						},
					}},
				})
				if !errors.Is(err, ErrClaimEvidenceIntegrity) || buf.Len() != 0 {
					t.Fatalf("%s: err=%v bytes=%d, want ErrClaimEvidenceIntegrity and 0 bytes", tc.name, err, buf.Len())
				}
			})
		}

		// Huge declared claim_count / row_count must not panic/OOM during slice allocation.
		var hugeBuf bytes.Buffer
		hugeErr := WriteClaimExport(context.Background(), &hugeBuf, ExportSnapshot{
			BatchID:    "batch-c3-hugecount-001",
			Owner:      "alice",
			Authorized: true,
			Records: []ExportRecordSource{{
				Owner:           "alice",
				ProvenanceScope: "stream",
				Paged: &ExportPagedBundleSource{
					Meta: ExportBundleMeta{
						AnswerIdentity:     s4Bundle.AnswerIdentity,
						VerificationID:     s4Bundle.VerificationID,
						RecordKind:         "initial",
						ScopeSummary:       "ok",
						InventoryStatus:    "complete",
						VerificationStatus: "complete",
						ClaimCount:         1 << 40,
						RowCount:           1 << 40,
						MaterialSummary:    s4Bundle.MaterialSummary,
						ContentSHA256:      s4SHA,
					},
					NextClaimPage: func(ctx context.Context, cursor string) (ExportClaimPage, error) {
						return ExportClaimPage{
							ProvenanceScope: "stream",
							VerificationID:  s4Bundle.VerificationID,
							ContentSHA256:   s4SHA,
							Items:           []citation.C3ClaimInventoryItem{},
						}, nil
					},
					NextEvidencePage: func(ctx context.Context, claimID, cursor string) (ExportEvidencePage, error) {
						return ExportEvidencePage{}, nil
					},
				},
			}},
		})
		if !errors.Is(hugeErr, ErrClaimEvidenceIntegrity) {
			t.Fatalf("huge count err=%v, want ErrClaimEvidenceIntegrity", hugeErr)
		}
		if strings.Contains(hugeBuf.String(), `"line_type":"end"`) {
			t.Fatalf("huge count export emitted end line")
		}
	})

	t.Run("OverOneMiBBundleAndIdentityS20Regressions", func(t *testing.T) {
		t.Setenv("PHYTOMNI_BOT_SERVICE_TOKEN", "export-large-token")
		t.Setenv("PHYTOMNI_API_SERVICE_TOKEN", "")

		// Build a valid canonical bundle > 1 MiB (exceeds MaxInlineClaimEvidenceBytes).
		largeBundle, largeCanon, largeSHA := buildSyntheticLargeC3Bundle(t, "exec-large-exp-1", "msg-large-exp-1", 1, 3300)
		if int64(len(largeCanon)) <= MaxInlineClaimEvidenceBytes {
			t.Fatalf("synthetic large bundle size = %d, want > %d", len(largeCanon), MaxInlineClaimEvidenceBytes)
		}
		largeRef := citation.EvidenceRef{
			Kind:           "artifact",
			ID:             "art-large-001",
			ArtifactType:   "claim_evidence",
			SchemaVersion:  2,
			AnswerIdentity: largeBundle.AnswerIdentity,
			VerificationID: largeBundle.VerificationID,
			ViewID:         "view-large-001",
			ClaimCount:     largeBundle.ClaimCount,
			RowCount:       largeBundle.RowCount,
			SizeBytes:      int64(len(largeCanon)),
			ContentSHA256:  largeSHA,
		}
		fakeBot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Phyto-Owner") != "alice" {
				http.Error(w, `{"error":{"type":"auth","code":403,"message":"forbidden"}}`, http.StatusForbidden)
				return
			}
			execID := largeBundle.AnswerIdentity.ExecutionID
			if r.URL.Path == "/v2/executions/"+execID+"/targets/artifact/"+largeRef.ID {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"schema_version":2,"execution_id":"` + execID + `","target":{"kind":"artifact","id":"` + largeRef.ID + `"},"resolution":"authorized","delivery_available":true,"name":"claim-evidence.json","media_type":"application/json","size_bytes":` + fmt.Sprintf("%d", len(largeCanon)) + `}`))
				return
			}
			if r.URL.Path == "/v2/executions/"+execID+"/targets/artifact/"+largeRef.ID+"/content" {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Disposition", `attachment; filename="claim-evidence.json"`)
				w.Header().Set("X-Claim-Evidence-Sha256", largeSHA)
				w.Header().Set("X-Claim-Evidence-View-Id", largeRef.ViewID)
				_, _ = w.Write(largeCanon)
				return
			}
			http.NotFound(w, r)
		}))
		defer fakeBot.Close()

		prevCfg := rxBot.BotConfig
		rxBot.BotConfig = &rxBot.Config{BaseURL: fakeBot.URL, ProxyEnabled: true, TimeoutSeconds: 10}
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
		db.Set("phytomni-server", gdb)

		runID := "run-large-exp"
		now := time.Now().UTC()
		execID := largeBundle.AnswerIdentity.ExecutionID
		msgID := largeBundle.AnswerIdentity.MessageID
		rev := *largeBundle.AnswerIdentity.OutputRevision
		ansSHA := largeBundle.AnswerIdentity.AnswerSHA256
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: execID, RequestFingerprint: strings.Repeat("1", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		recBytes, err := citation.MarshalJSONNoEscape(C3MessageClaimEvidenceRecord{
			SchemaVersion:    2,
			OutputRevision:   rev,
			AnswerSHA256:     ansSHA,
			DeliveryState:    citation.C3DeliveryReference,
			ClaimEvidenceRef: &largeRef,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: msgID, UserName: "alice", DialogueID: "dlg-large", MessageIndex: 1,
			ExecutionID: execID, SourceMessageID: msgID, MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: rev, ContentSHA256: ansSHA, Content: "large",
			ClaimEvidenceJSON: string(recBytes), Status: "complete", OccurredAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		eventRaw, err := json.Marshal(map[string]any{
			"schema_version": 2, "execution_id": execID, "event_id": "evt-large-1", "seq": 1,
			"type": "message.completed", "source": "bot", "occurred_at": now.Format(time.RFC3339), "trace_id": "trace-large",
			"public_payload": map[string]any{
				"message_id": msgID, "output_revision": rev, "content_sha256": ansSHA,
				"chunk_index": 0, "chunk_count": 1,
				"claim_evidence_state": citation.C3DeliveryReference,
				"claim_evidence_ref":   largeRef,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: execID, EventID: "evt-large-1", Seq: 1,
			EventType: "message.completed", EventJSON: string(eventRaw), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}

		// >1 MiB dual-provenance snapshot streams cleanly without hitting ResolveClaimEvidence 1 MiB cap.
		snap, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", execID, ClaimExportOptions{Scope: "both"})
		if err != nil {
			t.Fatalf(">1 MiB BuildClaimExportSnapshot failed: %v", err)
		}
		defer func() { _ = snap.Close() }()
		if err := ValidateClaimExportSnapshot(context.Background(), snap); err != nil {
			t.Fatalf(">1 MiB ValidateClaimExportSnapshot failed: %v", err)
		}
		var out bytes.Buffer
		if err := WriteClaimExport(context.Background(), &out, snap); err != nil {
			t.Fatalf(">1 MiB WriteClaimExport failed: %v", err)
		}
		recs, err := citation.DecodeClaimExportJSONL(out.Bytes())
		if err != nil || len(recs) != 2 || recs[0].Header.RowCount != 3300 || recs[1].Header.RowCount != 3300 {
			t.Fatalf(">1 MiB decoded export unexpected: len=%d err=%v", len(recs), err)
		}

		// Negative: malformed non-legacy ClaimEvidenceJSON fails closed instead of downgrading to legacy_not_collected.
		malExec := "exec-mal-json"
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: malExec, RequestFingerprint: strings.Repeat("2", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: "msg-mal-json", UserName: "alice", DialogueID: "dlg-mal", MessageIndex: 1,
			ExecutionID: malExec, SourceMessageID: "msg-mal-json", MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: 0, Content: "ans",
			ClaimEvidenceJSON: "not-valid-json", Status: "complete", OccurredAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", malExec, ClaimExportOptions{Scope: "history"}); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			t.Fatalf("malformed ClaimEvidenceJSON err=%v, want ErrClaimEvidenceIntegrity", err)
		}

		// Negative: history record with OutputRevision > msg.ContentRevision fails closed.
		futureExec := "exec-future-rev"
		futureRev := int64(3)
		futureRef := largeRef
		futureRef.AnswerIdentity.ExecutionID = futureExec
		futureRef.AnswerIdentity.MessageID = "msg-future-rev"
		futureRef.AnswerIdentity.OutputRevision = &futureRev
		futureRecBytes, err := citation.MarshalJSONNoEscape(C3MessageClaimEvidenceRecord{
			SchemaVersion: 2, OutputRevision: futureRev, AnswerSHA256: ansSHA,
			DeliveryState: citation.C3DeliveryReference, ClaimEvidenceRef: &futureRef,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: futureExec, RequestFingerprint: strings.Repeat("3", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ConversationMessageV2{
			MessageID: "msg-future-rev", UserName: "alice", DialogueID: "dlg-fut", MessageIndex: 1,
			ExecutionID: futureExec, SourceMessageID: "msg-future-rev", MessageType: "assistant", Role: "assistant",
			Visibility: "user", ContentRevision: 1, ContentSHA256: ansSHA, Content: "ans",
			ClaimEvidenceJSON: string(futureRecBytes), Status: "complete", OccurredAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", futureExec, ClaimExportOptions{Scope: "history"}); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			t.Fatalf("future OutputRevision err=%v, want ErrClaimEvidenceIntegrity", err)
		}

		// Negative: stream duplicate output_revision with conflicting message_id fails closed.
		dupExec := "exec-dup-msg"
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: dupExec, RequestFingerprint: strings.Repeat("4", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		for i, mID := range []string{"msg-a", "msg-b"} {
			rawEvt, _ := json.Marshal(map[string]any{
				"schema_version": 2, "execution_id": dupExec, "event_id": fmt.Sprintf("evt-dup-%d", i), "seq": i + 1,
				"type": "message.completed", "source": "bot", "occurred_at": now.Format(time.RFC3339), "trace_id": "t",
				"public_payload": map[string]any{
					"message_id": mID, "output_revision": 1, "content_sha256": ansSHA,
					"chunk_index": 0, "chunk_count": 1,
					"claim_evidence_state":              citation.C3DeliveryUnavailable,
					"claim_evidence_unavailable_reason": "timeout",
				},
			})
			if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
				UserName: "alice", ExecutionID: dupExec, EventID: fmt.Sprintf("evt-dup-%d", i), Seq: int64(i + 1),
				EventType: "message.completed", EventJSON: string(rawEvt), CreatedAt: now,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", dupExec, ClaimExportOptions{Scope: "stream"}); !errors.Is(err, ErrClaimEvidenceConflict) {
			t.Fatalf("conflicting stream message_id err=%v, want ErrClaimEvidenceConflict", err)
		}

		// Negative: stream newer revision finalized WITHOUT claim_evidence_state must not export older revision's C3 record.
		gapExec := "exec-rev-gap"
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: gapExec, RequestFingerprint: strings.Repeat("5", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		oldEvt, _ := json.Marshal(map[string]any{
			"schema_version": 2, "execution_id": gapExec, "event_id": "evt-gap-1", "seq": 1,
			"type": "message.completed", "source": "bot", "occurred_at": now.Format(time.RFC3339), "trace_id": "t",
			"public_payload": map[string]any{
				"message_id": "msg-gap-1", "output_revision": 1, "content_sha256": ansSHA,
				"chunk_index": 0, "chunk_count": 1,
				"claim_evidence_state":              citation.C3DeliveryUnavailable,
				"claim_evidence_unavailable_reason": "old_reason",
			},
		})
		newEvtNoC3, _ := json.Marshal(map[string]any{
			"schema_version": 2, "execution_id": gapExec, "event_id": "evt-gap-2", "seq": 2,
			"type": "message.completed", "source": "bot", "occurred_at": now.Format(time.RFC3339), "trace_id": "t",
			"public_payload": map[string]any{
				"message_id": "msg-gap-2", "output_revision": 2, "content_sha256": strings.Repeat("9", 64),
				"chunk_index": 0, "chunk_count": 1,
			},
		})
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: gapExec, EventID: "evt-gap-1", Seq: 1,
			EventType: "message.completed", EventJSON: string(oldEvt), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: gapExec, EventID: "evt-gap-2", Seq: 2,
			EventType: "message.completed", EventJSON: string(newEvtNoC3), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		gapSnap, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", gapExec, ClaimExportOptions{Scope: "stream"})
		if err != nil {
			t.Fatalf("gap snapshot failed: %v", err)
		}
		var gapBuf bytes.Buffer
		if err := WriteClaimExport(context.Background(), &gapBuf, gapSnap); err != nil {
			t.Fatalf("gap WriteClaimExport failed: %v", err)
		}
		gapRecs, err := citation.DecodeClaimExportJSONL(gapBuf.Bytes())
		if err != nil || len(gapRecs) != 1 ||
			gapRecs[0].BundleState != "unverified" ||
			gapRecs[0].Header.AnswerIdentity.OutputRevision == nil || *gapRecs[0].Header.AnswerIdentity.OutputRevision != 2 ||
			gapRecs[0].Header.IncompleteReason == nil || *gapRecs[0].Header.IncompleteReason == "old_reason" {
			t.Fatalf("gap export leaked older revision: recs=%+v err=%v", gapRecs, err)
		}

		// Negative: stream ref with mismatched MessageID fails closed.
		badRefExec := "exec-bad-ref-msg"
		badRef := largeRef
		badRef.AnswerIdentity.ExecutionID = badRefExec
		badRef.AnswerIdentity.MessageID = "msg-wrong"
		badRefRev := int64(1)
		badRef.AnswerIdentity.OutputRevision = &badRefRev
		badRefEvt, _ := json.Marshal(map[string]any{
			"schema_version": 2, "execution_id": badRefExec, "event_id": "evt-br-1", "seq": 1,
			"type": "message.completed", "source": "bot", "occurred_at": now.Format(time.RFC3339), "trace_id": "t",
			"public_payload": map[string]any{
				"message_id": "msg-right", "output_revision": 1, "content_sha256": ansSHA,
				"chunk_index": 0, "chunk_count": 1,
				"claim_evidence_state": citation.C3DeliveryReference,
				"claim_evidence_ref":   badRef,
			},
		})
		if err := gdb.Create(&model.QuestionAgentExecutionAdmission{
			UserName: "alice", ExecutionID: badRefExec, RequestFingerprint: strings.Repeat("6", 64),
			FingerprintVersion: 2, BotRunID: &runID, Status: "succeeded", TrackingHealth: "healthy",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.QuestionAgentExecutionEventV2{
			UserName: "alice", ExecutionID: badRefExec, EventID: "evt-br-1", Seq: 1,
			EventType: "message.completed", EventJSON: string(badRefEvt), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := NewService().BuildClaimExportSnapshot(context.Background(), "alice", badRefExec, ClaimExportOptions{Scope: "stream"}); !errors.Is(err, ErrClaimEvidenceIntegrity) {
			t.Fatalf("mismatched ref message_id err=%v, want ErrClaimEvidenceIntegrity", err)
		}
	})
}

func buildSyntheticLargeC3Bundle(t *testing.T, execID, msgID string, rev int64, rowCount int) (citation.EvidenceBundle, []byte, string) {
	t.Helper()
	answer := "OsSYN1 regulates stem height."
	ansSum := sha256.Sum256([]byte(answer))
	ansSHA := hex.EncodeToString(ansSum[:])
	occID := "occ-lg-1"
	ver := "v1"
	verSrc := "upstream"
	origin := "auto_suggested"
	pad := strings.Repeat("x", 220)
	rows := make([]citation.C3ClaimEvidenceRow, 0, rowCount)
	for i := 0; i < rowCount; i++ {
		docID := fmt.Sprintf("doc-lg-%05d", i)
		loc := fmt.Sprintf("section:results#p%d", i)
		snip := fmt.Sprintf("Row %05d %s", i, pad)
		title := fmt.Sprintf("Paper %05d", i)
		rows = append(rows, citation.C3ClaimEvidenceRow{
			ClaimID:            "claim-lg-1",
			Text:               answer,
			DocID:              &docID,
			Version:            &ver,
			VersionSource:      &verSrc,
			Locator:            &loc,
			Relation:           "supports",
			Snippet:            &snip,
			DocTitle:           &title,
			VerificationOrigin: &origin,
			Associations:       []citation.C3EvidenceAssociation{{OccurrenceID: &occID, SourceScope: "same_round_other"}},
		})
	}
	bundle := citation.EvidenceBundle{
		SchemaVersion: 2,
		AnswerIdentity: citation.C3AnswerIdentity{
			Kind:           "v2",
			ExecutionID:    execID,
			MessageID:      msgID,
			OutputRevision: &rev,
			AnswerSHA256:   ansSHA,
		},
		VerificationID:     "ver-lg-1",
		RecordKind:         "initial",
		ScopeSummary:       "Large streaming export verification.",
		InventoryStatus:    "complete",
		VerificationStatus: "complete",
		ClaimCount:         1,
		RowCount:           int64(rowCount),
		MaterialSummary:    []citation.C3MaterialSummaryEntry{},
		ClaimInventory: []citation.C3ClaimInventoryItem{
			{
				ClaimID:       "claim-lg-1",
				Text:          answer,
				Qualifiers:    []string{},
				InTargetScope: true,
				ScopeStatus:   "in_scope",
				CheckStatus:   "complete",
				Occurrences: []citation.C3ClaimOccurrence{
					{
						OccurrenceID:      occID,
						Quote:             answer,
						Context:           answer,
						Start:             0,
						End:               int64(len([]rune(answer))),
						CandidateLocators: []citation.C3CandidateLocator{},
						OriginalCitations: []citation.C3OriginalCitationCheck{},
					},
				},
			},
		},
		ClaimEvidence: rows,
	}
	canon, err := citation.CanonicalC3(bundle)
	if err != nil {
		t.Fatalf("CanonicalC3(large): %v", err)
	}
	sum := sha256.Sum256(canon)
	return bundle, canon, hex.EncodeToString(sum[:])
}
