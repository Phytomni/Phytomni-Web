import { describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import {
  applyAgentCaseDemo,
  askThisAgentFromDemo,
  demoAskTarget,
  routeDemoKey,
} from "@/views/chat/composables/useChatDemoCase";
import { useChatStates } from "@/views/chat/composables/useChatStates";
import { demoDialogueId } from "@/views/chat/demos/catalog";

describe("useChatDemoCase", () => {
  it("keeps the accepted DeepGenome demo explicitly final without changing its scientific text", async () => {
    const { artifactPresentationForMessage } =
      await import("@/views/chat/utils/artifact-policy");
    const { reportLifecycleForMessage, reportPresentationFor } =
      await import("@/views/chat/utils/report-presentation");
    const { currentChatId, getChatState } = useChatStates();
    applyAgentCaseDemo({ demoKey: "deep-genome", currentChatId, getChatState });
    const message = getChatState(
      currentChatId.value
    ).renderedChat?.messages.find((entry) => entry.role === "assistant");
    if (!message) throw new Error("Demo report is missing");
    const selected = artifactPresentationForMessage(message);
    expect(selected?.report).toBe(message.content);
    expect(
      reportPresentationFor(
        reportLifecycleForMessage(message),
        selected ?? undefined
      ).state
    ).toBe("complete");
  });
  it("hydrates demo:knowledge from the catalog and does not touch chatList", () => {
    const { currentChatId, getChatState } = useChatStates();
    const chatList: unknown[] = [];
    const applied = applyAgentCaseDemo({
      demoKey: "knowledge",
      currentChatId,
      getChatState,
    });
    expect(applied.ok).toBe(true);
    expect(currentChatId.value).toBe(demoDialogueId("knowledge"));
    expect(chatList).toEqual([]);
    const state = getChatState(currentChatId.value);
    expect(state.renderedChat?.messages.length).toBeGreaterThan(0);
    expect(state.historyHydration).toBe("new");
    expect(state.isSending).toBe(false);
  });

  it("hydrates analyst as empty messages plus empty keys", () => {
    const { currentChatId, getChatState } = useChatStates();
    const applied = applyAgentCaseDemo({
      demoKey: "analyst",
      currentChatId,
      getChatState,
    });
    expect(applied.ok).toBe(true);
    expect(applied.empty?.titleKey).toBe("chat.cases.demoEmpty.title");
    expect(getChatState(currentChatId.value).renderedChat?.messages).toEqual(
      []
    );
  });

  it("returns load-error keys when the fixture is missing", () => {
    const { currentChatId, getChatState } = useChatStates();
    const applied = applyAgentCaseDemo({
      demoKey: "knowledge",
      currentChatId,
      getChatState,
      fixtureOverride: null,
    });
    expect(applied.ok).toBe(false);
    expect(applied.error?.titleKey).toBe("chat.cases.demoLoadError.title");
  });

  it("builds the ask-this-agent target without the example question", () => {
    expect(demoAskTarget("knowledge")).toEqual({
      path: "/chat",
      chatMode: "expert",
      tool: "KnowledgeAgent",
      query: "",
    });
  });

  it("reads demoKey from route meta and ignores unknown keys", () => {
    expect(routeDemoKey({ meta: { demoKey: "knowledge" } })).toBe("knowledge");
    expect(routeDemoKey({ meta: { demoKey: "research" } })).toBeNull();
    expect(routeDemoKey({ meta: {} })).toBeNull();
  });

  it("asks this agent into a new Expert chat with the tool and an empty draft", async () => {
    const chatMode = ref<"instant" | "expert">("instant");
    const messageInput = ref("sample question");
    const selectedAgent = ref("");
    const router = {
      push: vi
        .fn()
        .mockResolvedValueOnce({ type: "aborted" })
        .mockResolvedValueOnce(undefined),
    };

    const options = {
      demoKey: "knowledge" as const,
      router,
      chatMode,
      messageInput,
      selectedAgent,
      authorizedAgentTools: ["KnowledgeAgent"],
    };

    await askThisAgentFromDemo(options);
    expect(chatMode.value).toBe("instant");
    expect(messageInput.value).toBe("sample question");
    expect(selectedAgent.value).toBe("");
    await askThisAgentFromDemo(options);
    expect(router.push).toHaveBeenCalledWith({ name: "chat" });
    expect(router.push).toHaveBeenCalledTimes(2);
    expect(chatMode.value).toBe("expert");
    expect(selectedAgent.value).toBe("KnowledgeAgent");
    expect(messageInput.value).toBe("");
  });
});
