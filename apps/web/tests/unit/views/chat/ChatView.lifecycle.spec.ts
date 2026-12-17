import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { AxiosHeaders } from "axios";
import { nextTick } from "vue";
import { ElMessage } from "element-plus";
import * as executionApi from "@/api/execution-events";
import { deferred } from "../../../helpers/mockFactories";

const testState = vi.hoisted(() => ({
  chatStates: null as ReturnType<
    typeof import("@/views/chat/composables/useChatStates").useChatStates
  > | null,
  uploadQueueOptions: null as
    | import("@/views/chat/composables/useResumableUploads").ResumableUploadQueueOptions
    | null,
}));

vi.mock("vue-element-plus-x", () => ({
  FilesCard: { name: "FilesCard", template: "<div />" },
  MentionSender: { name: "MentionSender", template: "<div />" },
}));

vi.mock("@/views/chat/composables/useChatStates", async (importOriginal) => {
  const actual =
    await importOriginal<
      typeof import("@/views/chat/composables/useChatStates")
    >();
  return {
    ...actual,
    useChatStates: () => {
      const state = actual.useChatStates();
      testState.chatStates = state;
      return state;
    },
  };
});

vi.mock("@/api/chat", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/chat")>();
  return {
    ...actual,
    getHistoryQuestionList: vi.fn(() => new Promise(() => undefined)),
    getFileDownUrlApi: vi.fn(),
    getAnalystAgentLog: vi.fn(() => new Promise(() => undefined)),
  };
});

vi.mock(
  "@/views/chat/composables/useResumableUploads",
  async (importOriginal) => {
    const actual =
      await importOriginal<
        typeof import("@/views/chat/composables/useResumableUploads")
      >();
    return {
      ...actual,
      useResumableUploads: (
        options: import("@/views/chat/composables/useResumableUploads").ResumableUploadQueueOptions
      ) => {
        testState.uploadQueueOptions = options;
        return actual.useResumableUploads(options);
      },
    };
  }
);

vi.mock("@/api/task", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/task")>();
  return {
    ...actual,
    getTaskLifecycle: vi.fn(() => new Promise(() => undefined)),
  };
});

vi.mock("@/utils/request", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/utils/request")>();
  return {
    ...actual,
    default: vi.fn().mockRejectedValue(new Error("offline test transport")),
  };
});

vi.mock("vue-router", async (importOriginal) => {
  const actual = await importOriginal<typeof import("vue-router")>();
  return {
    ...actual,
    useRouter: () => ({ push: vi.fn(), back: vi.fn(), go: vi.fn() }),
    useRoute: () => ({
      name: "chat",
      path: "/chat",
      meta: {},
      params: {},
      query: {},
      matched: [],
    }),
  };
});

import ChatView, {
  executionRunNeedsLiveSubscription,
  planExecutionTargetOpen,
  removeDeletedChat,
} from "@/views/chat/ChatView.vue";
import {
  applyExecutionEvent,
  createExecutionRunState,
  decodeExecutionEvent,
} from "@/views/chat/streaming/executionEvents";
import { buildChat } from "../../../helpers/chatBuilders";
import { createTestAppContext } from "../../../helpers/test-app-context";
import { initBotLifecycleState } from "@/views/chat/streaming/botLifecycleReducer";
import { parseBotProjection } from "@/views/chat/botProjection";
import { decodeChatHistory } from "@/api/types";
import { getAnalystAgentLog, getFileDownUrlApi } from "@/api/chat";
import { analystLogActivityKey } from "@/views/chat/composables/useLogView";
import { historyAssistantMetadata } from "@/views/chat/composables/useSelectChat";
import {
  decodeCitationDocuments,
  parseAgentAnswer,
} from "@/views/chat/utils/format";
import DeepGenomeArtifact from "@/components/research/DeepGenomeArtifact.vue";
import golden from "../../../fixtures/report-integrity/public-projection.json";

describe("ChatView lifecycle cleanup", () => {
  it("opens an authenticated V2 delivery without requiring a legacy message attachment", () => {
    expect(
      planExecutionTargetOpen({
        schemaVersion: 2,
        executionId: "turn-target",
        kind: "artifact",
        id: "artifact-1",
        eventId: "artifact-1",
        previewAvailable: true,
        deliveryUrl:
          "/api/v1/executions/turn-target/targets/artifact/artifact-1/content",
        todos: [],
      })
    ).toEqual({
      kind: "authenticated-v2",
      url: "/api/v1/executions/turn-target/targets/artifact/artifact-1/content",
    });
  });

  it("does not reconnect a terminal execution restored from history", () => {
    const terminal = {
      ...createExecutionRunState("turn-terminal"),
      status: "succeeded" as const,
      terminal: {
        status: "succeeded" as const,
        eventId: "event-terminal",
      },
    };

    expect(executionRunNeedsLiveSubscription("turn-terminal", terminal)).toBe(
      false
    );
    expect(executionRunNeedsLiveSubscription("turn-running", undefined)).toBe(
      true
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  it("reconciles cached complete report state in the mounted preview and View panel", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const wrapper = createTestAppContext({ locale: "en-US" }).mount(ChatView, {
      global: {
        stubs: {
          RouterLink: { props: ["to"], template: '<a :href="to"><slot /></a>' },
          ScientificMarkdown: {
            props: ["source"],
            template: "<article>{{ source }}</article>",
          },
          ChatComposer: {
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: {
            emits: ["copy"],
            template:
              '<button data-test="report-copy" @click="$emit(\'copy\')">Copy</button>',
          },
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
        },
      },
    });
    const state = testState.chatStates;
    if (!state) throw new Error("Chat state capture was not initialized");
    const message = {
      role: "assistant",
      id: "4000",
      tool_name: "InSilicoResearchAgent",
      status: "SUCCEEDED",
      content: "",
      botLifecycle: {
        ...initBotLifecycleState(),
        status: "SUCCEEDED" as const,
        reportRevision: 2,
        finalReport: "# Retained scientific result [1]",
        visibleReport: "# Retained scientific result [1]",
      },
      botProjection: parseBotProjection({
        agent: "InSilicoResearchAgent",
        status: "SUCCEEDED",
        report_revision: 3,
        report: { state: "degraded", degraded: true, source_artifact_count: 2 },
        report_warning_codes: ["report_synthesis_failed"],
      }),
    };
    state.getChatState("report-integrity").renderedChat = {
      dialogue_id: "report-integrity",
      messages: [message],
    };
    state.currentChatId.value = "report-integrity";
    await nextTick();
    await nextTick();
    expect(wrapper.get(".research-artifact-preview__title").text()).toBe(
      "Partial report available"
    );
    expect(
      wrapper
        .get(".research-artifact-preview")
        .element.closest(".phy-bubble-assistant")
    ).toBeNull();
    await wrapper.get('[data-test="report-copy"]').trigger("click");
    expect(writeText).toHaveBeenCalledWith("# Retained scientific result [1]");
    await wrapper.get(".research-artifact-preview button").trigger("click");
    await nextTick();
    expect(wrapper.get(".bot-report-state__status-label").text()).toBe(
      "Partial report available"
    );
    expect(
      wrapper.get('.bot-report-state [data-test="bot-report-content"]').text()
    ).toContain("Retained scientific result");
    expect(wrapper.find('[data-test="bot-report-warnings"]').exists()).toBe(
      true
    );

    const fixture = golden.cases.find(
      (entry) => entry.id === "partial-failed-deep-genome"
    );
    if (!fixture) throw new Error("Partial golden is missing");
    const [row] = decodeChatHistory([fixture.history]);
    if (!row?.projection) throw new Error("Partial projection is missing");
    const answer = parseAgentAnswer(row.answer);
    state.getChatState("report-integrity").renderedChat = {
      dialogue_id: "report-integrity",
      messages: [
        {
          ...historyAssistantMetadata(row),
          role: "assistant",
          id: row.id,
          tool_name: row.tool_name,
          status: row.status,
          content: String(answer.content),
          doc_list: decodeCitationDocuments(answer.doc_list),
        },
      ],
    };
    await nextTick();
    await nextTick();
    const expectedCopy =
      row.projection.intermediateReport +
      "\nReferences:\n1. Synthetic evidence.\nGoogle Scholar: https://scholar.google.com/scholar?q=Synthetic+evidence";
    await wrapper.get('[data-test="report-copy"]').trigger("click");
    expect(writeText).toHaveBeenLastCalledWith(expectedCopy);
    await wrapper.get(".research-artifact-preview button").trigger("click");
    const artifact = wrapper.getComponent(DeepGenomeArtifact);
    expect(artifact.props("markdown")).toBe(row.projection.intermediateReport);
    artifact.vm.$emit("action", "copy");
    await nextTick();
    expect(writeText).toHaveBeenLastCalledWith(expectedCopy);

    const createURL = vi
      .spyOn(URL, "createObjectURL")
      .mockReturnValue("blob:partial-report");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => undefined);
    vi.mocked(getFileDownUrlApi).mockResolvedValue({
      data: new Blob([row.projection.intermediateReport], {
        type: "text/markdown",
      }),
      status: 200,
      statusText: "OK",
      headers: {
        "content-type": "text/markdown",
        "content-disposition": 'attachment; filename="partial.md"',
      },
      config: { headers: new AxiosHeaders() },
    });
    artifact.vm.$emit("action", "download:Markdown");
    await flushPromises();
    const [form, options] =
      vi.mocked(getFileDownUrlApi).mock.calls.at(-1) ?? [];
    expect(form).toBeInstanceOf(FormData);
    expect((form as FormData).get("id")).toBe(row.id);
    expect((form as FormData).get("document_format")).toBe("Markdown");
    expect(options).toMatchObject({ suppressErrorToast: true });
    expect(click).toHaveBeenCalledOnce();
    const downloaded = createURL.mock.calls[0]?.[0];
    expect(downloaded).toBeInstanceOf(Blob);
    expect(await (downloaded as Blob).text()).toBe(
      row.projection.intermediateReport
    );
    wrapper.unmount();
    vi.unstubAllGlobals();
  });
  it("removes the deleted dialogue state and poller ownership through the ChatView deletion path", () => {
    const deleted = buildChat({ id: 1, dialogue_id: "deleted-dialogue" });
    const retained = buildChat({ id: 2, dialogue_id: "retained-dialogue" });
    const disposeDialogue = vi.fn();
    const removeChatState = vi.fn();

    const remaining = removeDeletedChat({
      chatList: [deleted, retained],
      deletedChat: deleted,
      disposeDialogue,
      removeChatState,
    });

    expect(disposeDialogue).toHaveBeenCalledWith("deleted-dialogue");
    expect(removeChatState).toHaveBeenCalledWith("deleted-dialogue");
    expect(remaining).toEqual([retained]);
  });

  async function mountActiveExecution(width = 1440) {
    vi.stubGlobal("innerWidth", width);
    const context = createTestAppContext({ locale: "en-US" });
    const wrapper = context.mount(ChatView, {
      global: {
        stubs: {
          RouterLink: {
            name: "RouterLink",
            props: ["to"],
            template: '<a :href="to"><slot /></a>',
          },
          ChatComposer: {
            name: "ChatComposer",
            props: ["modelValue"],
            emits: ["update:modelValue"],
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: true,
          ScientificMarkdown: {
            props: ["source"],
            template:
              '<div class="scientific-markdown-stub">{{ source }}</div>',
          },
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ExecutionActivityPanel: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
          ElAvatar: true,
          ElIcon: true,
          ElTable: true,
          ElTableColumn: true,
          ElButton: {
            template: '<button type="button"><slot /></button>',
          },
        },
      },
    });

    const state = testState.chatStates;
    if (!state) throw new Error("Chat state capture was not initialized");
    const dialogueId = "routing-dialogue";
    const executionId = "turn-routing-pending";
    state.getChatState(dialogueId).renderedChat = {
      dialogue_id: dialogueId,
      messages: [
        {
          role: "assistant",
          id: "101",
          tool_name: "",
          status: "ADMITTED",
          content: "",
          executionId,
        },
      ],
    };
    const decoded = decodeExecutionEvent({
      schema_version: 2,
      event_id: "evt-started",
      execution_id: executionId,
      seq: 1,
      type: "execution.started",
      status: "running",
      occurred_at: "2026-08-21T02:23:52.081366+00:00",
      source: "runtime",
      span_id: "span-expert-router",
      parent_span_id: null,
      work_unit_id: null,
      attempt: 1,
      summary: { key: "execution.started", text: "Execution started" },
      public_payload: {},
      target: null,
      idempotency_key: "execution:start",
    });
    if (!decoded.ok) throw new Error(decoded.reason);
    state.getChatState(dialogueId).executionRuns[executionId] =
      applyExecutionEvent(
        createExecutionRunState(executionId, 2),
        decoded.value
      );
    state.getChatState(dialogueId).selectedExecutionRunId = executionId;
    state.currentChatId.value = dialogueId;
    await nextTick();
    await nextTick();
    return {
      wrapper,
      state,
      chat: state.getChatState(dialogueId),
      executionId,
    };
  }

  it("renders streamed execution activity before Expert routing resolves the tool name", async () => {
    const { wrapper } = await mountActiveExecution();
    const row = wrapper.get('[data-message-id="101"]');
    expect(row.findComponent({ name: "ExecutionActivityPanel" }).exists()).toBe(
      true
    );

    wrapper.unmount();
  });

  it("keeps compact task controls reachable without covering the transcript by default", async () => {
    const { wrapper, state } = await mountActiveExecution(390);
    const toggle = '[data-testid="chat-rail-toggle"]';
    const rail = ".execution-rail";
    try {
      expect(wrapper.find(rail).exists()).toBe(false);
      expect(wrapper.get(toggle).attributes("aria-expanded")).toBe("false");
      await wrapper.get(toggle).trigger("click");
      expect(wrapper.get(toggle).attributes("aria-expanded")).toBe("true");
      expect(wrapper.get(rail).find(".execution-rail__cancel").exists()).toBe(
        true
      );
      await wrapper.get(toggle).trigger("click");
      expect(wrapper.find(rail).exists()).toBe(false);
      for (const width of [1280, 1279]) {
        vi.stubGlobal("innerWidth", width);
        window.dispatchEvent(new Event("resize"));
        await nextTick();
        expect(wrapper.find(rail).exists()).toBe(width === 1280);
      }
      await wrapper.get(toggle).trigger("click");
      state.currentChatId.value = "new_dialogue";
      await nextTick();
      expect(wrapper.find(rail).exists()).toBe(false);
      expect(wrapper.find(toggle).exists()).toBe(false);
    } finally {
      wrapper.unmount();
    }
  });

  it("ignores repeated rail cancellation until the request settles and lets the user retry", async () => {
    const { wrapper, executionId } = await mountActiveExecution();
    const error = vi.spyOn(ElMessage, "error").mockImplementation(vi.fn());
    const pending = deferred<Record<string, unknown>>();
    const cancel = vi
      .spyOn(executionApi, "cancelExecution")
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValue({
        status: "running",
        cancellation_outcome: "best_effort",
      });
    try {
      const button = wrapper.get(".execution-rail__cancel");
      await button.trigger("click");
      await button.trigger("click");
      expect(cancel).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ executionId })
      );
      pending.reject({ response: { status: 409 } });
      await flushPromises();
      expect(error).toHaveBeenCalledOnce();
      await button.trigger("click");
      expect(cancel).toHaveBeenCalledTimes(2);
    } finally {
      wrapper.unmount();
    }
  });

  it("closes the cancellation control when the V2 terminal event arrives", async () => {
    const { wrapper, chat, executionId } = await mountActiveExecution();
    vi.spyOn(executionApi, "cancelExecution").mockResolvedValue({
      status: "cancelled",
      cancellation_outcome: "confirmed",
    });
    try {
      await wrapper.get(".execution-rail__cancel").trigger("click");
      await flushPromises();
      const run = chat.executionRuns[executionId];
      expect(run.terminal).toBeNull();
      chat.executionRuns[executionId] = applyExecutionEvent(run, {
        ...run.events[0],
        eventId: "evt-cancelled",
        seq: 2,
        kind: "execution.cancelled",
        status: "cancelled",
      });
      await nextTick();
      expect(chat.executionRuns[executionId].terminal?.status).toBe(
        "cancelled"
      );
      expect(wrapper.find(".execution-rail__cancel").exists()).toBe(false);
    } finally {
      wrapper.unmount();
    }
  });

  it.each(["switch", "complete", "unmount"])(
    "does not report a late cancellation failure after %s",
    async (transition) => {
      const { wrapper, state, chat, executionId } =
        await mountActiveExecution();
      const error = vi.spyOn(ElMessage, "error").mockImplementation(vi.fn());
      const pending = deferred<Record<string, unknown>>();
      const cancel = vi
        .spyOn(executionApi, "cancelExecution")
        .mockReturnValueOnce(pending.promise);
      try {
        await wrapper.get(".execution-rail__cancel").trigger("click");
        expect(cancel).toHaveBeenCalledOnce();
        if (transition === "switch") {
          state.currentChatId.value = "another-dialogue";
        } else if (transition === "complete") {
          chat.executionRuns[executionId] = {
            ...chat.executionRuns[executionId],
            status: "succeeded",
            terminal: { status: "succeeded", eventId: "event-terminal" },
          };
        } else {
          wrapper.unmount();
        }
        pending.reject({ response: { status: 409 } });
        await flushPromises();
        expect(error).not.toHaveBeenCalled();
      } finally {
        if (transition !== "unmount") wrapper.unmount();
      }
    }
  );

  it("keeps canonical reference copy identical across assistant message shapes", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const context = createTestAppContext({ locale: "en-US" });
    const wrapper = context.mount(ChatView, {
      global: {
        stubs: {
          RouterLink: {
            name: "RouterLink",
            props: ["to"],
            template: '<a :href="to"><slot /></a>',
          },
          ChatComposer: {
            name: "ChatComposer",
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: {
            name: "ChatMessageActions",
            emits: ["copy"],
            template:
              '<button data-testid="action-copy" type="button" @click="$emit(\'copy\')">Copy</button>',
          },
          ScientificMarkdown: true,
          DeepGenomeResultViewer: true,
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
          ElAvatar: true,
          ElIcon: true,
          ElTable: true,
          ElTableColumn: true,
          ElButton: {
            template: '<button type="button"><slot /></button>',
          },
        },
      },
    });

    const state = testState.chatStates;
    if (!state) throw new Error("Chat state capture was not initialized");
    const dialogueId = "canonical-copy-dialogue";
    state.currentChatId.value = dialogueId;
    state.getChatState(dialogueId).renderedChat = {
      dialogue_id: dialogueId,
      messages: [
        {
          role: "assistant",
          content: "Answer text.",
          doc_list: [
            {
              citation: {
                runs: [
                  { text: "Journal", italic: true },
                  { text: " " },
                  { text: "12", bold: true },
                ],
                links: [
                  {
                    label: "PubMed",
                    href: "https://pubmed.ncbi.nlm.nih.gov/123/",
                  },
                ],
              },
              au: "Legacy Author",
              ti: "Legacy Title",
              asset_id: "private-asset-id",
            },
            { citation: null, asset_id: "private-rejected-slot" },
          ],
        },
      ],
    };
    await nextTick();

    await wrapper.get('[data-testid="action-copy"]').trigger("click");
    await Promise.resolve();

    const expected =
      "Answer text.\nReferences:\n1. Journal 12\nPubMed: https://pubmed.ncbi.nlm.nih.gov/123/\n\n2. Reference details unavailable.";
    expect(writeText).toHaveBeenCalledWith(expected);
    const copied = String(writeText.mock.calls[0]?.[0]);
    expect(copied).not.toContain("private-asset-id");
    expect(copied).not.toContain("private-rejected-slot");
    expect(copied).not.toContain("Legacy Author");
    expect(copied).not.toContain("Legacy Title");
    expect(copied).not.toContain('{"citation"');

    const docList =
      state.getChatState(dialogueId).renderedChat.messages[0].doc_list;
    const assistantShapes = [
      {
        role: "assistant",
        id: "history-row",
        content: "Answer text.",
        doc_list: docList,
      },
      {
        role: "assistant",
        content: "",
        blocks: [
          {
            type: "markdown" as const,
            authority: "agent" as const,
            text: "Answer text.",
            complete: true,
          },
        ],
        doc_list: docList,
      },
      {
        role: "assistant",
        content: "",
        blocks: [
          {
            type: "markdown" as const,
            authority: "agent" as const,
            text: "Answer text.",
            complete: true,
          },
          { type: "agent-surface" as const, authority: "agent" as const },
        ],
        doc_list: docList,
      },
      {
        role: "assistant",
        content: "Answer text.",
        instantMessage: true,
        doc_list: docList,
      },
    ];
    for (const message of assistantShapes) {
      writeText.mockClear();
      state.getChatState(dialogueId).renderedChat = {
        dialogue_id: dialogueId,
        messages: [message],
      };
      await nextTick();
      await wrapper.get('[data-testid="action-copy"]').trigger("click");
      await Promise.resolve();
      expect(writeText).toHaveBeenCalledWith(expected);
    }

    writeText.mockClear();
    state.getChatState(dialogueId).renderedChat = {
      dialogue_id: dialogueId,
      messages: [
        { role: "user", content: "User question.", doc_list: docList },
        {
          role: "user",
          content: "",
          blocks: [
            {
              type: "markdown",
              authority: "web",
              text: "Streamed user prompt.",
            },
          ],
        },
        {
          role: "assistant",
          content: "Rendered table",
          original: "Gene\nOs01g",
          tableHeaders: [{ prop: "gene", label: "Gene" }],
          doc_list: docList,
        },
      ],
    };
    await nextTick();
    const copyActions = wrapper.findAll('[data-testid="action-copy"]');
    await copyActions[0].trigger("click");
    await copyActions[1].trigger("click");
    await copyActions[2].trigger("click");
    await Promise.resolve();
    expect(writeText.mock.calls.map(([text]) => text)).toEqual([
      "User question.",
      "Streamed user prompt.",
      "Gene\nOs01g",
    ]);
    wrapper.unmount();
    vi.unstubAllGlobals();
  });

  it("renders report-backed Research previews regardless of lifecycle status", async () => {
    vi.stubGlobal("innerWidth", 1440);
    const context = createTestAppContext({ locale: "en-US" });
    const wrapper = context.mount(ChatView, {
      global: {
        stubs: {
          RouterLink: {
            name: "RouterLink",
            props: ["to"],
            template: '<a :href="to"><slot /></a>',
          },
          ChatComposer: {
            name: "ChatComposer",
            props: ["modelValue"],
            emits: ["update:modelValue"],
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: true,
          ScientificMarkdown: {
            props: ["source"],
            template:
              '<div class="scientific-markdown-stub">{{ source }}</div>',
          },
          DeepGenomeResultViewer: true,
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ExecutionActivityPanel: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
          ElAvatar: true,
          ElIcon: true,
          ElTable: true,
          ElTableColumn: true,
          ElButton: {
            template: '<button type="button"><slot /></button>',
          },
        },
      },
    });

    const state = testState.chatStates;
    if (!state) throw new Error("Chat state capture was not initialized");
    state.getChatState("research-dialogue").renderedChat = {
      dialogue_id: "research-dialogue",
      messages: [
        {
          role: "assistant",
          id: "research-running-1",
          tool_name: "InSilicoResearchAgent",
          status: "RUNNING",
          content: "# Partial Research report",
          artifacts: [
            {
              id: "intermediate-artifact",
              name: "intermediate.txt",
              kind: "file",
            },
          ],
        },
      ],
    };
    state.currentChatId.value = "research-dialogue";
    await nextTick();
    await nextTick();

    const row = wrapper.get('[data-message-id="research-running-1"]');
    expect(row.find(".research-artifact-preview").exists()).toBe(true);
    expect(row.get(".agent-lifecycle").text()).toBe("Running");
    expect(row.get(".research-artifact-preview__title").text()).toBe("Running");
    expect(row.text()).not.toContain("Finished");

    await row.get(".research-artifact-preview__open").trigger("click");
    await nextTick();

    const shell = wrapper.get(".phy-adaptive-shell");
    expect(shell.classes()).toContain("phy-adaptive-shell--execution");
    expect(shell.classes()).toContain("has-execution-rail");
    expect(shell.classes()).not.toContain("phy-adaptive-shell--artifact-split");
    expect(wrapper.find(".phy-adaptive-shell__artifact").exists()).toBe(false);
    expect(wrapper.find(".phy-adaptive-shell__rail").exists()).toBe(true);

    const workspace = wrapper.get(".phy-adaptive-shell__workspace");
    expect(workspace.get('[role="tab"]').text()).toContain("Running");
    expect(workspace.find(".execution-workspace__tab-close").exists()).toBe(
      true
    );
    expect(workspace.text()).toContain("Partial Research report");

    state.getChatState("research-dialogue").renderedChat = {
      dialogue_id: "research-dialogue",
      messages: [
        {
          role: "assistant",
          id: "82",
          tool_name: "InSilicoResearchAgent",
          status: "TIMEOUT",
          content: "",
          doc_list: [],
        },
      ],
    };
    await nextTick();
    await nextTick();

    const historyTimeout = wrapper.get('[data-message-id="82"]');
    expect(historyTimeout.get(".agent-lifecycle").text()).toBe("Timed out");
    expect(historyTimeout.find(".research-artifact-preview").exists()).toBe(
      false
    );
    expect(historyTimeout.text()).not.toContain("No references available.");
    expect(historyTimeout.text()).not.toContain("Finished");
    expect(historyTimeout.text()).not.toContain("Failed");

    state.getChatState("research-dialogue").renderedChat = {
      dialogue_id: "research-dialogue",
      messages: [
        {
          role: "assistant",
          id: "83",
          tool_name: "InSilicoResearchAgent",
          status: "RUNNING",
          content: "",
          doc_list: [],
        },
      ],
    };
    state.getChatState("research-dialogue").agentRunLifecycles["83"] = {
      id: 83,
      phase: "TIMED_OUT",
      terminal: true,
      child_task_count: 1,
      child_work_accepted: true,
      report_revision: 1,
      artifact_summary: {
        image_count: 0,
        output_directory_count: 0,
        has_report: false,
      },
      reconciliation: "FRESH",
      tracking_degraded: false,
      error_code: null,
    };
    await nextTick();
    await nextTick();

    const polledTimeout = wrapper.get('[data-message-id="83"]');
    expect(polledTimeout.get(".agent-lifecycle").text()).toBe("Timed out");
    expect(polledTimeout.find(".research-artifact-preview").exists()).toBe(
      false
    );
    expect(polledTimeout.text()).not.toContain("No references available.");
    expect(polledTimeout.text()).not.toContain("Finished");
    expect(polledTimeout.text()).not.toContain("Failed");

    wrapper.unmount();
  });

  it("wires resolveUploadTargetTool into useResumableUploads across chat modes", async () => {
    testState.uploadQueueOptions = null;
    const context = createTestAppContext({ locale: "en-US" });
    const wrapper = context.mount(ChatView, {
      global: {
        stubs: {
          RouterLink: {
            name: "RouterLink",
            props: ["to"],
            template: '<a :href="to"><slot /></a>',
          },
          ChatComposer: {
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: true,
          ScientificMarkdown: true,
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
        },
      },
    });
    try {
      const state = testState.chatStates;
      if (!state) throw new Error("Chat state capture was not initialized");
      expect(typeof testState.uploadQueueOptions?.targetTool).toBe("function");

      state.currentChatId.value = "upload-target-dialogue";
      state.chatMode.value = "expert";
      state.selectedAgent.value = "KnowledgeAgent";
      expect(testState.uploadQueueOptions?.targetTool?.()).toBe(
        "KnowledgeAgent"
      );

      state.selectedAgent.value = "";
      expect(testState.uploadQueueOptions?.targetTool?.()).toBe("");

      state.chatMode.value = "instant";
      expect(testState.uploadQueueOptions?.targetTool?.()).toBe("ChatAgent");
    } finally {
      wrapper.unmount();
    }
  });

  it("refreshes legacy task log when only lifecycle.terminal flips to true", async () => {
    vi.mocked(getAnalystAgentLog).mockReset();
    vi.mocked(getAnalystAgentLog).mockResolvedValue({
      code: 200,
      msg: "ok",
      data: {
        state: "SUCCEEDED",
        source: "BOT_RUN",
        text: "Final analyst log",
        revision: 2,
        truncated: false,
        can_request_legacy_refresh: false,
        error_code: null,
      },
    });

    const context = createTestAppContext({ locale: "en-US" });
    const wrapper = context.mount(ChatView, {
      global: {
        stubs: {
          RouterLink: {
            name: "RouterLink",
            props: ["to"],
            template: '<a :href="to"><slot /></a>',
          },
          ChatComposer: {
            setup(
              _props: unknown,
              { expose }: { expose: (value: Record<string, unknown>) => void }
            ) {
              expose({
                openHeader: vi.fn(),
                closeHeader: vi.fn(),
                popoverVisible: false,
              });
              return {};
            },
            template: "<div />",
          },
          ChatMessageActions: true,
          ScientificMarkdown: true,
          ChatSidebarNav: true,
          ChatHistoryList: true,
          FollowUpQuestions: true,
          ChatActivity: true,
          ChatAnalystLog: true,
          StreamMessage: true,
          TransferProgress: true,
          ElTour: true,
          ElTourStep: true,
          ElBacktop: true,
          ElDialog: true,
        },
      },
    });

    try {
      const state = testState.chatStates;
      if (!state) throw new Error("Chat state capture was not initialized");
      const dialogueId = "legacy-terminal-dialogue";
      const chatState = state.getChatState(dialogueId);
      chatState.renderedChat = {
        dialogue_id: dialogueId,
        messages: [
          {
            role: "assistant",
            id: "91",
            tool_name: "AnalystAgent",
            status: "RUNNING",
            content: "",
          },
        ],
      };
      chatState.activityExpandedByMessage[analystLogActivityKey("91")] = true;
      chatState.logData["91"] = {
        state: "PENDING",
        source: "BOT_RUN",
        text: "",
        revision: 1,
        truncated: false,
        can_request_legacy_refresh: false,
        error_code: null,
      };
      chatState.agentRunLifecycles["91"] = {
        id: 91,
        phase: "RUNNING",
        terminal: false,
        child_task_count: 1,
        child_work_accepted: true,
        report_revision: 1,
        artifact_summary: {
          image_count: 0,
          output_directory_count: 0,
          has_report: false,
        },
        reconciliation: "FRESH",
        tracking_degraded: false,
        error_code: null,
      };
      state.currentChatId.value = dialogueId;
      await nextTick();
      await flushPromises();

      vi.mocked(getAnalystAgentLog).mockClear();

      chatState.agentRunLifecycles["91"] = {
        ...chatState.agentRunLifecycles["91"],
        terminal: true,
      };
      await nextTick();
      await flushPromises();

      expect(getAnalystAgentLog).toHaveBeenCalledTimes(1);
      expect(getAnalystAgentLog).toHaveBeenCalledWith({ id: "91" });
    } finally {
      wrapper.unmount();
    }
  });
});
