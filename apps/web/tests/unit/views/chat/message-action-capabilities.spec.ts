import { describe, expect, it } from "vitest";
import { messageActionCapabilities } from "@/views/chat/utils/message-action-capabilities";

describe("messageActionCapabilities", () => {
  it.each([
    { role: "user", id: "11", tool_name: "ChatAgent" },
    { role: "assistant", tool_name: "ChatAgent" },
    {
      role: "assistant",
      id: "11",
      streaming: true,
      tool_name: "ChatAgent",
    },
  ])("keeps server-backed actions hidden for %#", (message) => {
    expect(messageActionCapabilities(message)).toEqual({
      canRefresh: false,
      canReact: false,
      generatedFormats: [],
    });
  });

  it("enables refresh and reactions for a persisted assistant row", () => {
    expect(messageActionCapabilities({ role: "assistant", id: "11" })).toEqual({
      canRefresh: true,
      canReact: true,
      generatedFormats: [],
    });
  });

  it("exposes the supported generated formats only for persisted rows", () => {
    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "11",
        tool_name: "DataAgent",
      }).generatedFormats
    ).toEqual(["PDF", "Markdown", "Xlsx"]);

    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "12",
        tool_name: "ReviewAgent",
      }).generatedFormats
    ).toEqual(["PDF", "Markdown", "Word"]);

    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "13",
        tool_name: "DeepGenomeAgent",
      }).generatedFormats
    ).toEqual(["PDF", "Markdown", "Word"]);

    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "14",
        tool_name: "BriefGeneAgent",
      }).generatedFormats
    ).toEqual(["PDF", "Markdown", "Word"]);
  });

  it.each([
    "FAILED",
    "TIMED_OUT",
    "CANCELLED",
    "failed",
    "timed_out",
    "cancelled",
  ])(
    "allows retry refresh but hides reactions and generated downloads for %s",
    (status) => {
      expect(
        messageActionCapabilities({
          role: "assistant",
          id: "21",
          tool_name: "DataAgent",
          status,
        })
      ).toEqual({
        canRefresh: true,
        canReact: false,
        generatedFormats: [],
      });
    }
  );

  it("allows retry refresh but hides reactions and generated downloads on streamTerminalFailure", () => {
    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "22",
        tool_name: "DeepGenomeAgent",
        streamTerminalFailure: "interrupted",
      })
    ).toEqual({
      canRefresh: true,
      canReact: false,
      generatedFormats: [],
    });
  });

  it.each(["ADMITTED", "QUEUED", "RUNNING", "INPUT_REQUIRED", "waiting_input"])(
    "hides refresh, reactions, and generated downloads while non-terminal (%s)",
    (status) => {
      expect(
        messageActionCapabilities({
          role: "assistant",
          id: "23",
          tool_name: "ReviewAgent",
          status,
        })
      ).toEqual({
        canRefresh: false,
        canReact: false,
        generatedFormats: [],
      });
    }
  );

  it("uses executionRun terminal/active status when message.status is stale", () => {
    expect(
      messageActionCapabilities({
        role: "assistant",
        id: "24",
        tool_name: "DataAgent",
        status: "running",
        executionRun: {
          schemaVersion: 2,
          executionId: "exec-1",
          botRunId: null,
          agentSlug: null,
          selectedAgentId: null,
          routeReasonCode: null,
          executionStage: null,
          trackingHealth: "healthy",
          delivery: "live",
          latestSeq: 2,
          outputRevision: 1,
          outputOffset: 0,
          outputCompleted: false,
          outputText: "",
          operationRevision: 0,
          operations: [],
          activeSpanIds: [],
          todoDeclared: false,
          todos: [],
          results: [],
          targets: [],
          failedWorkUnitIds: [],
          warnings: [],
          inputRequired: null,
          contextStage: null,
          status: "failed",
          terminal: {
            status: "failed",
            eventId: "evt-2",
            resultRevision: 1,
          },
          events: [],
          startedAt: null,
          lastContactAt: null,
        },
      })
    ).toEqual({
      canRefresh: true,
      canReact: false,
      generatedFormats: [],
    });
  });
});
