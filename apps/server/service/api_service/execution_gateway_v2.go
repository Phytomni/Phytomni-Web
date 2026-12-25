package api_service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"phytomni-server/common/citation"
	rxBot "phytomni-server/external/bot"
	"phytomni-server/model"

	"gorm.io/gorm"
)

const (
	// MaxInlineClaimEvidenceBytes caps bounded inline resolution in ResolveClaimEvidence.
	// Larger bundles must stream via OpenExecutionTargetContentV2 and ReadClaimPage.
	MaxInlineClaimEvidenceBytes int64 = 1 << 20
	// MaxClaimEvidencePageBytes caps a single paged or view-renewal JSON response.
	MaxClaimEvidencePageBytes int64 = 2 << 20
)

var (
	// ErrClaimEvidenceTooLarge signals that a bundle exceeds the inline cap and
	// must be streamed or read via authorized pagination.
	ErrClaimEvidenceTooLarge = errors.New("claim evidence bundle exceeds inline limit")
	// ErrClaimEvidenceIntegrity signals a digest, length, count, identity, or
	// canonical-encoding mismatch for a C3 v2 payload.
	ErrClaimEvidenceIntegrity = errors.New("claim evidence integrity check failed")
	// ErrClaimEvidenceConflict signals conflicting C3 v2 payloads bound to the
	// same (execution_id, message_id, output_revision) key.
	ErrClaimEvidenceConflict = errors.New("claim evidence conflict for revision")
)

type claimEvidenceQueryClient interface {
	OpenExecutionTargetContentWithQueryV2(
		context.Context, string, string, string, string, rxBot.ClaimEvidenceContentQuery,
	) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, rxBot.ResponseMeta, error)
}

type nonV2ClaimEvidenceClient interface {
	OpenNonV2ClaimEvidenceArtifact(
		context.Context, string, rxBot.ClaimEvidenceContentQuery,
	) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, rxBot.ResponseMeta, error)
}

type executionDeliveryClient interface {
	ConfirmExecutionDeliveryReadbackV2(
		context.Context, string, string, rxBot.ExecutionDeliveryReadbackRequestV2,
	) (*rxBot.ExecutionDeliveryReadbackResponseV2, rxBot.ResponseMeta, error)
	StopPendingLateDeliveryV2(
		context.Context, string, string, rxBot.ExecutionStopLateDeliveryRequestV2,
	) (*rxBot.ExecutionStopLateDeliveryResponseV2, rxBot.ResponseMeta, error)
}

type WebExecutionSnapshotV2 struct {
	rxBot.ExecutionProjectionV2
	Stale         bool       `json:"stale"`
	Source        string     `json:"source"`
	LastContactAt *time.Time `json:"last_contact_at,omitempty"`
}

type WebExecutionEventPageV2 struct {
	rxBot.ExecutionEventPageV2
	Stale  bool   `json:"stale"`
	Source string `json:"source"`
}

type WebExecutionTargetResolutionV2 struct {
	SchemaVersion    int                     `json:"schema_version"`
	ExecutionID      string                  `json:"execution_id"`
	Target           rxBot.ExecutionTargetV2 `json:"target"`
	Resolution       string                  `json:"resolution"`
	MessageID        *int64                  `json:"message_id,omitempty"`
	ArtifactID       string                  `json:"artifact_id,omitempty"`
	Name             string                  `json:"name,omitempty"`
	MediaType        string                  `json:"media_type,omitempty"`
	SizeBytes        int64                   `json:"size_bytes,omitempty"`
	PreviewAvailable bool                    `json:"preview_available"`
	DeliveryURL      string                  `json:"delivery_url,omitempty"`
}

func admissionSnapshot(admission *executionAdmission) WebExecutionSnapshotV2 {
	trackingHealth := admission.TrackingHealth
	if trackingHealth == "" {
		trackingHealth = "pending"
	}
	projection := rxBot.ExecutionProjectionV2{
		SchemaVersion: 2, ExecutionID: admission.ExecutionID,
		Status: admission.Status, LatestSeq: admission.LatestCursor,
		OutputRevision: admission.ContentRevision, OutputOffset: admission.ContentOffset,
		OperationRevision: admission.DispatchRevision,
		TrackingHealth:    trackingHealth, ActiveSpanIDs: []string{}, Todos: []rxBot.ExecutionTodoItemV2{},
		Results: []rxBot.ExecutionResultItemV2{}, Targets: []rxBot.ExecutionTargetV2{},
		FailedWorkUnitIDs: []string{}, Warnings: []rxBot.ExecutionWarningV2{},
	}
	deliveryContractDegraded := false
	if admission.ProjectionJSON != "" {
		rawProjection := []byte(admission.ProjectionJSON)
		_ = json.Unmarshal(rawProjection, &projection)
		var envelope struct {
			DeliveryView json.RawMessage `json:"delivery_view"`
		}
		if json.Unmarshal(rawProjection, &envelope) == nil {
			trimmed := bytes.TrimSpace(envelope.DeliveryView)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				validated, err := rxBot.DecodeGenomeDeliveryView(trimmed)
				if err != nil {
					projection.DeliveryView = nil
					deliveryContractDegraded = true
				} else {
					projection.DeliveryView = validated
				}
			}
		}
	}
	if projection.SchemaVersion == 0 {
		projection.SchemaVersion = 2
	}
	if projection.ExecutionID == "" {
		projection.ExecutionID = admission.ExecutionID
	}
	// The admission row is the durable Web authority for dispatch and cached
	// projection progress. Re-apply its monotonic values after decoding the
	// optional Bot projection so an older JSON snapshot cannot hide a later
	// dispatch failure or make a terminal execution appear live again.
	projection.LatestSeq = max(projection.LatestSeq, admission.LatestCursor)
	projection.OutputRevision = max(projection.OutputRevision, admission.ContentRevision)
	projection.OutputOffset = max(projection.OutputOffset, admission.ContentOffset)
	projection.OperationRevision = max(projection.OperationRevision, admission.DispatchRevision)
	if admission.TrackingHealth != "" {
		projection.TrackingHealth = admission.TrackingHealth
	}
	if deliveryContractDegraded {
		projection.TrackingHealth = "contract_degraded"
	}
	if admission.TerminalStatus != nil {
		projection.Status = *admission.TerminalStatus
		projection.Terminal = &rxBot.ExecutionTerminalV2{
			Status:         *admission.TerminalStatus,
			EventID:        "web-terminal",
			ResultRevision: projection.OutputRevision,
		}
	}
	return WebExecutionSnapshotV2{
		ExecutionProjectionV2: projection,
		Stale:                 true,
		Source:                "web_cache",
		LastContactAt:         admission.LastBotContactAt,
	}
}

func (ps *Service) ExecutionSnapshotV2(ctx context.Context, username, executionID string) (*WebExecutionSnapshotV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	if admission.RunID != nil {
		projection, _, botErr := ps.executionRuntimeClient().GetExecutionSnapshotV2(ctx, username, executionID)
		if botErr == nil {
			now := time.Now().UTC()
			return &WebExecutionSnapshotV2{ExecutionProjectionV2: *projection, Source: "bot", LastContactAt: &now}, nil
		}
	}
	fallback := admissionSnapshot(admission)
	return &fallback, nil
}

// ExecutionStreamSnapshotV2 is the stream-only admission gate. A browser may
// subscribe immediately after minting its execution id, before the concurrent
// message POST has committed the owner admission. Bounded waiting here keeps
// that one canonical subscription alive without changing point-in-time GET
// semantics (unknown snapshot GETs still return 404 immediately).
func (ps *Service) ExecutionStreamSnapshotV2(ctx context.Context, username, executionID string) (*WebExecutionSnapshotV2, error) {
	if _, err := awaitExecutionAdmission(ctx, username, executionID); err != nil {
		return nil, err
	}
	return ps.ExecutionSnapshotV2(ctx, username, executionID)
}

func cachedExecutionEventsV2(ctx context.Context, username, executionID string, afterSeq int64, limit int) (*WebExecutionEventPageV2, error) {
	var rows []model.QuestionAgentExecutionEventV2
	if err := model.DB(ctx).Where("user_name = ? AND execution_id = ? AND seq > ?", username, executionID, afterSeq).
		Order("seq ASC").Limit(limit + 1).Find(&rows).Error; err != nil {
		return nil, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]rxBot.ExecutionEventV2, 0, len(rows))
	next := afterSeq
	for _, row := range rows {
		var event rxBot.ExecutionEventV2
		if json.Unmarshal([]byte(row.EventJSON), &event) != nil {
			continue
		}
		if err := normalizeProjectedEventCitationReferences(&event); err != nil {
			return nil, err
		}
		items = append(items, event)
		next = event.Seq
	}
	return &WebExecutionEventPageV2{
		ExecutionEventPageV2: rxBot.ExecutionEventPageV2{
			SchemaVersion: 2, ExecutionID: executionID, Items: items,
			NextAfterSeq: next, HasMore: hasMore, Gaps: []rxBot.ExecutionSequenceGapV2{},
		},
		Stale: true, Source: "web_cache",
	}, nil
}

func (ps *Service) ExecutionEventsPageV2(ctx context.Context, username, executionID string, afterSeq int64, limit int) (*WebExecutionEventPageV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	if admission.RunID != nil {
		page, _, botErr := ps.executionRuntimeClient().GetExecutionEventsV2(ctx, username, executionID, afterSeq, limit)
		if botErr == nil {
			for index := range page.Items {
				if err := normalizeProjectedEventCitationReferences(&page.Items[index]); err != nil {
					return nil, err
				}
			}
			return &WebExecutionEventPageV2{ExecutionEventPageV2: *page, Source: "bot"}, nil
		}
	}
	return cachedExecutionEventsV2(ctx, username, executionID, afterSeq, limit)
}

func (ps *Service) ExecutionEventDetailV2(ctx context.Context, username, executionID, eventID string) (*rxBot.ExecutionEventV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	if admission.RunID != nil {
		event, _, botErr := ps.executionRuntimeClient().GetExecutionEventV2(ctx, username, executionID, eventID)
		if botErr == nil {
			if err := normalizeProjectedEventCitationReferences(event); err != nil {
				return nil, err
			}
			return event, nil
		}
	}
	var row model.QuestionAgentExecutionEventV2
	result := model.DB(ctx).Where("user_name = ? AND execution_id = ? AND event_id = ?", username, executionID, eventID).Take(&row)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return nil, ErrExecutionRunOwnership
	}
	if result.Error != nil {
		return nil, result.Error
	}
	var event rxBot.ExecutionEventV2
	if err := json.Unmarshal([]byte(row.EventJSON), &event); err != nil {
		return nil, err
	}
	if err := normalizeProjectedEventCitationReferences(&event); err != nil {
		return nil, err
	}
	return &event, nil
}

func (ps *Service) ExecutionOperationDetailV2(ctx context.Context, username, executionID, operationID string) (*rxBot.ExecutionOperationRecordV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	if admission.RunID != nil {
		operation, _, botErr := ps.executionRuntimeClient().GetExecutionOperationV2(ctx, username, executionID, operationID)
		if botErr == nil {
			return operation, nil
		}
	}
	if admission.ProjectionJSON == "" {
		return nil, ErrExecutionRunOwnership
	}
	var projection rxBot.ExecutionProjectionV2
	if err := json.Unmarshal([]byte(admission.ProjectionJSON), &projection); err != nil {
		return nil, err
	}
	for _, operation := range projection.Operations {
		if operation.SchemaVersion == 1 && operation.OperationID == operationID {
			return &operation, nil
		}
	}
	return nil, ErrExecutionRunOwnership
}

func (ps *Service) ExecutionTargetResolutionV2(ctx context.Context, username, executionID, kind, targetID string) (*WebExecutionTargetResolutionV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	target, _, err := ps.executionRuntimeClient().ResolveExecutionTargetV2(ctx, username, executionID, kind, targetID)
	if err != nil {
		return nil, err
	}
	result := &WebExecutionTargetResolutionV2{
		SchemaVersion: target.SchemaVersion, ExecutionID: target.ExecutionID,
		Target: target.Target, Resolution: target.Resolution,
		Name: target.Name, MediaType: target.MediaType, SizeBytes: target.SizeBytes,
	}
	if target.DeliveryAvailable {
		result.PreviewAvailable = true
		result.DeliveryURL = "/api/v1/executions/" + url.PathEscape(executionID) +
			"/targets/" + url.PathEscape(kind) + "/" + url.PathEscape(targetID) + "/content"
	}
	if admission.MessageID == nil || admission.DialogueID == nil {
		return result, nil
	}
	links, err := ps.conversationArtifactLinks(ctx, username, *admission.DialogueID, *admission.MessageID)
	if err != nil {
		return nil, err
	}
	matchName := ""
	var cached []model.QuestionAgentExecutionEventV2
	if err := model.DB(ctx).Where("user_name = ? AND execution_id = ?", username, executionID).
		Order("seq DESC").Limit(500).Find(&cached).Error; err != nil {
		return nil, err
	}
	for _, row := range cached {
		var event rxBot.ExecutionEventV2
		if json.Unmarshal([]byte(row.EventJSON), &event) != nil || event.Target == nil || event.Target.Kind != kind || event.Target.ID != targetID {
			continue
		}
		matchName, _ = event.PublicPayload["name"].(string)
		break
	}
	for _, link := range links {
		if link.ID != targetID && (matchName == "" || link.Name != matchName) {
			continue
		}
		result.MessageID = admission.MessageID
		result.ArtifactID = link.ID
		result.Name = link.Name
		result.MediaType = link.MediaType
		result.PreviewAvailable = true
		break
	}
	return result, nil
}

func (ps *Service) ExecutionTraceResolutionV1(ctx context.Context, username, executionID, targetID string, afterSeq int64, limit int) (*rxBot.ExecutionTraceResolutionV1, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	trace, _, err := ps.executionRuntimeClient().ResolveExecutionTraceV1(
		ctx, username, executionID, targetID, afterSeq, limit,
	)
	if err != nil {
		var apiErr *rxBot.APIError
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return nil, ErrExecutionRunOwnership
		}
		return nil, err
	}
	return trace, nil
}

func (ps *Service) authorizeClaimEvidenceTarget(ctx context.Context, username, executionID, kind, targetID string) error {
	if strings.TrimSpace(username) == "" {
		return ErrExecutionRunOwnership
	}
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return ErrExecutionRunOwnership
	}
	resolution, _, err := ps.executionRuntimeClient().ResolveExecutionTargetV2(ctx, username, executionID, kind, targetID)
	if err != nil {
		return err
	}
	if resolution == nil || !resolution.DeliveryAvailable {
		return ErrExecutionRunOwnership
	}
	return nil
}

func validateClaimEvidenceContentQuery(query rxBot.ClaimEvidenceContentQuery) error {
	switch query.View {
	case "":
		if query.ClaimID != "" || query.Cursor != "" || query.PageSize != 0 {
			return errors.New("invalid claim evidence query")
		}
		return nil
	case "inventory":
		if query.ClaimID != "" {
			return errors.New("inventory view forbids claim_id")
		}
	case "detail":
		if strings.TrimSpace(query.ClaimID) == "" || len(query.ClaimID) > 128 {
			return errors.New("detail view requires claim_id")
		}
	case "renew":
		if query.ClaimID != "" || query.Cursor != "" || query.PageSize != 0 {
			return errors.New("renew view forbids paging arguments")
		}
		return nil
	default:
		return errors.New("invalid claim evidence view")
	}
	if len(query.Cursor) > 1024 {
		return errors.New("invalid claim evidence cursor")
	}
	if query.PageSize < 0 || query.PageSize > 200 {
		return errors.New("invalid claim evidence page_size")
	}
	return nil
}

func (ps *Service) OpenExecutionTargetContentV2(ctx context.Context, username, executionID, kind, targetID string) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, error) {
	return ps.OpenExecutionTargetContentWithQueryV2(ctx, username, executionID, kind, targetID, rxBot.ClaimEvidenceContentQuery{})
}

// OpenExecutionTargetContentWithQueryV2 enforces the shared owner, execution,
// and target authorization check for streaming downloads, paging, and view renewal.
func (ps *Service) OpenExecutionTargetContentWithQueryV2(
	ctx context.Context,
	username, executionID, kind, targetID string,
	query rxBot.ClaimEvidenceContentQuery,
) (io.ReadCloser, rxBot.ExecutionTargetContentMetadataV2, error) {
	ctx = DetachGinContext(ctx)
	if err := validateClaimEvidenceContentQuery(query); err != nil {
		return nil, rxBot.ExecutionTargetContentMetadataV2{}, err
	}
	if err := ps.authorizeClaimEvidenceTarget(ctx, username, executionID, kind, targetID); err != nil {
		return nil, rxBot.ExecutionTargetContentMetadataV2{}, err
	}
	client := ps.executionRuntimeClient()
	if queryClient, ok := client.(claimEvidenceQueryClient); ok {
		body, metadata, _, err := queryClient.OpenExecutionTargetContentWithQueryV2(ctx, username, executionID, kind, targetID, query)
		return body, metadata, err
	}
	if query.View != "" {
		return nil, rxBot.ExecutionTargetContentMetadataV2{}, errors.New("claim evidence query proxy unavailable")
	}
	body, metadata, _, err := client.OpenExecutionTargetContentV2(ctx, username, executionID, kind, targetID)
	return body, metadata, err
}

func checkClaimEvidenceHeaders(ref citation.EvidenceRef, meta rxBot.ExecutionTargetContentMetadataV2) error {
	if meta.ClaimEvidenceSHA256 != "" && meta.ClaimEvidenceSHA256 != ref.ContentSHA256 {
		return fmt.Errorf("%w: header sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimEvidenceViewID != "" && meta.ClaimEvidenceViewID != ref.ViewID {
		return fmt.Errorf("%w: header view_id mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.HasContentLength && meta.ContentLength != ref.SizeBytes {
		return fmt.Errorf("%w: header content-length mismatch", ErrClaimEvidenceIntegrity)
	}
	return nil
}

func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return replacer.Replace(value)
}

func matchNonV2RefInJSON(raw []byte, ref citation.EvidenceRef, depth int) bool {
	if depth > 2 {
		return false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	if _, err := citation.DecodeStrictC3JSON(trimmed, "owner_binding"); err != nil {
		return false
	}
	if decoded, err := citation.DecodeEvidenceRef(trimmed); err == nil {
		return citation.EvidenceRefEqual(decoded, ref)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return false
	}
	if rawState, hasState := fields["delivery_state"]; hasState {
		var state string
		if json.Unmarshal(bytes.TrimSpace(rawState), &state) != nil || state != citation.C3DeliveryReference {
			return false
		}
	}
	if rawRef, hasRef := fields["claim_evidence_ref"]; hasRef {
		refTrimmed := bytes.TrimSpace(rawRef)
		if len(refTrimmed) > 0 && !bytes.Equal(refTrimmed, []byte("null")) {
			decoded, err := citation.DecodeEvidenceRef(refTrimmed)
			if err == nil && citation.EvidenceRefEqual(decoded, ref) {
				return true
			}
			return false
		}
	}
	if rawNested, hasNested := fields["claim_evidence"]; hasNested {
		return matchNonV2RefInJSON(rawNested, ref, depth+1)
	}
	return false
}

func authorizeNonV2ClaimEvidenceOwner(ctx context.Context, owner string, ref citation.EvidenceRef) error {
	gdb := model.DB(ctx)
	if gdb == nil {
		return ErrExecutionRunOwnership
	}
	pattern := "%" + escapeLikePattern(ref.ID) + "%"
	var logs []struct {
		Answer string `gorm:"column:answer"`
	}
	if err := gdb.WithContext(ctx).Table("question_agent_logs").
		Select("answer").
		Where("user_name = ? AND delete_at IS NULL AND answer LIKE ? ESCAPE '!'", owner, pattern).
		Find(&logs).Error; err != nil {
		return err
	}
	for _, row := range logs {
		if matchNonV2RefInJSON([]byte(row.Answer), ref, 0) {
			return nil
		}
	}
	var messages []struct {
		ClaimEvidenceJSON string `gorm:"column:claim_evidence_json"`
		TargetJSON        string `gorm:"column:target_json"`
	}
	if err := gdb.WithContext(ctx).Table("conversation_messages_v2").
		Select("claim_evidence_json", "target_json").
		Where("user_name = ? AND delete_at IS NULL AND visibility <> ? AND (claim_evidence_json LIKE ? ESCAPE '!' OR target_json LIKE ? ESCAPE '!')", owner, "internal", pattern, pattern).
		Find(&messages).Error; err != nil {
		return err
	}
	for _, row := range messages {
		if matchNonV2RefInJSON([]byte(row.ClaimEvidenceJSON), ref, 0) ||
			matchNonV2RefInJSON([]byte(row.TargetJSON), ref, 0) {
			return nil
		}
	}
	return ErrExecutionRunOwnership
}

func VerifyClaimEvidencePageBytes(
	executionID string,
	query rxBot.ClaimEvidenceContentQuery,
	meta rxBot.ExecutionTargetContentMetadataV2,
	raw []byte,
) (citation.EvidencePage, error) {
	if int64(len(raw)) > MaxClaimEvidencePageBytes {
		return citation.EvidencePage{}, ErrClaimEvidenceTooLarge
	}
	page, err := citation.DecodeEvidencePage(raw)
	if err != nil {
		return citation.EvidencePage{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if page.View != query.View {
		return citation.EvidencePage{}, fmt.Errorf("%w: page view mismatch", ErrClaimEvidenceIntegrity)
	}
	if query.View == "detail" && (page.ClaimID == nil || *page.ClaimID != query.ClaimID) {
		return citation.EvidencePage{}, fmt.Errorf("%w: page claim_id mismatch", ErrClaimEvidenceIntegrity)
	}
	if page.AnswerIdentity.Kind != "v2" || page.AnswerIdentity.ExecutionID != executionID {
		return citation.EvidencePage{}, fmt.Errorf("%w: page execution mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimEvidenceSHA256 != "" && meta.ClaimEvidenceSHA256 != page.ContentSHA256 {
		return citation.EvidencePage{}, fmt.Errorf("%w: header content_sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimEvidenceViewID != "" && meta.ClaimEvidenceViewID != page.ViewID {
		return citation.EvidencePage{}, fmt.Errorf("%w: header view_id mismatch", ErrClaimEvidenceIntegrity)
	}
	return page, nil
}

func VerifyClaimEvidenceRenewalBytes(
	executionID, expectedVerificationID string,
	meta rxBot.ExecutionTargetContentMetadataV2,
	raw []byte,
) (citation.ViewRenewalResult, error) {
	if int64(len(raw)) > MaxClaimEvidencePageBytes {
		return citation.ViewRenewalResult{}, ErrClaimEvidenceTooLarge
	}
	result, err := citation.DecodeViewRenewalResult(raw)
	if err != nil {
		return citation.ViewRenewalResult{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if expectedVerificationID != "" && result.VerificationID != expectedVerificationID {
		return citation.ViewRenewalResult{}, fmt.Errorf("%w: verification_id mismatch", ErrClaimEvidenceIntegrity)
	}
	if result.ClaimEvidenceRef.AnswerIdentity.Kind != "v2" ||
		result.ClaimEvidenceRef.AnswerIdentity.ExecutionID != executionID {
		return citation.ViewRenewalResult{}, fmt.Errorf("%w: renewed ref execution mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimEvidenceSHA256 != "" && meta.ClaimEvidenceSHA256 != result.ClaimEvidenceRef.ContentSHA256 {
		return citation.ViewRenewalResult{}, fmt.Errorf("%w: header content_sha256 mismatch", ErrClaimEvidenceIntegrity)
	}
	if meta.ClaimEvidenceViewID != "" && meta.ClaimEvidenceViewID != result.ClaimEvidenceRef.ViewID {
		return citation.ViewRenewalResult{}, fmt.Errorf("%w: header view_id mismatch", ErrClaimEvidenceIntegrity)
	}
	return result, nil
}

// ResolveClaimEvidence resolves a bounded inline C3 v2 EvidenceRef after
// enforcing owner/execution authorization and verifying exact size_bytes,
// content_sha256, canonical JSON encoding, counts, identity, and schema.
func ResolveClaimEvidence(ctx context.Context, owner string, ref citation.EvidenceRef) (citation.EvidenceBundle, error) {
	return NewService().ResolveClaimEvidence(ctx, owner, ref)
}

// ResolveClaimEvidence resolves a bounded inline C3 v2 EvidenceRef using this
// Service's configured runtime client.
func (ps *Service) ResolveClaimEvidence(ctx context.Context, owner string, ref citation.EvidenceRef) (citation.EvidenceBundle, error) {
	if strings.TrimSpace(owner) == "" {
		return citation.EvidenceBundle{}, ErrExecutionRunOwnership
	}
	if err := citation.ValidateEvidenceRef(ref); err != nil {
		return citation.EvidenceBundle{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if ref.SizeBytes > MaxInlineClaimEvidenceBytes {
		return citation.EvidenceBundle{}, ErrClaimEvidenceTooLarge
	}
	var body io.ReadCloser
	var meta rxBot.ExecutionTargetContentMetadataV2
	var err error
	if ref.AnswerIdentity.Kind == "v2" {
		body, meta, err = ps.OpenExecutionTargetContentV2(ctx, owner, ref.AnswerIdentity.ExecutionID, "artifact", ref.ID)
	} else {
		if err := authorizeNonV2ClaimEvidenceOwner(ctx, owner, ref); err != nil {
			return citation.EvidenceBundle{}, err
		}
		client, ok := ps.executionRuntimeClient().(nonV2ClaimEvidenceClient)
		if !ok {
			return citation.EvidenceBundle{}, errors.New("non-v2 claim evidence client unavailable")
		}
		body, meta, _, err = client.OpenNonV2ClaimEvidenceArtifact(ctx, ref.ID, rxBot.ClaimEvidenceContentQuery{})
	}
	if err != nil {
		return citation.EvidenceBundle{}, err
	}
	defer body.Close()
	if err := checkClaimEvidenceHeaders(ref, meta); err != nil {
		return citation.EvidenceBundle{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(body, ref.SizeBytes+1))
	if err != nil {
		return citation.EvidenceBundle{}, err
	}
	bundle, err := citation.VerifyEvidenceBundleBytes(ref, raw)
	if err != nil {
		return citation.EvidenceBundle{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return bundle, nil
}

// ReadClaimPage fetches and strictly verifies one authorized inventory or detail
// page bound to ref, owner, and executionID.
func (ps *Service) ReadClaimPage(
	ctx context.Context,
	owner, executionID string,
	ref citation.EvidenceRef,
	claimID, cursor string,
	pageSize int,
) (citation.EvidencePage, error) {
	if strings.TrimSpace(owner) == "" {
		return citation.EvidencePage{}, ErrExecutionRunOwnership
	}
	if err := citation.ValidateEvidenceRef(ref); err != nil {
		return citation.EvidencePage{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	if ref.AnswerIdentity.Kind != "v2" || ref.AnswerIdentity.ExecutionID != executionID {
		return citation.EvidencePage{}, ErrExecutionRunOwnership
	}
	view := "inventory"
	if claimID != "" {
		view = "detail"
	}
	query := rxBot.ClaimEvidenceContentQuery{
		View: view, ClaimID: claimID, Cursor: cursor, PageSize: pageSize,
	}
	body, meta, err := ps.OpenExecutionTargetContentWithQueryV2(ctx, owner, executionID, "artifact", ref.ID, query)
	if err != nil {
		return citation.EvidencePage{}, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, MaxClaimEvidencePageBytes+1))
	if err != nil {
		return citation.EvidencePage{}, err
	}
	page, err := VerifyClaimEvidencePageBytes(executionID, query, meta, raw)
	if err != nil {
		return citation.EvidencePage{}, err
	}
	if err := citation.VerifyEvidencePageMatchesRef(ref, page, view, claimID); err != nil {
		return citation.EvidencePage{}, fmt.Errorf("%w: %v", ErrClaimEvidenceIntegrity, err)
	}
	return page, nil
}

// RenewClaimEvidenceView re-authorizes and renews an expired or permission-changed
// C3 v2 view reference for the authenticated owner and execution.
func (ps *Service) RenewClaimEvidenceView(
	ctx context.Context,
	owner, executionID, targetID, expectedVerificationID string,
) (citation.ViewRenewalResult, error) {
	body, meta, err := ps.OpenExecutionTargetContentWithQueryV2(
		ctx, owner, executionID, "artifact", targetID,
		rxBot.ClaimEvidenceContentQuery{View: "renew"},
	)
	if err != nil {
		return citation.ViewRenewalResult{}, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, MaxClaimEvidencePageBytes+1))
	if err != nil {
		return citation.ViewRenewalResult{}, err
	}
	return VerifyClaimEvidenceRenewalBytes(executionID, expectedVerificationID, meta, raw)
}

func (ps *Service) ExecutionActionV2(ctx context.Context, username, executionID string, request rxBot.ExecutionActionRequestV2) (*rxBot.ExecutionOperationResponseV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	response, meta, err := ps.executionRuntimeClient().PostExecutionActionV2(ctx, username, executionID, request)
	if err == nil && response != nil {
		intervention := ReliabilityInterventionResolved
		if normalizeComputeOutcome(response.Status) == ReliabilityComputeWaitingInput {
			intervention = ReliabilityInterventionRequired
		}
		_ = UpdateReliabilityLedger(ctx, ReliabilityLedgerUpdate{
			Username:          username,
			ExecutionID:       executionID,
			BotRequestID:      meta.BotRequestID,
			ComputeOutcome:    normalizeComputeOutcome(response.Status),
			HumanIntervention: intervention,
			ForceIntervention: true,
		})
	}
	return response, err
}

var ErrExecutionCancelConflict = errors.New("execution cannot be cancelled locally")

func (ps *Service) ExecutionCancelV2(ctx context.Context, username, executionID string, request rxBot.ExecutionCancelRequestV2) (*rxBot.ExecutionOperationResponseV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	if admission.RunID == nil {
		confirmed := &rxBot.ExecutionOperationResponseV2{
			SchemaVersion: 2, ExecutionID: executionID, RequestID: request.RequestID,
			Status: "cancelled", CancellationOutcome: "confirmed",
		}
		if admission.TerminalStatus != nil && *admission.TerminalStatus == "cancelled" {
			return confirmed, nil
		}
		now := time.Now().UTC()
		err = model.DB(ctx).Transaction(func(tx *gorm.DB) error {
			// A missing run ID does not exclude a worker claim or a lost Bot acknowledgement.
			// Only the latest boundary is stored, so earlier attempts may be uncertain.
			result := tx.Model(&model.QuestionAgentExecutionOutbox{}).
				Where("user_name = ? AND execution_id = ?", username, executionID).
				Where("(state = ? AND attempts = 0) OR (state = ? AND attempts = 1 AND boundary_state = ?)", "pending", "retry", dispatchBoundaryNotEntered).
				Updates(map[string]any{"state": "cancelled", "revision": gorm.Expr("revision + 1"), "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrExecutionCancelConflict
			}
			result = tx.Model(&model.QuestionAgentExecutionAdmission{}).
				Where("user_name = ? AND execution_id = ? AND bot_run_id IS NULL AND terminal_status IS NULL", username, executionID).
				Updates(map[string]any{"status": "cancelled", "terminal_status": "cancelled", "terminal_at": now, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrExecutionCancelConflict
			}
			if err := tx.Model(&model.ConversationTurnV2{}).
				Where("user_name = ? AND execution_id = ? AND delete_at IS NULL", username, executionID).
				Updates(map[string]any{"status": "cancelled", "updated_at": now}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.ConversationMessageV2{}).
				Where("user_name = ? AND execution_id = ? AND message_type = ? AND delete_at IS NULL", username, executionID, "assistant").
				Updates(map[string]any{"status": "cancelled", "updated_at": now}).Error; err != nil {
				return err
			}
			return updateReliabilityLedgerTx(ctx, tx, ReliabilityLedgerUpdate{
				Username:        username,
				ExecutionID:     executionID,
				ComputeOutcome:  ReliabilityComputeCancelled,
				DeliveryOutcome: ReliabilityDeliveryNotApplicable,
				OccurredAt:      now,
			})
		})
		if errors.Is(err, ErrExecutionCancelConflict) {
			// A competing cancellation can commit between authorization and the conditional update.
			current, readErr := authorizeExecution(ctx, username, executionID)
			if readErr != nil {
				return nil, readErr
			}
			if current.RunID == nil && current.TerminalStatus != nil && *current.TerminalStatus == "cancelled" {
				return confirmed, nil
			}
		}
		if err != nil {
			return nil, err
		}
		return confirmed, nil
	}
	response, meta, err := ps.executionRuntimeClient().CancelExecutionV2(ctx, username, executionID, request)
	if err == nil && response != nil && normalizeComputeOutcome(response.Status) == ReliabilityComputeCancelled {
		_ = UpdateReliabilityLedger(ctx, ReliabilityLedgerUpdate{
			Username:        username,
			ExecutionID:     executionID,
			BotRequestID:    meta.BotRequestID,
			ComputeOutcome:  ReliabilityComputeCancelled,
			DeliveryOutcome: ReliabilityDeliveryFailed,
		})
	}
	return response, err
}

func (ps *Service) OpenExecutionStreamV2(ctx context.Context, username, executionID string, afterSeq, afterRevision, afterOffset int64) (io.ReadCloser, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	body, _, err := ps.executionRuntimeClient().OpenExecutionStreamV2(ctx, username, executionID, afterSeq, afterRevision, afterOffset)
	return body, err
}

func (ps *Service) ExecutionAdmissionBinding(ctx context.Context, username, executionID string) (*executionAdmission, error) {
	return authorizeExecution(ctx, username, executionID)
}

func updateCachedAdmissionDeliveryView(
	ctx context.Context,
	username, executionID string,
	deliveryView *rxBot.GenomeDeliveryView,
) (*rxBot.ExecutionProjectionV2, error) {
	if deliveryView == nil {
		return nil, nil
	}
	if err := rxBot.ValidateGenomeDeliveryView(deliveryView); err != nil {
		return nil, err
	}
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil {
		return nil, err
	}
	snapshot := admissionSnapshot(admission).ExecutionProjectionV2
	snapshot.DeliveryView = deliveryView
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if err := model.DB(ctx).Model(&model.QuestionAgentExecutionAdmission{}).
		Where("user_name = ? AND execution_id = ?", username, executionID).
		Updates(map[string]any{
			"projection_json": string(encoded),
			"updated_at":      now,
		}).Error; err != nil {
		return nil, err
	}
	return &snapshot, nil
}

// ConfirmExecutionDeliveryReadbackV2 verifies that the execution is persisted
// and readable by its authenticated owner in Web, then idempotently confirms
// web_owner_readable with Bot. If confirmation fails or Bot omits an updated
// delivery_view, Web never marks web_owner_readable=true locally.
func (ps *Service) ConfirmExecutionDeliveryReadbackV2(
	ctx context.Context,
	username, executionID, webEffectiveAt string,
) (*rxBot.ExecutionDeliveryReadbackResponseV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	if strings.TrimSpace(admission.ProjectionJSON) == "" {
		return nil, errors.New("delivery readback requires persisted owner projection")
	}
	client, ok := ps.executionRuntimeClient().(executionDeliveryClient)
	if !ok {
		return nil, errors.New("delivery readback client unavailable")
	}
	if strings.TrimSpace(webEffectiveAt) == "" {
		webEffectiveAt = time.Now().UTC().Format(time.RFC3339)
	}
	response, meta, err := client.ConfirmExecutionDeliveryReadbackV2(
		ctx,
		username,
		executionID,
		rxBot.ExecutionDeliveryReadbackRequestV2{
			WebOwnerReadable: true,
			WebEffectiveAt:   webEffectiveAt,
		},
	)
	if err != nil {
		return nil, err
	}
	if response == nil || !response.WebOwnerReadable {
		return nil, errors.New("bot did not confirm web_owner_readable")
	}
	if response.DeliveryView != nil {
		updatedProjection, updateErr := updateCachedAdmissionDeliveryView(ctx, username, executionID, response.DeliveryView)
		if updateErr != nil {
			return nil, updateErr
		}
		if updatedProjection != nil {
			deliveryOutcome, deliveryErrCode := projectionDeliveryOutcomeV2(updatedProjection, nil, true)
			_ = UpdateReliabilityLedger(ctx, ReliabilityLedgerUpdate{
				Username:        username,
				ExecutionID:     executionID,
				BotRequestID:    meta.BotRequestID,
				DeliveryOutcome: deliveryOutcome,
				ErrorCode:       deliveryErrCode,
				ClearErrorCode:  deliveryErrCode == "" && deliveryOutcome == ReliabilityDeliveryReady,
			})
		}
	}
	return response, nil
}

// StopExecutionPendingLateDeliveryV2 authorizes the authenticated owner and
// relays stop_pending_late_delivery to Bot without altering historical service
// verdicts, terminal execution status, or formal deliverables.
func (ps *Service) StopExecutionPendingLateDeliveryV2(
	ctx context.Context,
	username, executionID string,
	request rxBot.ExecutionStopLateDeliveryRequestV2,
) (*rxBot.ExecutionStopLateDeliveryResponseV2, error) {
	admission, err := authorizeExecution(ctx, username, executionID)
	if err != nil || admission.RunID == nil {
		return nil, ErrExecutionRunOwnership
	}
	client, ok := ps.executionRuntimeClient().(executionDeliveryClient)
	if !ok {
		return nil, errors.New("delivery control client unavailable")
	}
	response, _, err := client.StopPendingLateDeliveryV2(ctx, username, executionID, request)
	if err != nil {
		return nil, err
	}
	if response != nil && response.DeliveryView != nil {
		if _, updateErr := updateCachedAdmissionDeliveryView(ctx, username, executionID, response.DeliveryView); updateErr != nil {
			return nil, updateErr
		}
	}
	return response, nil
}
