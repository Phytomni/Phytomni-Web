import { describe, expect, it } from "vitest";
import {
  applyCancelledTaskDraft,
  resolveCancellableTaskRowId,
} from "@/views/chat/composables/applyCancelledTaskDraft";
import type { ChatMessage, ChatUIState } from "@/views/chat/types";

function stateWithMessages(messages: ChatMessage[]): ChatUIState {
  return {
    renderedChat: { messages },
  } as ChatUIState;
}

describe("applyCancelledTaskDraft", () => {
  it("never falls back to a previous turn when the current row is unknown", () => {
    const state = stateWithMessages([
      { role: "assistant", content: "older", id: "88" },
      { role: "user", content: "next" },
      { role: "assistant", content: "" },
    ]);
    expect(resolveCancellableTaskRowId(state)).toBeNull();
    state.renderedChat?.messages.pop();
    expect(resolveCancellableTaskRowId(state)).toBeNull();
  });

  it("does not mark the user message when both messages share a row id", () => {
    const state = stateWithMessages([
      { role: "user", content: "q", id: "88" },
      { role: "assistant", content: "draft", id: "88" },
    ]);
    expect(applyCancelledTaskDraft(state, "88", "Stopped")?.content).toBe(
      "draft"
    );
    expect(state.renderedChat?.messages[0].status).toBeUndefined();
  });

  it("resolves the latest assistant Web row id", () => {
    const chatState = stateWithMessages([
      { role: "user", content: "q" },
      { role: "assistant", content: "draft", id: "88" },
    ]);
    expect(resolveCancellableTaskRowId(chatState)).toBe("88");
  });

  it("keeps streamed tokens and marks the same row cancelled", () => {
    const chatState = stateWithMessages([
      { role: "assistant", content: "already streamed tokens", id: "88" },
    ]);
    const message = applyCancelledTaskDraft(
      chatState,
      "88",
      "Generation stopped"
    );
    expect(message?.status).toBe("CANCELLED");
    expect(message?.content).toBe("already streamed tokens");
    expect(message?.streamTerminalFailure).toBe("cancelled");
  });
});
