import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import type { EvidenceRef } from "@/utils/claim-evidence-v2";
import {
  canonicalizeC3Json,
  decodeEvidenceBundle,
  decodeEvidencePage,
  sha256Hex,
} from "@/utils/claim-evidence-v2";
import {
  ClaimEvidenceAccessError,
  clearClaimEvidenceCache,
  downloadVerifiedClaimEvidenceBundle,
  getClaimEvidenceCacheSize,
  loadClaimPage,
  renewClaimView,
} from "@/views/chat/claimEvidence";
import { downloadVerifiedExecutionClaimEvidence } from "@/views/chat/executionArtifactDownload";
import {
  applyExecutionEvent,
  createExecutionRunState,
  decodeExecutionEvent,
} from "@/views/chat/streaming/executionEvents";
import {
  initReducerState,
  reduceAGUIEvent,
} from "@/views/chat/streaming/eventReducer";
import { useSendMessage } from "@/views/chat/composables/useSendMessage";
import { useSelectChat } from "@/views/chat/composables/useSelectChat";
import { useChatStates } from "@/views/chat/composables/useChatStates";
import {
  parseExecutionSSEFrame,
  useExecutionEvents,
} from "@/views/chat/composables/useExecutionEvents";
import { decodeQueryData } from "@/api/types";
import type { Chat } from "@/views/chat/types";

const saveAsMock = vi.fn();
vi.mock("file-saver", () => ({
  saveAs: (...args: unknown[]) => saveAsMock(...args),
}));

const getQueryAbortableMock = vi.fn();
const getAnswerCheckMock = vi.fn();
const getConversationHistoryV2Mock = vi.fn();
vi.mock("@/api/chat", () => ({
  getQueryAbortable: (...args: unknown[]) => getQueryAbortableMock(...args),
  getAnswerCheck: (...args: unknown[]) => getAnswerCheckMock(...args),
  getConversationHistoryV2: (...args: unknown[]) =>
    getConversationHistoryV2Mock(...args),
  getExecutionTargetFile: vi.fn(),
}));

vi.mock("element-plus", () => ({
  ElMessage: {
    warning: vi.fn(),
    error: vi.fn(),
    success: vi.fn(),
  },
  ElMessageBox: {
    confirm: vi.fn(),
  },
}));

const ANSWER_SHA_R1 = "1".repeat(64);
const ANSWER_SHA_R2 = "2".repeat(64);
const CONTENT_SHA_1 = "a".repeat(64);
const CONTENT_SHA_2 = "b".repeat(64);

function makeRef(overrides: Partial<EvidenceRef> = {}): EvidenceRef {
  return {
    kind: "artifact",
    id: "art-1",
    artifact_type: "claim_evidence",
    schema_version: 2,
    answer_identity: {
      kind: "v2",
      execution_id: "exec-1",
      message_id: "msg-1",
      output_revision: 1,
      answer_sha256: ANSWER_SHA_R1,
    },
    verification_id: "ver-1",
    view_id: "view-1",
    claim_count: 1,
    row_count: 1,
    size_bytes: 128,
    content_sha256: CONTENT_SHA_1,
    ...overrides,
  };
}

async function makeSealedPage(
  refValue: EvidenceRef,
  overrides: Record<string, unknown> = {}
): Promise<Record<string, unknown>> {
  const base: Record<string, unknown> = {
    schema_version: 2,
    view: "inventory",
    claim_id: null,
    answer_identity: refValue.answer_identity,
    verification_id: refValue.verification_id,
    content_sha256: refValue.content_sha256,
    view_id: refValue.view_id,
    offset: 0,
    limit: 10,
    total: 0,
    items: [],
    next_cursor: null,
    ...overrides,
  };
  const page_sha256 = await sha256Hex(canonicalizeC3Json(base));
  return { ...base, page_sha256 };
}

function makeV2MessageEvent(opts: {
  seq: number;
  eventId: string;
  revision: number;
  digest: string;
  text: string;
  claimEvidenceState?: "reference" | "unavailable";
  claimEvidenceRef?: EvidenceRef;
  unavailableReason?: string;
  type?: "message.snapshot" | "message.completed";
  chunkIndex?: number;
  chunkCount?: number;
}) {
  const len = [...opts.text].length;
  return {
    schema_version: 2,
    event_id: opts.eventId,
    execution_id: "exec-1",
    seq: opts.seq,
    occurred_at: "2026-12-22T00:00:00Z",
    type: opts.type ?? "message.completed",
    status: "succeeded",
    source: "bot",
    span_id: "span-1",
    attempt: 0,
    summary: { key: "message.completed", text: "Completed" },
    public_payload: {
      output_revision: opts.revision,
      message_id: "msg-1",
      source_message_id: "msg-1",
      base_offset: 0,
      offset: len,
      total_length: len,
      chunk_index: opts.chunkIndex ?? 0,
      chunk_count: opts.chunkCount ?? 1,
      content_sha256: opts.digest,
      text: opts.text,
      ...(opts.claimEvidenceState !== undefined
        ? { claim_evidence_state: opts.claimEvidenceState }
        : {}),
      ...(opts.claimEvidenceRef !== undefined
        ? { claim_evidence_ref: opts.claimEvidenceRef }
        : {}),
      ...(opts.unavailableReason !== undefined
        ? { claim_evidence_unavailable_reason: opts.unavailableReason }
        : {}),
    },
  };
}

describe("claimEvidence loader, cache, and integrity verification", () => {
  beforeEach(() => {
    clearClaimEvidenceCache();
    saveAsMock.mockReset();
    getQueryAbortableMock.mockReset();
    getAnswerCheckMock.mockReset();
    getConversationHistoryV2Mock.mockReset();
  });

  afterEach(() => {
    clearClaimEvidenceCache();
  });

  it("scopes cache by account, chat, revision, artifact, view, and clears on revocation or tampering rejection", async () => {
    const ref1 = makeRef();
    const page1 = await makeSealedPage(ref1);
    const fetcher = vi.fn(
      async () =>
        new Response(JSON.stringify(page1), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        })
    );

    await loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-a",
      fetcher,
    });
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(getClaimEvidenceCacheSize()).toBe(1);

    // Same scope hits cache
    await loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-a",
      fetcher,
    });
    expect(fetcher).toHaveBeenCalledTimes(1);

    // Different account misses cache
    await loadClaimPage(ref1, null, null, {
      accountScope: "bob",
      chatId: "dlg-a",
      fetcher,
    });
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(getClaimEvidenceCacheSize()).toBe(2);

    // 403 revocation immediately purges alice's matching cached pages without evicting bob's scope
    const revokedFetcher = vi.fn(
      async () => new Response(JSON.stringify({ code: 403 }), { status: 403 })
    );
    await expect(
      loadClaimPage(ref1, "claim-1", null, {
        accountScope: "alice",
        chatId: "dlg-a",
        fetcher: revokedFetcher,
      })
    ).rejects.toBeInstanceOf(ClaimEvidenceAccessError);
    expect(getClaimEvidenceCacheSize()).toBe(1);

    // Aborted 403 MUST NOT evict bob's cached page on the same (executionId, artifactId, viewId)
    const abortedController = new AbortController();
    await expect(
      loadClaimPage(ref1, "claim-1", null, {
        accountScope: "bob",
        chatId: "dlg-a",
        signal: abortedController.signal,
        fetcher: async () => {
          abortedController.abort();
          return new Response(JSON.stringify({ code: 403 }), { status: 403 });
        },
      })
    ).rejects.toBeInstanceOf(ClaimEvidenceAccessError);
    expect(getClaimEvidenceCacheSize()).toBe(1);
    clearClaimEvidenceCache();

    // Tampered page_sha256 fails closed
    const badPage = { ...page1, page_sha256: "f".repeat(64) };
    await expect(
      loadClaimPage(ref1, null, null, {
        accountScope: "alice",
        chatId: "dlg-a",
        fetcher: async () =>
          new Response(JSON.stringify(badPage), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          }),
      })
    ).rejects.toMatchObject({ code: "page_digest_mismatch" });

    // Non-contiguous offset fails closed
    const gapPage = await makeSealedPage(ref1, {
      offset: 2,
      total: 4,
      next_cursor: "cur-4",
    });
    await expect(
      loadClaimPage(ref1, null, "cur-1", {
        accountScope: "alice",
        chatId: "dlg-a",
        expectedOffset: 1,
        fetcher: async () =>
          new Response(JSON.stringify(gapPage), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          }),
      })
    ).rejects.toMatchObject({ code: "non_contiguous_page" });

    // Missing integrity headers fail closed
    await expect(
      loadClaimPage(ref1, null, null, {
        accountScope: "alice",
        chatId: "dlg-a",
        fetcher: async () =>
          new Response(JSON.stringify(page1), { status: 200 }),
      })
    ).rejects.toMatchObject({ code: "header_mismatch" });

    // Renew clears stale cache and returns new ref with disclosure
    await loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-a",
      fetcher,
    });
    expect(getClaimEvidenceCacheSize()).toBe(1);
    const renewedRef = makeRef({ id: "art-2", view_id: "view-2" });
    const renewed = await renewClaimView(ref1, {
      accountScope: "alice",
      chatId: "dlg-a",
      fetcher: async () =>
        new Response(
          JSON.stringify({
            schema_version: 2,
            verification_id: ref1.verification_id,
            claim_evidence_ref: renewedRef,
            redacted_material_count: 1,
            missing_material_reasons: ["material_access_revoked"],
          }),
          {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": renewedRef.content_sha256,
              "X-Claim-Evidence-View-Id": renewedRef.view_id,
            },
          }
        ),
    });
    expect(getClaimEvidenceCacheSize()).toBe(0);
    expect(renewed.claim_evidence_ref.view_id).toBe("view-2");
    expect(renewed.redacted_material_count).toBe(1);
  });

  it("verifies exact byte length and SHA-256 on >1 MiB downloads before calling saveAs", async () => {
    const payload = JSON.stringify({
      schema_version: 2,
      padding: "z".repeat(1_200_000),
    });
    const bytes = new TextEncoder().encode(payload);
    const sha = await sha256Hex(bytes);
    const refLarge = makeRef({
      size_bytes: bytes.byteLength,
      content_sha256: sha,
    });

    await expect(
      downloadVerifiedClaimEvidenceBundle(refLarge, {
        fetcher: async () =>
          new Response(bytes.slice(0, bytes.byteLength - 10), {
            status: 200,
            headers: {
              "X-Claim-Evidence-Sha256": sha,
              "X-Claim-Evidence-View-Id": refLarge.view_id,
            },
          }),
      })
    ).rejects.toMatchObject({ code: "size_mismatch" });
    expect(saveAsMock).not.toHaveBeenCalled();

    const tampered = new Uint8Array(bytes);
    tampered[0] = tampered[0] === 0x7b ? 0x20 : 0x7b;
    await expect(
      downloadVerifiedClaimEvidenceBundle(refLarge, {
        fetcher: async () =>
          new Response(tampered, {
            status: 200,
            headers: {
              "X-Claim-Evidence-Sha256": sha,
              "X-Claim-Evidence-View-Id": refLarge.view_id,
            },
          }),
      })
    ).rejects.toMatchObject({ code: "digest_mismatch" });
    expect(saveAsMock).not.toHaveBeenCalled();

    const ok = await downloadVerifiedExecutionClaimEvidence(refLarge, {
      fileName: "bundle.json",
      fetcher: async () =>
        new Response(bytes, {
          status: 200,
          headers: {
            "X-Claim-Evidence-Sha256": sha,
            "X-Claim-Evidence-View-Id": refLarge.view_id,
          },
        }),
    });
    expect(ok.verified).toBe(true);
    expect(ok.sizeBytes).toBe(bytes.byteLength);
    expect(saveAsMock).toHaveBeenCalledTimes(1);
  });

  it("prevents stale in-flight page writes after cache invalidation, aborts oversized streams, and clears cache on 400/403/409/410 downloads", async () => {
    const ref1 = makeRef({ size_bytes: 32 });
    const page1 = await makeSealedPage(ref1);
    let resolveInFlight: ((res: Response) => void) | null = null;
    const inFlight = new Promise<Response>((resolve) => {
      resolveInFlight = resolve;
    });
    const loadPromise = loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-epoch",
      fetcher: () => inFlight,
    });
    clearClaimEvidenceCache();
    resolveInFlight?.(
      new Response(JSON.stringify(page1), {
        status: 200,
        headers: {
          "Content-Type": "application/json",
          "X-Claim-Evidence-Sha256": ref1.content_sha256,
          "X-Claim-Evidence-View-Id": ref1.view_id,
        },
      })
    );
    await loadPromise;
    expect(getClaimEvidenceCacheSize()).toBe(0);

    // Oversized stream cancels reader immediately and rejects with size_mismatch.
    const cancelSpy = vi.fn(async () => undefined);
    let pulls = 0;
    const oversizedStream = new ReadableStream<Uint8Array>({
      pull(controller) {
        pulls += 1;
        controller.enqueue(new Uint8Array(24));
        if (pulls >= 5) controller.close();
      },
      cancel: cancelSpy,
    });
    await expect(
      downloadVerifiedClaimEvidenceBundle(ref1, {
        fetcher: async () =>
          new Response(oversizedStream, {
            status: 200,
            headers: {
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          }),
      })
    ).rejects.toMatchObject({ code: "size_mismatch" });
    expect(cancelSpy).toHaveBeenCalledTimes(1);

    // 400, 403, 409, and 410 download failures clear matching cached pages.
    for (const status of [400, 403, 409, 410]) {
      await loadClaimPage(ref1, null, null, {
        accountScope: "alice",
        chatId: "dlg-dl",
        fetcher: async () =>
          new Response(JSON.stringify(page1), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          }),
      });
      expect(getClaimEvidenceCacheSize()).toBe(1);
      await expect(
        downloadVerifiedClaimEvidenceBundle(ref1, {
          accountScope: "alice",
          chatId: "dlg-dl",
          fetcher: async () => new Response("rejected", { status }),
        })
      ).rejects.toBeInstanceOf(ClaimEvidenceAccessError);
      expect(getClaimEvidenceCacheSize()).toBe(0);
    }
  });
});

describe("C3 v2 real send, stream reduction, and history reconciliation", () => {
  beforeEach(() => {
    clearClaimEvidenceCache();
    getQueryAbortableMock.mockReset();
    getAnswerCheckMock.mockReset();
    getConversationHistoryV2Mock.mockReset();
  });

  it("sends scoped verification and independent supplement separately without mutating BriefGene identifier, and allows empty-query recheck", async () => {
    const { getChatState } = useChatStates();
    const state = getChatState("dlg-bg");
    state.mode = "expert";
    state.selectedAgent = "BriefGeneAgent";
    state.messageInput = "LOC_Os01g01010";
    state.renderedChat = { messages: [] };
    const chatList = ref<Chat[]>([
      {
        id: 10,
        dialogue_id: "dlg-bg",
        title: "BG",
        date: "2026-12-22",
        isFavorite: false,
      },
    ]);
    const currentChatId = ref("dlg-bg");
    const currentChat = ref(state.renderedChat);

    getQueryAbortableMock.mockResolvedValue({
      code: 200,
      data: {
        id: 99,
        tool_name: "BriefGeneAgent",
        answer: '{"content":"ok","doc_list":[]}',
        status: "SUCCEEDED",
      },
    });

    const { sendMessage } = useSendMessage({
      getChatState: () => state,
      currentChatId,
      currentChat,
      composerRef: ref(null),
      t: (k) => k,
      userStore: () => ({ FedLogOut: async () => undefined }),
      getHistoryQuestionData: async () => undefined,
      chatList,
      timestamp: ref(0),
      selectChat: async () => undefined,
      scrollToBottom: async () => undefined,
      researchInputCapability: ref({ max_user_query_chars: 20000 }),
    });

    // Empty targets with mode=selected must be rejected locally without sending.
    await sendMessage({
      verification: {
        request_kind: "initial",
        mode: "selected",
        targets: { section_ids: [], quotes: [], claim_ids: [] },
      },
    });
    expect(getQueryAbortableMock).not.toHaveBeenCalled();

    // Valid scoped + supplement request leaves BriefGene identifier intact.
    await sendMessage({
      verification: {
        request_kind: "initial",
        mode: "selected",
        targets: { section_ids: ["sec-1"], quotes: [], claim_ids: [] },
        supplement: true,
      },
    });
    expect(getQueryAbortableMock).toHaveBeenCalledTimes(1);
    const sentForm = getQueryAbortableMock.mock.calls[0][0] as FormData;
    expect(sentForm.get("query")).toBe("LOC_Os01g01010");
    expect(JSON.parse(String(sentForm.get("verification")))).toEqual({
      request_kind: "initial",
      mode: "selected",
      targets: { section_ids: ["sec-1"], quotes: [], claim_ids: [] },
      supplement: true,
      recheck_of: null,
    });

    // Recheck sends cleanly with empty query.
    state.messageInput = "";
    await sendMessage({
      verification: {
        request_kind: "recheck",
        recheck_of: "ver-parent-1",
      },
    });
    expect(getQueryAbortableMock).toHaveBeenCalledTimes(2);
    const recheckForm = getQueryAbortableMock.mock.calls[1][0] as FormData;
    expect(recheckForm.get("query")).toBe("");
    expect(JSON.parse(String(recheckForm.get("verification")))).toEqual({
      request_kind: "recheck",
      mode: null,
      targets: null,
      supplement: null,
      recheck_of: "ver-parent-1",
    });
  });

  it("enforces F4 revision order on V2 execution events and handles non-V2 phyto.claim_evidence envelopes", () => {
    const refRev1 = makeRef({
      id: "art-r1",
      answer_identity: {
        kind: "v2",
        execution_id: "exec-1",
        message_id: "msg-1",
        output_revision: 1,
        answer_sha256: ANSWER_SHA_R1,
      },
      content_sha256: CONTENT_SHA_1,
    });
    const refRev2 = makeRef({
      id: "art-r2",
      answer_identity: {
        kind: "v2",
        execution_id: "exec-1",
        message_id: "msg-1",
        output_revision: 2,
        answer_sha256: ANSWER_SHA_R2,
      },
      content_sha256: CONTENT_SHA_2,
    });

    // Non-final chunk carrying claim_evidence_ref must be rejected.
    expect(
      decodeExecutionEvent(
        makeV2MessageEvent({
          seq: 1,
          eventId: "e-nonfinal",
          revision: 1,
          digest: ANSWER_SHA_R1,
          text: "part",
          claimEvidenceState: "reference",
          claimEvidenceRef: refRev1,
          chunkIndex: 0,
          chunkCount: 2,
        })
      ).ok
    ).toBe(false);

    // Revision 2 lands first, late revision 1 must NOT overwrite revision 2 ref.
    const ev2 = decodeExecutionEvent(
      makeV2MessageEvent({
        seq: 1,
        eventId: "e-r2",
        revision: 2,
        digest: ANSWER_SHA_R2,
        text: "Final v2",
        claimEvidenceState: "reference",
        claimEvidenceRef: refRev2,
      })
    );
    const ev1Late = decodeExecutionEvent(
      makeV2MessageEvent({
        seq: 2,
        eventId: "e-r1-late",
        revision: 1,
        digest: ANSWER_SHA_R1,
        text: "Stale v1",
        claimEvidenceState: "reference",
        claimEvidenceRef: refRev1,
      })
    );
    expect(ev2.ok && ev1Late.ok).toBe(true);
    if (!ev2.ok || !ev1Late.ok) return;

    let run = createExecutionRunState("exec-1", 2);
    run = applyExecutionEvent(run, ev2.value);
    run = applyExecutionEvent(run, ev1Late.value);
    expect(run.outputRevision).toBe(2);
    expect(run.claimEvidenceV2?.claim_evidence_ref?.id).toBe("art-r2");

    // Non-V2 AG-UI reducer handles verifying state, reference envelope, and ignores late older revision.
    let reduced = initReducerState();
    reduced = reduceAGUIEvent(reduced, {
      type: "Custom",
      data: {
        name: "phyto.claim_evidence",
        value: { status: "running", output_revision: 1 },
      },
    });
    expect(reduced.claimEvidenceVerifying).toBe(true);
    const nonV2Ref = makeRef({
      id: "art-nonv2-r2",
      answer_identity: {
        kind: "non_v2",
        answer_id: "ans-1",
        answer_sha256: ANSWER_SHA_R2,
      },
    });
    reduced = reduceAGUIEvent(reduced, {
      type: "Custom",
      data: {
        name: "phyto.claim_evidence",
        value: {
          output_revision: 2,
          schema_version: 2,
          delivery_state: "reference",
          claim_evidence_ref: nonV2Ref,
        },
      },
    });
    expect(reduced.claimEvidenceVerifying).toBe(false);
    expect(reduced.claimEvidenceEnvelope?.claim_evidence_ref?.id).toBe(
      "art-nonv2-r2"
    );
    reduced = reduceAGUIEvent(reduced, {
      type: "Custom",
      data: {
        name: "phyto.claim_evidence",
        value: {
          output_revision: 1,
          schema_version: 2,
          delivery_state: "unavailable",
          unavailable_reason: "stale_frame",
        },
      },
    });
    expect(reduced.claimEvidenceEnvelope?.delivery_state).toBe("reference");
  });

  it("hydrates claim_evidence_v2 from ConversationHistoryV2 and clears caches across account and chat switches", async () => {
    const { getChatState, chatStates } = useChatStates();
    getChatState("dlg-1");
    getChatState("dlg-2");
    const activeUser = ref("alice");
    const currentChatId = ref("");
    const ref1 = makeRef();
    const cachedPage = await makeSealedPage(ref1);

    await loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-1",
      fetcher: async () =>
        new Response(JSON.stringify(cachedPage), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        }),
    });
    expect(getClaimEvidenceCacheSize()).toBe(1);

    getConversationHistoryV2Mock.mockImplementation(
      async ({ dialogue_id }) => ({
        code: 200,
        data: {
          schema_version: 2,
          conversation_id: dialogue_id,
          messages: [
            {
              message_id: "msg-1",
              conversation_id: dialogue_id,
              message_index: 1,
              execution_id: "exec-1",
              source_message_id: "msg-1",
              type: "assistant",
              role: "assistant",
              visibility: "user",
              content_revision: 1,
              content_offset: 2,
              content_length: 2,
              content_sha256: ANSWER_SHA_R1,
              content: "ok",
              status: "succeeded",
              occurred_at: "2026-12-22T00:00:00Z",
            },
          ],
          executions: [],
          claim_evidence_v2: {
            "msg-1": {
              schema_version: 2,
              output_revision: 1,
              answer_sha256: ANSWER_SHA_R1,
              delivery_state: "reference",
              claim_evidence_ref: ref1,
            },
          },
        },
      })
    );

    const { selectChat } = useSelectChat({
      getChatState,
      ownsChatState: (id, s) => chatStates.value[id] === s,
      currentChatId,
      scrollToBottom: async () => undefined,
      updateUrlWithChatId: () => undefined,
      chatList: ref([]),
      timestamp: ref(0),
      username: activeUser,
      historyV2Client: getConversationHistoryV2Mock,
    });

    await selectChat("dlg-1");
    expect(
      getChatState("dlg-1").renderedChat?.messages[0]?.claim_evidence_v2
        ?.claim_evidence_ref?.id
    ).toBe("art-1");

    // Switching chat clears previous chat's cached pages.
    await selectChat("dlg-2");
    expect(getClaimEvidenceCacheSize()).toBe(0);

    // Populate again, then switch account -> global cache cleared!
    await loadClaimPage(ref1, null, null, {
      accountScope: "alice",
      chatId: "dlg-2",
      fetcher: async () =>
        new Response(JSON.stringify(cachedPage), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        }),
    });
    expect(getClaimEvidenceCacheSize()).toBe(1);
    activeUser.value = "bob";
    await selectChat("dlg-1");
    expect(getClaimEvidenceCacheSize()).toBe(0);

    // Logout ("") also clears pre-seeded cache even before any prior hydration.
    await loadClaimPage(ref1, null, null, {
      accountScope: "bob",
      chatId: "dlg-1",
      fetcher: async () =>
        new Response(JSON.stringify(cachedPage), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        }),
    });
    expect(getClaimEvidenceCacheSize()).toBe(1);
    activeUser.value = "";
    await selectChat("dlg-1");
    expect(getClaimEvidenceCacheSize()).toBe(0);
  });

  it("decodes claim_evidence_ref in decodeQueryData, parses C3 v2 SSE frames, and keeps revision monotonicity in useExecutionEvents", async () => {
    const ref1 = makeRef({
      id: "art-q-1",
      answer_identity: {
        kind: "non_v2",
        answer_id: "ans-q-1",
        answer_sha256: ANSWER_SHA_R1,
      },
    });
    const decodedOk = decodeQueryData({
      id: 7,
      answer: "hello",
      claim_evidence_ref: ref1,
    });
    expect(decodedOk.claim_evidence_ref?.id).toBe("art-q-1");
    expect(() =>
      decodeQueryData({
        id: 7,
        answer: "hello",
        claim_evidence_ref: { bad: true },
      })
    ).toThrow();

    const verifyingFrame = parseExecutionSSEFrame(
      `event: Custom\ndata: ${JSON.stringify({
        type: "Custom",
        name: "phyto.claim_evidence",
        value: { status: "running", output_revision: 2 },
      })}\n\n`
    );
    expect(verifyingFrame).toEqual({
      type: "claim_evidence_verifying",
      outputRevision: 2,
    });

    const envelopeFrame = parseExecutionSSEFrame(
      `event: Custom\ndata: ${JSON.stringify({
        type: "Custom",
        name: "phyto.claim_evidence",
        value: {
          output_revision: 2,
          schema_version: 2,
          delivery_state: "reference",
          claim_evidence_ref: ref1,
        },
      })}\n\n`
    );
    expect(envelopeFrame.type).toBe("claim_evidence_v2_envelope");
    if (envelopeFrame.type === "claim_evidence_v2_envelope") {
      expect(envelopeFrame.outputRevision).toBe(2);
      expect(envelopeFrame.envelope.claim_evidence_ref?.id).toBe("art-q-1");
    }

    // useExecutionEvents: newer content revision without claim_evidence_v2 clears stale ref,
    // and older claim_evidence_v2 MUST NOT attach when current.claim_evidence_v2 is absent.
    const { getChatState } = useChatStates();
    const state = getChatState("dlg-ev");
    const refRev1 = makeRef({ id: "art-ev-r1" });
    state.renderedChat = {
      messages: [
        {
          id: "msg-1",
          role: "assistant",
          content: "v1",
          executionId: "exec-1",
          contentRevision: 1,
          contentOffset: 2,
          claim_evidence_v2: {
            schema_version: 2,
            output_revision: 1,
            answer_sha256: ANSWER_SHA_R1,
            delivery_state: "reference",
            claim_evidence_ref: refRev1,
          },
        },
      ],
    };
    const sseBody =
      `event: execution_event\ndata: ${JSON.stringify(
        makeV2MessageEvent({
          seq: 1,
          eventId: "e-r2-noref",
          revision: 2,
          digest: ANSWER_SHA_R2,
          text: "Revised v2",
        })
      )}\n\n` +
      `event: execution_event\ndata: ${JSON.stringify(
        makeV2MessageEvent({
          seq: 2,
          eventId: "e-r1-stale",
          revision: 1,
          digest: ANSWER_SHA_R1,
          text: "Stale v1",
          claimEvidenceState: "reference",
          claimEvidenceRef: refRev1,
        })
      )}\n\n` +
      `event: Custom\ndata: ${JSON.stringify({
        type: "Custom",
        name: "phyto.claim_evidence",
        value: {
          output_revision: 2,
          schema_version: 2,
          delivery_state: "reference",
          claim_evidence_ref: ref1,
        },
      })}\n\n`;

    const eventsApi = useExecutionEvents({
      getChatState,
      currentChatId: ref("dlg-ev"),
      client: {
        getEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-1",
            status: "succeeded",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        getExecutionEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getExecutionProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-1",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        openExecutionStream: async () =>
          new Response(sseBody, {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          }),
      },
    });
    eventsApi.attachExecution("dlg-ev", "exec-1");
    await new Promise((resolve) => setTimeout(resolve, 30));
    eventsApi.dispose();
    const projected = state.renderedChat?.messages[0];
    expect(projected?.contentRevision).toBe(2);
    expect(projected?.claim_evidence_v2).toBeUndefined();
    expect(projected?.claim_evidence_envelope?.claim_evidence_ref?.id).toBe(
      "art-q-1"
    );
  });

  it("rejects duplicate-key phyto.claim_evidence frames, drops tampered inline SSE envelopes, enforces V2 identity revision fallback, and clears stale claim_evidence_verifying", async () => {
    // Duplicate JSON keys inside phyto.claim_evidence frame must be rejected strictly
    // (plain JSON.parse would keep the second "running" value and accept it).
    const dupFrame = parseExecutionSSEFrame(
      `event: Custom\ndata: {"type":"Custom","name":"phyto.claim_evidence","value":{"status":"done","status":"running"}}\n\n`
    );
    expect(dupFrame).toEqual({
      type: "invalid",
      reason: "invalid_claim_evidence",
    });

    const inlineBundle = {
      schema_version: 2,
      answer_identity: {
        kind: "non_v2" as const,
        answer_id: "ans-sse-inline",
        answer_sha256: ANSWER_SHA_R1,
      },
      verification_id: "ver-sse-inline",
      record_kind: "initial" as const,
      parent_verification_id: null,
      scope_summary: "All claims",
      inventory_status: "complete" as const,
      verification_status: "complete" as const,
      incomplete_reason: null,
      claim_count: 0,
      row_count: 0,
      material_summary: [],
      claim_inventory: [],
      claim_evidence: [],
    };
    const inlineBytes = new TextEncoder().encode(
      canonicalizeC3Json(inlineBundle)
    );
    const { getChatState } = useChatStates();

    // Isolated tampered inline SSE stream (no subsequent frames to mask failure) MUST drop the envelope.
    const sseTamperedInline = `event: Custom\ndata: ${JSON.stringify({
      type: "Custom",
      name: "phyto.claim_evidence",
      value: {
        schema_version: 2,
        delivery_state: "inline",
        bundle: inlineBundle,
        transport_metadata: {
          size_bytes: inlineBytes.byteLength,
          content_sha256: "f".repeat(64),
          claim_count: 0,
          row_count: 0,
          view_id: "view-tampered",
        },
      },
    })}\n\n`;
    const stateInline = getChatState("dlg-inline-tampered");
    stateInline.renderedChat = {
      messages: [
        {
          id: "msg-inline",
          role: "assistant",
          content: "ok",
          executionId: "exec-inline",
          contentRevision: 1,
          contentOffset: 2,
        },
      ],
    };
    const eventsInline = useExecutionEvents({
      getChatState,
      currentChatId: ref("dlg-inline-tampered"),
      client: {
        getEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-inline",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "ok",
            spans: [],
            artifacts: [],
          },
        }),
        getExecutionEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getExecutionProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-inline",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "ok",
            spans: [],
            artifacts: [],
          },
        }),
        openExecutionStream: async () =>
          new Response(sseTamperedInline, {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          }),
      },
    });
    eventsInline.attachExecution("dlg-inline-tampered", "exec-inline");
    await new Promise((resolve) => setTimeout(resolve, 40));
    eventsInline.dispose();
    expect(
      stateInline.renderedChat?.messages[0]?.claim_evidence_envelope
    ).toBeUndefined();

    // Dedicated V2 answer_identity.output_revision fallback stream (no top-level output_revision).
    const staleV2Ref = makeRef({
      id: "art-stale-r1",
      answer_identity: {
        kind: "v2",
        execution_id: "exec-2",
        message_id: "msg-2",
        output_revision: 1,
        answer_sha256: ANSWER_SHA_R1,
      },
    });
    const sseBody =
      `event: Custom\ndata: ${JSON.stringify({
        type: "Custom",
        name: "phyto.claim_evidence",
        value: {
          schema_version: 2,
          delivery_state: "reference",
          claim_evidence_ref: staleV2Ref,
        },
      })}\n\n` +
      `event: execution_event\ndata: ${JSON.stringify({
        ...makeV2MessageEvent({
          seq: 1,
          eventId: "e-rev2-clean",
          revision: 2,
          digest: ANSWER_SHA_R2,
          text: "Revised v2",
        }),
        execution_id: "exec-2",
        public_payload: {
          ...makeV2MessageEvent({
            seq: 1,
            eventId: "e-rev2-clean",
            revision: 2,
            digest: ANSWER_SHA_R2,
            text: "Revised v2",
          }).public_payload,
          message_id: "msg-2",
          source_message_id: "msg-2",
        },
      })}\n\n`;

    const state = getChatState("dlg-ev2");
    state.renderedChat = {
      messages: [
        {
          id: "msg-2",
          role: "assistant",
          content: "v1",
          executionId: "exec-2",
          contentRevision: 1,
          contentOffset: 2,
          claim_evidence_verifying: true,
        },
      ],
    };
    const eventsApi = useExecutionEvents({
      getChatState,
      currentChatId: ref("dlg-ev2"),
      client: {
        getEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-2",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        getExecutionEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getExecutionProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-2",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        openExecutionStream: async () =>
          new Response(sseBody, {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          }),
      },
    });
    eventsApi.attachExecution("dlg-ev2", "exec-2");
    await new Promise((resolve) => setTimeout(resolve, 40));
    eventsApi.dispose();
    const projected = state.renderedChat?.messages[0];
    expect(projected?.contentRevision).toBe(2);
    expect(projected?.claim_evidence_envelope).toBeUndefined();
    expect(projected?.claim_evidence_verifying).toBeUndefined();

    // Also prove stale claim_evidence_verifying=true from rev 1 clears when rev 2 arrives without fresh envelope.
    const sseVerifyingThenRev2 =
      `event: Custom\ndata: ${JSON.stringify({
        type: "Custom",
        name: "phyto.claim_evidence",
        value: { status: "running", output_revision: 1 },
      })}\n\n` +
      `event: execution_event\ndata: ${JSON.stringify({
        ...makeV2MessageEvent({
          seq: 1,
          eventId: "e-rev2-after-verifying",
          revision: 2,
          digest: ANSWER_SHA_R2,
          text: "Revised v2",
        }),
        execution_id: "exec-3",
        public_payload: {
          ...makeV2MessageEvent({
            seq: 1,
            eventId: "e-rev2-after-verifying",
            revision: 2,
            digest: ANSWER_SHA_R2,
            text: "Revised v2",
          }).public_payload,
          message_id: "msg-3",
          source_message_id: "msg-3",
        },
      })}\n\n`;
    const state3 = getChatState("dlg-ev3");
    state3.renderedChat = {
      messages: [
        {
          id: "msg-3",
          role: "assistant",
          content: "v1",
          executionId: "exec-3",
          contentRevision: 1,
          contentOffset: 2,
        },
      ],
    };
    const eventsApi3 = useExecutionEvents({
      getChatState,
      currentChatId: ref("dlg-ev3"),
      client: {
        getEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-3",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        getExecutionEvents: async () => ({
          code: 200,
          data: { events: [], latest_seq: 0, has_more: false },
        }),
        getExecutionProjection: async () => ({
          code: 200,
          data: {
            schema_version: 2,
            execution_id: "exec-3",
            status: "running",
            latest_seq: 0,
            operation_revision: 0,
            output_revision: 1,
            output_offset: 2,
            output_completed: false,
            text: "v1",
            spans: [],
            artifacts: [],
          },
        }),
        openExecutionStream: async () =>
          new Response(sseVerifyingThenRev2, {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          }),
      },
    });
    eventsApi3.attachExecution("dlg-ev3", "exec-3");
    await new Promise((resolve) => setTimeout(resolve, 40));
    eventsApi3.dispose();
    expect(state3.renderedChat?.messages[0]?.contentRevision).toBe(2);
    expect(
      state3.renderedChat?.messages[0]?.claim_evidence_verifying
    ).toBeUndefined();
  });

  it("accepts multi-sentence claim occurrences whose full-answer offsets exceed local context length while rejecting quote length mismatches", async () => {
    const prefix = "Introductory sentence about rice drought genetics. ".repeat(
      5
    );
    const quote = "DNA methylation improves drought yield by 25% [1].";
    const localContext = `In field trials, ${quote}`;
    const start = prefix.length + "In field trials, ".length;
    const end = start + quote.length;
    expect(end).toBeGreaterThan(localContext.length);
    const fullAnswer = prefix + localContext;
    const answerSha = await sha256Hex(new TextEncoder().encode(fullAnswer));

    const item = {
      claim_id: "clm-multi-ts-1",
      text: "DNA methylation improves drought yield by 25%.",
      qualifiers: [],
      in_target_scope: true,
      scope_status: "in_scope" as const,
      check_status: "no_checkable_material" as const,
      has_conflict: false,
      incomplete_reason: "no_checkable_material",
      parent_binding: null,
      occurrences: [
        {
          occurrence_id: "occ-multi-ts-1",
          quote,
          context: localContext,
          start,
          end,
          section_id: null,
          candidate_locators: [],
          original_citations: [],
        },
      ],
    };
    const bundle = {
      schema_version: 2,
      answer_identity: {
        kind: "v2" as const,
        execution_id: "exec-multi-ts-1",
        message_id: "msg-multi-ts-1",
        output_revision: 1,
        answer_sha256: answerSha,
      },
      verification_id: "ver-multi-ts-1",
      record_kind: "initial" as const,
      parent_verification_id: null,
      scope_summary: "all_key_claims",
      inventory_status: "complete" as const,
      verification_status: "complete" as const,
      incomplete_reason: null,
      claim_count: 1,
      row_count: 0,
      material_summary: [],
      claim_inventory: [item],
      claim_evidence: [],
    };
    const decodedBundle = decodeEvidenceBundle(bundle);
    expect(decodedBundle.ok).toBe(true);

    const bundleSha = await sha256Hex(
      new TextEncoder().encode(canonicalizeC3Json(bundle))
    );
    const pageWithoutSha = {
      schema_version: 2,
      view: "inventory" as const,
      claim_id: null,
      answer_identity: bundle.answer_identity,
      verification_id: "ver-multi-ts-1",
      content_sha256: bundleSha,
      view_id: "view-multi-ts-1",
      offset: 0,
      limit: 50,
      total: 1,
      items: [item],
      next_cursor: null,
    };
    const pageSha = await sha256Hex(
      new TextEncoder().encode(canonicalizeC3Json(pageWithoutSha))
    );
    const decodedPage = decodeEvidencePage({
      ...pageWithoutSha,
      page_sha256: pageSha,
    });
    expect(decodedPage.ok).toBe(true);

    const badBundle = {
      ...bundle,
      claim_inventory: [
        {
          ...item,
          occurrences: [{ ...item.occurrences[0], end: end + 1 }],
        },
      ],
    };
    const badDecoded = decodeEvidenceBundle(badBundle);
    expect(badDecoded.ok).toBe(false);
    if (!badDecoded.ok) {
      expect(badDecoded.reason).toBe("invalid_format");
    }
  });
});
