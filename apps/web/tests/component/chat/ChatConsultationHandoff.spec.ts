import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { nextTick, ref } from "vue";
import { createMemoryHistory, createRouter } from "vue-router";
import type { BotUploadCapability } from "@/api/types";
import type { BotCapabilityByTool } from "@/views/chat/composables/useBotCapabilities";
import ChatView from "@/views/chat/ChatView.vue";
import {
  clearConsultationHandoff,
  consumeConsultationHandoff,
  stageConsultationHandoff,
} from "@/views/chat/utils/consultation-handoff";
import { userStore } from "@/stores";
import { createTestAppContext } from "../../helpers/test-app-context";

const chatViewState = vi.hoisted(() => ({
  states: null as ReturnType<
    typeof import("@/views/chat/composables/useChatStates").useChatStates
  > | null,
}));

const harness = vi.hoisted(() => ({
  history: [] as Array<{ dialogue_id: string; title_query: string }>,
  getQueryAbortable: vi.fn(),
  saveAs: vi.fn(),
}));

vi.mock("file-saver", () => ({ saveAs: harness.saveAs }));

const mockBotCapabilities = {
  byTool: ref<BotCapabilityByTool>({}),
  upload: ref<BotUploadCapability>({
    enabled: true,
    protocol: "obs-multipart-v2",
    upload_origin: "https://upload.example",
    max_file_bytes: 10 * 1024 * 1024 * 1024,
    max_attachments: 64,
  }),
  researchInput: ref({
    enabled: false,
    protocol: "research_input_resolution_v1",
    max_user_query_chars: 0,
    max_attachments_per_request: 0,
    max_research_dataset_paths: 0,
    max_research_input_references: 0,
  }),
  load: vi.fn().mockResolvedValue(undefined),
};

vi.mock("@/views/chat/composables/useChatStates", async (importOriginal) => {
  const actual =
    await importOriginal<
      typeof import("@/views/chat/composables/useChatStates")
    >();
  return {
    ...actual,
    useChatStates: () => {
      const states = actual.useChatStates();
      chatViewState.states = states;
      return states;
    },
  };
});

vi.mock("@/api/chat", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/chat")>();
  return {
    ...actual,
    getHistoryQuestionList: vi.fn(() =>
      Promise.resolve({ code: 200, data: harness.history })
    ),
    getConversationHistoryV2: vi.fn().mockResolvedValue({
      code: 200,
      data: {
        schema_version: 2,
        conversation_id: "saved",
        messages: [],
        executions: [],
      },
    }),
    getAnswerCheck: vi.fn().mockResolvedValue({ code: 200, data: [] }),
    getQueryAbortable: harness.getQueryAbortable,
  };
});

vi.mock("@/views/chat/composables/useBotCapabilities", () => ({
  useBotCapabilities: () => ({
    byTool: mockBotCapabilities.byTool,
    upload: mockBotCapabilities.upload,
    researchInput: mockBotCapabilities.researchInput,
    load: mockBotCapabilities.load,
  }),
}));

vi.mock("vue-element-plus-x", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-element-plus-x")>()),
  MentionSender: { name: "MentionSender", template: "<div />" },
  FilesCard: { name: "FilesCard", template: "<div />" },
}));

const stubs = {
  PhyAdaptiveShell: {
    name: "PhyAdaptiveShell",
    props: ["railOpen"],
    template:
      '<div><slot name="sidebar" /><slot name="header" /><slot name="main" /><slot name="workspace" /><slot name="artifact" /></div>',
  },
  Sidebar: {
    name: "Sidebar",
    props: ["chatList", "currentChatId"],
    template: "<div />",
  },
  ChatComposer: {
    name: "ChatComposer",
    props: ["selectedAgent", "chatMode", "modelValue"],
    setup(
      _props: unknown,
      { expose }: { expose: (value: Record<string, unknown>) => void }
    ) {
      expose({ openHeader: vi.fn(), closeHeader: vi.fn() });
      return {};
    },
    template:
      '<div data-testid="chat-composer" :data-mode="chatMode" :data-agent="selectedAgent">{{ modelValue }}</div>',
  },
  ChatCases: true,
  ChatDemoAskCta: false,
  PhyEmptyState: false,
  PhyErrorState: false,
  ChatMessageRow: true,
  ChatMessageContent: true,
  ScientificCifViewer: true,
  ElTour: true,
  ElTourStep: true,
};

async function mountChat(path: string, roles: string[]) {
  window.history.replaceState({}, "", path);
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/chat", name: "chat", component: ChatView },
      {
        path: "/cases/knowledge-agent",
        name: "knowledgeAgentCase",
        component: ChatView,
        meta: { demoKey: "knowledge" },
      },
    ],
  });
  await router.push(path);
  await router.isReady();
  const context = createTestAppContext({ router, locale: "en-US" });
  const store = userStore();
  store.SET_ROLES(roles);
  store.rolesLoading = false;
  store.expertEnabled = true;
  const wrapper = context.mount(ChatView, {
    attachTo: document.body,
    shallow: true,
    global: { stubs },
  });
  await flushPromises();
  await nextTick();
  return wrapper;
}

function requireChatStates() {
  if (!chatViewState.states) {
    throw new Error("Expected ChatView to initialize chat states");
  }
  return chatViewState.states;
}

describe("ChatView consultation handoff", () => {
  beforeEach(() => {
    harness.history = [];
    harness.getQueryAbortable.mockReset();
    chatViewState.states = null;
    clearConsultationHandoff();
  });

  afterEach(() => {
    clearConsultationHandoff();
    window.history.replaceState({}, "", "/");
    document.body.innerHTML = "";
  });

  it("prefills a new /chat dialogue in instant mode without auto-sending and consumes the handoff once", async () => {
    stageConsultationHandoff({
      query: "How to fine-tune AT1G01010? (ath)",
      preferredMode: "instant",
    });

    const wrapper = await mountChat("/chat", [
      "ChatAgent",
      "DigitalDesignAgent",
    ]);

    const states = requireChatStates();
    const activeId = states.currentChatId.value;
    expect(activeId.startsWith("new_")).toBe(true);
    const activeState = states.getChatState(activeId);
    expect(activeState.messageInput).toBe("How to fine-tune AT1G01010? (ath)");
    expect(activeState.mode).toBe("instant");
    expect(activeState.selectedAgent).toBe("");
    expect(harness.getQueryAbortable).not.toHaveBeenCalled();
    expect(consumeConsultationHandoff()).toBeNull();
    wrapper.unmount();
  });

  it("falls back to expert auto-routing without selecting DigitalDesignAgent when ChatAgent is unauthorized", async () => {
    stageConsultationHandoff({
      query: "How to fine-tune AT1G01010? (ath)",
      preferredMode: "instant",
    });

    const wrapper = await mountChat("/chat", [
      "KnowledgeAgent",
      "DigitalDesignAgent",
    ]);

    const states = requireChatStates();
    const activeState = states.getChatState(states.currentChatId.value);
    expect(activeState.messageInput).toBe("How to fine-tune AT1G01010? (ath)");
    expect(activeState.mode).toBe("expert");
    expect(activeState.selectedAgent).toBe("");
    expect(harness.getQueryAbortable).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("does not inject consultation handoff into an existing history dialogue (?dialogue_id=...) or demo route, and clears stale handoff", async () => {
    harness.history = [{ dialogue_id: "saved", title_query: "Saved chat" }];
    stageConsultationHandoff({
      query: "Should not leak into history",
      preferredMode: "instant",
    });

    const historyWrapper = await mountChat("/chat?dialogue_id=saved", [
      "ChatAgent",
      "DigitalDesignAgent",
    ]);
    const savedState = requireChatStates().getChatState("saved");
    expect(savedState.messageInput).toBe("");
    expect(consumeConsultationHandoff()).toBeNull();
    expect(harness.getQueryAbortable).not.toHaveBeenCalled();
    historyWrapper.unmount();

    stageConsultationHandoff({
      query: "Should not leak into missing dialogue fallback",
      preferredMode: "instant",
    });
    const missingWithHistory = await mountChat("/chat?dialogue_id=missing", [
      "ChatAgent",
      "DigitalDesignAgent",
    ]);
    expect(requireChatStates().getChatState("saved").messageInput).toBe("");
    expect(consumeConsultationHandoff()).toBeNull();
    missingWithHistory.unmount();

    harness.history = [];
    stageConsultationHandoff({
      query: "Should not leak into missing dialogue empty fallback",
      preferredMode: "instant",
    });
    const missingEmptyHistory = await mountChat("/chat?dialogue_id=missing", [
      "ChatAgent",
      "DigitalDesignAgent",
    ]);
    const emptyStates = requireChatStates();
    expect(
      emptyStates.getChatState(emptyStates.currentChatId.value).messageInput
    ).toBe("");
    expect(consumeConsultationHandoff()).toBeNull();
    missingEmptyHistory.unmount();

    stageConsultationHandoff({
      query: "Should not leak into demo route",
      preferredMode: "instant",
    });
    const demoWrapper = await mountChat("/cases/knowledge-agent", [
      "ChatAgent",
      "DigitalDesignAgent",
    ]);
    const demoStates = requireChatStates();
    const demoState = demoStates.getChatState(demoStates.currentChatId.value);
    expect(demoState.messageInput).toBe("");
    expect(consumeConsultationHandoff()).toBeNull();
    expect(harness.getQueryAbortable).not.toHaveBeenCalled();
    demoWrapper.unmount();
  });
});
