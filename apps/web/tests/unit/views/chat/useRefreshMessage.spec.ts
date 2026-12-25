import { describe, it, expect, vi, beforeEach } from "vitest";
import type { Mock } from "vitest";
import { computed, ref } from "vue";
import { ElMessage } from "element-plus";
import enUS from "@/locales/langs/en-US";
import { useRefreshMessage } from "@/views/chat/composables/useRefreshMessage";
import type {
  ChatMessage,
  ChatUIState,
  ChatView,
  DialogueReconciliationResult,
} from "@/views/chat/types";
import type { ApiEnvelope, DecodedQueryData } from "@/api/types";
import { decodeQueryData } from "@/api/types";
import golden from "../../../fixtures/report-integrity/public-projection.json";
import {
  buildApiEnvelope,
  buildDecodedQueryData,
} from "../../../helpers/apiBuilders";
import {
  buildChatMessage,
  buildChatState,
} from "../../../helpers/chatBuilders";
import { deferred, mustGet } from "../../../helpers/mockFactories";

// Mock getQuery API (the only API refreshMessage calls)
vi.mock("@/api/chat", () => ({
  getQuery: vi.fn(),
}));

import { getQuery } from "@/api/chat";

const mockGetQuery = vi.mocked(getQuery);

describe("useRefreshMessage", () => {
  // Each dialogueId maps to one mutable state record; repeated getChatState(id) returns the same object
  let states: Map<string, ChatUIState>;
  let getChatState: (dialogueId: string) => ChatUIState;
  let currentChatId: ReturnType<typeof ref<string>>;
  let currentChat: ReturnType<typeof computed<ChatView | null>>;
  let scrollToBottom: Mock<() => Promise<void>>;
  let getHistoryQuestionData: Mock<
    () => Promise<DialogueReconciliationResult | undefined>
  >;
  let getDialogueIdFromChatId: Mock<() => string | number | null | undefined>;
  let timestamp: ReturnType<typeof ref<number>>;
  // ElMessage.error spy (setup.ts's afterEach restoreAllMocks restores it, so rebuild it per case)
  let elMessageErrorSpy: ReturnType<typeof vi.spyOn>;

  function makeState(): ChatUIState {
    return buildChatState();
  }

  beforeEach(() => {
    vi.clearAllMocks();
    elMessageErrorSpy = vi
      .spyOn(ElMessage, "error")
      .mockImplementation(() => ({ close: vi.fn() }));
    states = new Map();
    getChatState = (dialogueId: string) => {
      if (!states.has(dialogueId)) {
        states.set(dialogueId, makeState());
      }
      return mustGet(states.get(dialogueId), `chat state ${dialogueId}`);
    };
    currentChatId = ref("A");
    // Index 0 = user message, index 1 = assistant message — owned by A's renderedChat
    const messagesA: ChatMessage[] = [
      buildChatMessage({ role: "user", content: "Original question" }),
      buildChatMessage({
        role: "assistant",
        content: "Old answer",
        id: "101",
        tool_name: "ChatAgent",
      }),
    ];
    getChatState("A").renderedChat = { messages: messagesA };
    getChatState("B").renderedChat = {
      messages: [
        buildChatMessage({ role: "user", content: "B question" }),
        buildChatMessage({
          role: "assistant",
          content: "B answer",
          id: "202",
        }),
      ],
    };
    currentChat = computed({
      get: () => {
        if (!currentChatId.value) return null;
        return getChatState(currentChatId.value).renderedChat;
      },
      set: (value: ChatView | null) => {
        if (!currentChatId.value) return;
        getChatState(currentChatId.value).renderedChat = value;
      },
    });
    scrollToBottom = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    getHistoryQuestionData = vi
      .fn<() => Promise<DialogueReconciliationResult | undefined>>()
      .mockResolvedValue(undefined);
    getDialogueIdFromChatId = vi
      .fn<() => string | number | null | undefined>()
      .mockReturnValue(7);
    timestamp = ref(0);
  });

  function queryResponse(
    overrides: Partial<DecodedQueryData> = {}
  ): ApiEnvelope<DecodedQueryData> {
    return buildApiEnvelope(buildDecodedQueryData(overrides));
  }

  function stateFor(dialogueId: string): ChatUIState {
    return mustGet(states.get(dialogueId), `chat state ${dialogueId}`);
  }

  function messagesFor(dialogueId: string, label: string): ChatMessage[] {
    return mustGet(stateFor(dialogueId).renderedChat, `${label}: rendered chat`)
      .messages;
  }

  function messageAt(
    dialogueId: string,
    index: number,
    label: string
  ): ChatMessage {
    return mustGet(messagesFor(dialogueId, label)[index], label);
  }

  function makeComposable() {
    return useRefreshMessage({
      currentChat,
      currentChatId,
      getChatState,
      scrollToBottom,
      getHistoryQuestionData,
      getDialogueIdFromChatId,
      timestamp,
    });
  }

  it.each(golden.cases)(
    "retains $id report and delivery metadata on a blocking refresh",
    async ({ history }) => {
      const data = decodeQueryData(history);
      mockGetQuery.mockResolvedValueOnce(buildApiEnvelope(data));
      await makeComposable().refreshMessage(1);
      expect(messageAt("A", 1, "archive-only refresh")).toMatchObject({
        botProjection: data.projection,
      });
      const message = messageAt("A", 1, "report refresh");
      expect(message.delivery).toEqual(data.delivery);
      expect(message.artifacts).toEqual(data.artifacts);
      if (!history.answer) expect(message.content).toBe("");
    }
  );

  it("Happy path: KnowledgeAgent rebuilds the assistant message, hydrates reaction, clears refresh state, resets isSending, fetches history in finally", async () => {
    // KnowledgeAgent branch: the JSON answer parses out content/doc_list, and it also syncs the reaction
    mockGetQuery.mockResolvedValueOnce(
      queryResponse({
        tool_name: "KnowledgeAgent",
        answer: JSON.stringify({
          content: "New answer",
          doc_list: [{ pm: "1" }],
        }),
        id: "msg-2",
        reaction_type: "1",
        status: "done",
      })
    );

    const { refreshMessage } = makeComposable();
    await refreshMessage(1);

    // A's captured messages[1] is replaced by the rebuilt assistant message
    const rebuilt = messageAt("A", 1, "KnowledgeAgent refresh");
    expect(rebuilt.role).toBe("assistant");
    expect(rebuilt.content).toBe("New answer");
    expect(rebuilt.doc_list).toEqual([{ pm: "1", citation: null }]);
    expect(rebuilt.tool_name).toBe("KnowledgeAgent");
    expect(rebuilt.id).toBe("msg-2");
    expect(rebuilt.instantMessage).toBe(true);

    const refreshCall = mustGet(mockGetQuery.mock.calls[0], "refresh call");
    expect((refreshCall[0] as FormData).get("id")).toBe("7");
    expect((refreshCall[0] as FormData).get("refresh_id")).toBe("101");
    expect((refreshCall[0] as FormData).get("tool")).toBe("");
    expect((refreshCall[0] as FormData).get("client_turn_id")).toMatch(
      /^turn-[A-Za-z0-9-]{16,64}$/
    );
    expect(refreshCall[1]).toEqual({ suppressErrorToast: true });
    expect(stateFor("A").refreshTurnIds).toEqual({});

    // The reaction is hydrated into A's chatState (string "1" → number 1)
    expect(stateFor("A").reactions["msg-2"]).toBe(1);

    // isSending is reset to false in finally
    expect(stateFor("A").isSending).toBe(false);

    // The old refreshKey is cleaned up (1_101)
    expect(stateFor("A").refreshingMessages["1_101"]).toBeUndefined();
    expect(stateFor("A").agentRunLifecycles).toEqual({});

    // getHistoryQuestionData is called in finally
    expect(getHistoryQuestionData).toHaveBeenCalledTimes(1);
  });

  it("projects bounded metadata-free refresh history without mutating hydrated content", async () => {
    const expectedTransportPrefix = "🧬" + "a".repeat(32766) + "🌾";
    const persistedResearchQuery =
      expectedTransportPrefix + "🚫" + "z".repeat(98303);
    const hydratedHistory: ChatMessage[] = [
      {
        role: "user",
        content: persistedResearchQuery,
        id: "persisted-research-row",
        attachments: [
          {
            asset_id: "file-history-refresh",
            name: "history-refresh.txt",
            size: 42,
            type: "text/plain",
          },
        ],
      },
    ];
    stateFor("A").historyQuestion = hydratedHistory;
    const pending = deferred<ApiEnvelope<DecodedQueryData>>();
    mockGetQuery.mockReturnValueOnce(pending.promise);

    const refreshPromise = makeComposable().refreshMessage(1);

    const refreshCall = mustGet(
      mockGetQuery.mock.calls[0],
      "bounded refresh history call"
    );
    const formData = refreshCall[0] as FormData;
    const wireHistory = JSON.parse(String(formData.get("history"))) as Array<{
      role: string;
      content: string;
    }>;
    expect(formData.get("query")).toBe("Original question");
    expect(wireHistory).toHaveLength(1);
    expect(
      Object.keys(mustGet(wireHistory[0], "wire history row")).sort()
    ).toEqual(["content", "role"]);
    expect(wireHistory[0]?.content).toBe(expectedTransportPrefix);
    expect(Array.from(wireHistory[0]?.content ?? "")).toHaveLength(32768);
    expect(stateFor("A").historyQuestion).toBe(hydratedHistory);
    expect(hydratedHistory[0]?.content).toBe(persistedResearchQuery);
    expect(Array.from(String(hydratedHistory[0]?.content))).toHaveLength(
      131072
    );

    pending.resolve(
      queryResponse({
        tool_name: "ChatAgent",
        answer: "Refreshed answer",
        id: "msg-refreshed",
      })
    );
    await refreshPromise;

    expect(stateFor("A").historyQuestion).toBe(hydratedHistory);
    expect(hydratedHistory[0]?.content).toBe(persistedResearchQuery);
  });

  it("normalizes malformed follow-up JSON without discarding the refreshed answer", async () => {
    mockGetQuery.mockResolvedValueOnce(
      queryResponse({
        tool_name: "ChatAgent",
        answer: "Refreshed answer",
        id: "msg-2",
        follow_up_questions: "not-json",
      })
    );

    const { refreshMessage } = makeComposable();
    await refreshMessage(1);

    const rebuilt = messageAt("A", 1, "malformed follow-up refresh");
    expect(rebuilt.content).toBe("Refreshed answer");
    expect(rebuilt.followUpQuestions).toEqual([]);
    expect(elMessageErrorSpy).not.toHaveBeenCalled();
  });

  it("🔒 CAPTURE INVARIANT: switching dialogue during await, cleanup still lands on the initiating dialogue A, B is not touched", async () => {
    // Manually control when getQuery resolves
    const pending = deferred<ApiEnvelope<DecodedQueryData>>();
    mockGetQuery.mockReturnValueOnce(pending.promise);

    const { refreshMessage } = makeComposable();
    const messagesA = messagesFor("A", "captured A messages");
    const messagesB = messagesFor("B", "captured B messages");
    const bAnswerBefore = messageAt("B", 1, "B before refresh").content;

    // Don't await — let the refresh hang at await getQuery
    const p = refreshMessage(1);

    // At this point the refresh is in-flight on A: isSending=true, refreshKey truthy
    expect(stateFor("A").isSending).toBe(true);
    expect(stateFor("A").refreshingMessages["1_101"]).toBe(true);

    // User switches to dialogue B
    currentChatId.value = "B";
    scrollToBottom.mockClear();

    // Now resolve getQuery and wait for the whole thing to finish
    pending.resolve(
      queryResponse({
        tool_name: "ChatAgent",
        answer: "Late answer",
        id: "msg-2",
      })
    );
    await p;

    // Cleanup lands on the captured dialogue A: isSending reset, refreshKey cleared
    expect(stateFor("A").isSending).toBe(false);
    expect(stateFor("A").refreshingMessages["1_101"]).toBeUndefined();

    // A's captured array was updated; B's messages/DOM side effects untouched
    expect(messagesFor("A", "A after refresh")).toBe(messagesA);
    expect(messageAt("A", 1, "A after refresh").content).toBe("Late answer");
    expect(messageAt("A", 1, "A after refresh").id).toBe("msg-2");
    expect(messagesFor("B", "B after refresh")).toBe(messagesB);
    expect(messageAt("B", 1, "B after refresh").content).toBe(bAnswerBefore);
    expect(scrollToBottom).not.toHaveBeenCalled();
    expect(elMessageErrorSpy).not.toHaveBeenCalled();

    // finally still runs (fetching history)
    expect(getHistoryQuestionData).toHaveBeenCalledTimes(1);
  });

  it("A refresh pending→B active: failure toast is suppressed while B is foreground", async () => {
    const pending = deferred<ApiEnvelope<DecodedQueryData>>();
    mockGetQuery.mockReturnValueOnce(pending.promise);

    const { refreshMessage } = makeComposable();
    const p = refreshMessage(1);
    currentChatId.value = "B";
    scrollToBottom.mockClear();

    pending.reject(new Error("network down"));
    await p;

    expect(elMessageErrorSpy).not.toHaveBeenCalled();
    expect(scrollToBottom).not.toHaveBeenCalled();
    expect(stateFor("A").isSending).toBe(false);
    expect(stateFor("B").isSending).toBe(false);
  });

  it("Failure path: getQuery rejects → ElMessage.error called, isSending reset in finally", async () => {
    mockGetQuery.mockRejectedValueOnce(new Error("network down"));

    const { refreshMessage } = makeComposable();
    await refreshMessage(1);

    // The error message is triggered
    expect(elMessageErrorSpy).toHaveBeenCalledWith(
      "Refresh failed, please try again"
    );

    // isSending is reset to false in finally
    expect(stateFor("A").isSending).toBe(false);

    // The old refreshKey is cleaned up in finally
    expect(stateFor("A").refreshingMessages["1_101"]).toBeUndefined();

    // The finally history fetch still runs
    expect(getHistoryQuestionData).toHaveBeenCalledTimes(1);
  });

  it("reuses a refresh turn ID after failure and clears it after accepted replacement", async () => {
    mockGetQuery.mockRejectedValueOnce(new Error("uncertain refresh"));
    await makeComposable().refreshMessage(1);

    const firstTurnId = mustGet(
      stateFor("A").refreshTurnIds["101"],
      "pending refresh turn ID"
    );
    expect(firstTurnId).toMatch(/^turn-[A-Za-z0-9-]{16,64}$/);

    mockGetQuery.mockResolvedValueOnce(
      queryResponse({
        tool_name: "ChatAgent",
        answer: "accepted refresh",
        id: "msg-3",
      })
    );
    await makeComposable().refreshMessage(1);

    const secondCall = mustGet(
      mockGetQuery.mock.calls[1],
      "retry refresh call"
    );
    expect((secondCall[0] as FormData).get("client_turn_id")).toBe(firstTurnId);
    expect(stateFor("A").refreshTurnIds).toEqual({});
  });

  it("clears a refresh turn ID after a definite pre-dispatch 4xx", async () => {
    mockGetQuery.mockRejectedValueOnce({
      response: { status: 422, data: { pre_dispatch: true } },
    });

    await makeComposable().refreshMessage(1);

    expect(stateFor("A").refreshTurnIds).toEqual({});
  });

  it.each([
    {
      name: "instant",
      mode: "instant" as const,
      selectedAgent: "DataAgent",
      messageTool: "ChatAgent",
      expectedTool: "",
    },
    {
      name: "expert empty picker",
      mode: "expert" as const,
      selectedAgent: "",
      messageTool: "KnowledgeAgent",
      expectedTool: "KnowledgeAgent",
    },
    {
      name: "expert picker differs from assistant",
      mode: "expert" as const,
      selectedAgent: "DataAgent",
      messageTool: "KnowledgeAgent",
      expectedTool: "KnowledgeAgent",
    },
  ])(
    "refresh derives the $name tool from the assistant message rather than the composer picker",
    async ({ mode, selectedAgent, messageTool, expectedTool }) => {
      const state = stateFor("A");
      state.mode = mode;
      state.selectedAgent = selectedAgent;
      messageAt("A", 1, `${mode} assistant`).tool_name = messageTool;
      mockGetQuery.mockResolvedValueOnce(queryResponse());

      const { refreshMessage } = makeComposable();
      await refreshMessage(1);

      const call = mustGet(mockGetQuery.mock.calls[0], `${mode} refresh call`);
      const formData = call[0] as FormData;
      expect(formData.get("mode")).toBe(mode);
      expect(formData.get("tool")).toBe(expectedTool);
      expect(formData.get("id")).toBe("7");
      expect(formData.get("refresh_id")).toBe("101");
      expect(formData.get("query")).toBe("Original question");
    }
  );

  it.each(["", "   ", undefined])(
    "does not POST an expert refresh when assistant tool_name is missing or blank (%j)",
    async (toolName) => {
      const state = stateFor("A");
      state.mode = "expert";
      state.selectedAgent = "KnowledgeAgent";
      messageAt("A", 1, "tool-less expert assistant").tool_name = toolName;

      await makeComposable().refreshMessage(1);

      expect(mockGetQuery).not.toHaveBeenCalled();
      expect(elMessageErrorSpy).toHaveBeenCalledWith(
        "Refresh failed, please try again"
      );
      expect(stateFor("A").isSending).toBe(false);
      expect(stateFor("A").refreshTurnIds).toEqual({});
    }
  );

  it.each([null, 0, "new_1"])(
    "does not POST when the parent dialogue row id is missing or invalid (%j)",
    async (parentId) => {
      getDialogueIdFromChatId.mockReturnValueOnce(parentId);

      await makeComposable().refreshMessage(1);

      expect(mockGetQuery).not.toHaveBeenCalled();
      expect(elMessageErrorSpy).toHaveBeenCalledWith(
        "This conversation is no longer available. Open it again from the sidebar."
      );
      expect(stateFor("A").isSending).toBe(false);
      expect(stateFor("A").refreshTurnIds).toEqual({});
    }
  );

  it.each(["msg-v2", "0"])(
    "does not POST when the assistant id is not a durable row id (%j)",
    async (nonDurableId) => {
      messageAt("A", 1, "non-durable assistant").id = nonDurableId;

      await makeComposable().refreshMessage(1);

      expect(mockGetQuery).not.toHaveBeenCalled();
      expect(elMessageErrorSpy).toHaveBeenCalledWith(
        "Refresh failed, please try again"
      );
      expect(stateFor("A").isSending).toBe(false);
      expect(stateFor("A").refreshTurnIds).toEqual({});
    }
  );

  it("shows conversation-gone toast when getQuery rejects with 404 conversation not found", async () => {
    mockGetQuery.mockRejectedValueOnce({
      response: {
        status: 404,
        data: {
          message: "conversation not found",
        },
      },
    });

    await makeComposable().refreshMessage(1);

    expect(elMessageErrorSpy).toHaveBeenCalledTimes(1);
    expect(elMessageErrorSpy).toHaveBeenCalledWith(
      "This conversation is no longer available. Open it again from the sidebar."
    );
    expect(stateFor("A").isSending).toBe(false);
  });

  it("reuses accepted structured attachments without sending a File or upload progress", async () => {
    stateFor("A").renderedChat = {
      messages: [
        buildChatMessage({
          role: "user",
          content: "Refresh this analysis",
          attachments: [
            {
              asset_id: "file_reads",
              name: "reads.fastq",
              size: 100,
              type: "application/gzip",
            },
          ],
        }),
        buildChatMessage({
          role: "assistant",
          content: "Old answer",
          id: "104",
          tool_name: "ChatAgent",
        }),
      ],
    };
    mockGetQuery.mockResolvedValueOnce(queryResponse());

    await makeComposable().refreshMessage(1);

    const call = mustGet(mockGetQuery.mock.calls[0], "structured refresh call");
    const formData = call[0] as FormData;
    expect(formData.get("query")).toBe("Refresh this analysis");
    expect(formData.get("attachments")).toBe(
      JSON.stringify([{ asset_id: "file_reads" }])
    );
    expect(formData.getAll("files")).toEqual([]);
    expect(call[1]).toEqual({ suppressErrorToast: true });
  });

  it("blocks refresh when an explicitly selected replacement upload is incomplete", async () => {
    stateFor("A").fileList = [
      {
        localId: "upload-pending",
        file: null,
        assetId: "file_pending",
        name: "pending.fastq",
        size: 1,
        type: "application/gzip",
        lastModified: 0,
        status: "uploading",
        partSize: 1,
        partCount: 1,
        receivedParts: [],
        loadedBytes: 0,
        speedBytesPerSecond: 0,
        etaSeconds: null,
        retryCount: 0,
        errorCode: null,
      },
    ];

    await makeComposable().refreshMessage(1);

    expect(mockGetQuery).not.toHaveBeenCalled();
    expect(stateFor("A").isSending).toBe(false);
  });

  it("preserves both rice IDs and tableCaption when refreshing a DataAgent table", async () => {
    mockGetQuery.mockResolvedValueOnce(
      queryResponse({
        tool_name: "DataAgent",
        answer: JSON.stringify({
          title: "Refreshed dual IDs",
          headers: ["Gene ID", "Gene ID", "Notes"],
          rows: [["Os01g0100100", "LOC_Os01g01010", "line1\nline2"]],
        }),
        id: "105",
        status: "SUCCEEDED",
      })
    );

    await makeComposable().refreshMessage(1);

    const rebuilt = messageAt("A", 1, "refreshed DataAgent table");
    expect(rebuilt.tableCaption).toBe("Refreshed dual IDs");
    expect(rebuilt.tableHeaders?.map((h) => h.label)).toEqual([
      "Gene ID",
      "Gene ID",
      "Notes",
    ]);
    expect(new Set(rebuilt.tableHeaders?.map((h) => h.prop)).size).toBe(3);
    const rows = rebuilt.content as Array<Record<string, unknown>>;
    expect(rebuilt.tableHeaders?.map((h) => rows[0]?.[h.prop])).toEqual([
      "Os01g0100100",
      "LOC_Os01g01010",
      "line1\nline2",
    ]);
  });

  it("decodes claim_evidence on refreshed KnowledgeAgent responses without leaking redacted excerpts", async () => {
    mockGetQuery.mockResolvedValueOnce(
      queryResponse({
        tool_name: "KnowledgeAgent",
        answer: JSON.stringify({
          content: "Refreshed answer [1].",
          doc_list: [{ pm: "1" }],
          claim_evidence: [
            {
              claim_id: "c1",
              claim_text: "Refreshed assertion",
              doc_id: "doc-1",
              version: "v2",
              locator: "sec. 1",
              relation: "supports",
              evidence_excerpt: "Secret excerpt",
              excerpt_redacted: true,
              ref_index: 1,
            },
            {
              claim_id: "c1",
              text: "Refreshed assertion",
              doc_id: "doc-1",
              version: "v2",
              locator: "sec. 3",
              relation: "related",
              evidence_excerpt: "Visible excerpt",
              ref_index: 1,
            },
          ],
        }),
        id: "106",
        status: "SUCCEEDED",
      })
    );

    await makeComposable().refreshMessage(1);

    const rebuilt = messageAt("A", 1, "refreshed claim_evidence");
    expect(rebuilt.claim_evidence).toEqual([
      {
        claim_id: "c1",
        text: "Refreshed assertion",
        doc_id: "doc-1",
        version: "v2",
        locator: "sec. 1",
        relation: "supports",
        excerpt_redacted: true,
        ref_index: 1,
      },
      {
        claim_id: "c1",
        text: "Refreshed assertion",
        doc_id: "doc-1",
        version: "v2",
        locator: "sec. 3",
        relation: "related",
        evidence_excerpt: "Visible excerpt",
        ref_index: 1,
      },
    ]);
    expect(rebuilt.claim_evidence?.[0]).not.toHaveProperty("evidence_excerpt");
  });

  it.each([
    {
      name: "406 unsupported_delivery_contract",
      status: 406,
      errorCode: "unsupported_delivery_contract",
      expectedMessage: enUS.chat.genomeDelivery.errors.unsupportedContract,
    },
    {
      name: "406 bare contract mismatch",
      status: 406,
      errorCode: undefined,
      expectedMessage: enUS.chat.genomeDelivery.errors.unsupportedContract,
    },
    {
      name: "422 delivery_control_conflict",
      status: 422,
      errorCode: "delivery_control_conflict",
      expectedMessage: enUS.chat.genomeDelivery.errors.controlConflict,
    },
    {
      name: "422 delivery_control_clarification_required",
      status: 422,
      errorCode: "delivery_control_clarification_required",
      expectedMessage:
        enUS.chat.genomeDelivery.errors.controlClarificationRequired,
    },
    {
      name: "422 unsupported_delivery_control",
      status: 422,
      errorCode: "unsupported_delivery_control",
      expectedMessage: enUS.chat.genomeDelivery.errors.unsupportedControl,
    },
    {
      name: "422 forbidden_private_field",
      status: 422,
      errorCode: "forbidden_private_field",
      expectedMessage: enUS.chat.genomeDelivery.errors.governanceRejected,
    },
  ])(
    "surfaces distinct governance error toast and clears pre-dispatch refresh turn ID for $name",
    async ({ status, errorCode, expectedMessage }) => {
      mockGetQuery.mockRejectedValueOnce({
        response: {
          status,
          data: {
            code: status,
            ...(errorCode ? { error_code: errorCode } : {}),
            message: "owner_secret should never leak",
            pre_dispatch: true,
          },
        },
      });

      await makeComposable().refreshMessage(1);

      expect(elMessageErrorSpy).toHaveBeenCalledTimes(1);
      expect(elMessageErrorSpy).toHaveBeenCalledWith(expectedMessage);
      expect(expectedMessage).not.toBe("Refresh failed, please try again");
      expect(stateFor("A").refreshTurnIds).toEqual({});
      expect(stateFor("A").isSending).toBe(false);
    }
  );

  it("retains refreshTurnIds when a 422 governance error lacks pre-dispatch provenance", async () => {
    mockGetQuery.mockRejectedValueOnce({
      response: {
        status: 422,
        data: {
          code: 422,
          error_code: "delivery_control_conflict",
        },
      },
    });

    await makeComposable().refreshMessage(1);

    expect(elMessageErrorSpy).toHaveBeenCalledWith(
      enUS.chat.genomeDelivery.errors.controlConflict
    );
    expect(stateFor("A").refreshTurnIds["101"]).toMatch(/^turn-/);
  });

  it("keeps generic refreshFailedRetry for non-governance 422 rejections", async () => {
    mockGetQuery.mockRejectedValueOnce({
      response: {
        status: 422,
        data: {
          code: 422,
          error_code: "research_dataset_not_found",
          pre_dispatch: true,
        },
      },
    });

    await makeComposable().refreshMessage(1);

    expect(elMessageErrorSpy).toHaveBeenCalledWith(
      "Refresh failed, please try again"
    );
    expect(stateFor("A").refreshTurnIds).toEqual({});
  });

  it("suppresses governance error toast if user switched away during refresh", async () => {
    const pending = deferred<ApiEnvelope<DecodedQueryData>>();
    mockGetQuery.mockReturnValueOnce(pending.promise);

    const promise = makeComposable().refreshMessage(1);
    currentChatId.value = "B";
    pending.reject({
      response: {
        status: 406,
        data: {
          error_code: "unsupported_delivery_contract",
          pre_dispatch: true,
        },
      },
    });
    await promise;

    expect(elMessageErrorSpy).not.toHaveBeenCalled();
    expect(stateFor("A").refreshTurnIds).toEqual({});
  });
});
