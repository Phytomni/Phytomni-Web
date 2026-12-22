package api_handler

import (
	"net/http"
	"strings"
	"testing"

	"phytomni-server/service/api_service"
)

func TestParseVerificationRequest(t *testing.T) {
	if got, ok := parseVerificationRequest(""); !ok || got != nil {
		t.Fatalf("empty verification = (%v, %v), want (nil, true)", got, ok)
	}

	sel, ok := parseVerificationRequest(`{"request_kind":"initial","mode":"selected","targets":{"section_ids":["sec-1"],"quotes":[],"claim_ids":["claim-1"]},"supplement":true}`)
	if !ok || sel == nil || sel.RequestKind != "initial" || sel.Mode == nil || *sel.Mode != "selected" || sel.Supplement == nil || !*sel.Supplement {
		t.Fatalf("selected verification failed: got=(%v, %v)", sel, ok)
	}

	recheck, ok := parseVerificationRequest(`{"request_kind":"recheck","recheck_of":"ver-parent-1"}`)
	if !ok || recheck == nil || recheck.RequestKind != "recheck" || recheck.RecheckOf == nil || *recheck.RecheckOf != "ver-parent-1" {
		t.Fatalf("recheck verification failed: got=(%v, %v)", recheck, ok)
	}

	for _, bad := range []string{
		`[]`,
		`{"request_kind":"initial","mode":"selected","targets":{"section_ids":[],"quotes":[],"claim_ids":[]}}`,
		`{"request_kind":"recheck","mode":"all","recheck_of":"ver-parent-1"}`,
		`{"request_kind":"initial","mode":"all","claim_text":"alias"}`,
		`{"request_kind":"initial","mode":"all","mode":"auto"}`,
		strings.Repeat("x", 64*1024+1),
	} {
		if got, ok := parseVerificationRequest(bad); ok || got != nil {
			t.Fatalf("invalid verification %q accepted: (%v, %v)", bad, got, ok)
		}
	}
}

func TestQueryHandlerRejectsMalformedVerificationBeforeDispatch(t *testing.T) {
	c, w := newChatQueryHandlerRequest(t, map[string]string{
		"query":        "Summarize OsSYN1 drought tolerance",
		"mode":         "expert",
		"tool":         "KnowledgeAgent",
		"verification": `{"request_kind":"initial","mode":"selected","targets":{"section_ids":[],"quotes":[],"claim_ids":[]}}`,
	})
	(&Handler{service: &api_service.Service{}}).Query(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("malformed verification status = %d, body=%s; want 400", w.Code, w.Body.String())
	}
	if got := w.Header().Get("X-Phyto-Dispatch-State"); got != "not-started" {
		t.Fatalf("X-Phyto-Dispatch-State = %q, want not-started", got)
	}
}
