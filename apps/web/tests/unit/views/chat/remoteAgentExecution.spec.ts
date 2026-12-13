import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  useBotRemoteAgentRun,
  type RemoteAgentChatState,
} from "@/views/chat/composables/useBotRemoteAgentRun";
import { useRemoteAgentLifecycle } from "@/views/chat/composables/useRemoteAgentLifecycle";

const transport = vi.hoisted(() => ({
  submit: vi.fn(),
  request: vi.fn(),
  stream: vi.fn(),
}));

vi.mock("@/utils/request", () => ({
  createAbortableRequest: transport.submit,
  default: transport.request,
  abortRequest: vi.fn(),
}));

vi.mock("@/api/execution-events", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/execution-events")>()),
  openExecutionEventStreamById: transport.stream,
}));

const tool = "GeneNetworkAgent";
const dialogueId = "dialogue-42";
const assistantId = "msg-assistant";
const report =
  "# Network report\n\nThe synthetic network contains two modules.";
const query = { query: "Compare the synthetic modules" };

function workspace(owned: RemoteAgentChatState) {
  const options = { tool, dialogueId: "network-agent" } as const;
  const run = useBotRemoteAgentRun({
    ...options,
    getChatState: () => owned,
    capabilities: {
      [tool]: { enabled: true, execution: "agent_run", artifacts: true },
    },
  });
  const lifecycle = useRemoteAgentLifecycle({ ...options, run });
  return { run, lifecycle };
}

// HTTP 202 is unwrapped by the request interceptor. Exercise the actual
// product API decoder with the Web handler's code-200 QueryData body.
function admission(data: FormData, overrides = {}) {
  return {
    code: 200,
    data: {
      id: 19,
      tool_name: tool,
      answer: "",
      follow_up_questions: "",
      status: "ADMITTED",
      upload_path: "",
      download_path: "",
      server_file_path: "",
      compute_resource: "",
      reaction_type: "0",
      dialogue_id: dialogueId,
      schema_version: 2,
      execution_id: data.get("client_turn_id"),
      user_message_id: "msg-user",
      assistant_message_id: assistantId,
      ...overrides,
    },
  };
}

function terminalEvents(executionId: string, status = "succeeded") {
  const base = {
    schema_version: 2,
    execution_id: executionId,
    occurred_at: "2026-09-18T00:00:00Z",
    span_id: "root",
    attempt: 1,
    target: null,
  };
  return [
    {
      ...base,
      event_id: "evt-answer",
      seq: 1,
      type: "message.completed",
      status: "succeeded",
      source: "message",
      summary: { key: "message.completed", text: "Answer completed" },
      public_payload: {
        output_revision: 1,
        message_id: assistantId,
        source_message_id: assistantId,
        base_offset: 0,
        offset: report.length,
        total_length: report.length,
        chunk_index: 0,
        chunk_count: 1,
        content_sha256: "a".repeat(64),
        text: report,
      },
    },
    {
      ...base,
      event_id: "evt-terminal",
      seq: 2,
      type: `execution.${status}`,
      status,
      source: "runtime",
      summary: { key: `execution.${status}`, text: "Execution finished" },
      public_payload: {},
    },
  ];
}

function stream(events: unknown[]) {
  return new Response(
    events
      .map(
        (event) => `event: execution_event\ndata: ${JSON.stringify(event)}\n\n`
      )
      .join(""),
    { headers: { "Content-Type": "text/event-stream" } }
  );
}

describe("dedicated product execution V2", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.resetAllMocks();
    transport.submit.mockImplementation(async ({ data }) => admission(data));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("accepts a projection-free admission and hydrates the completed answer without task polling", async () => {
    const owned: RemoteAgentChatState = {};
    const { run, lifecycle } = workspace(owned);
    let deliver!: (response: Response) => void;
    transport.stream.mockReturnValueOnce(
      new Promise((resolve) => (deliver = resolve))
    );
    try {
      await expect(run.submit(query)).resolves.toBeNull();
      const executionId =
        transport.submit.mock.calls[0][0].data.get("client_turn_id");
      expect(run.state.value).toMatchObject({
        phase: "running",
        executionId,
        dialogueId,
        messageId: "19",
        projection: null,
        runId: null,
        error: null,
      });
      expect(owned).toMatchObject({
        executionId,
        dialogueId,
        messageId: "19",
        isSending: false,
      });
      expect(transport.stream).toHaveBeenCalledOnce();
      expect(transport.stream).toHaveBeenCalledWith(
        expect.objectContaining({ executionId, afterSeq: 0 })
      );
      deliver(stream(terminalEvents(executionId)));
      await vi.advanceTimersByTimeAsync(0);
      expect(run.state.value).toMatchObject({
        phase: "succeeded",
        finalReport: report,
        visibleReport: report,
        projection: { agent: tool, reportStage: "final", finalReport: report },
      });
      expect(owned.botLifecycle?.finalReport).toBe(report);
      expect(transport.request).not.toHaveBeenCalled();
      expect(transport.submit).toHaveBeenCalledOnce();
    } finally {
      lifecycle.dispose();
    }
  });

  it.each(["RUNNING", "DISPATCHING", "SUCCEEDED", "FAILED"])(
    "retries a lost acknowledgment at %s with the same turn and replays from the start",
    async (status) => {
      transport.submit
        .mockRejectedValueOnce(new Error("lost acknowledgment"))
        .mockImplementationOnce(async ({ data }) =>
          admission(data, { status, event_cursor: 2 })
        );
      const outcome = status === "FAILED" ? "failed" : "succeeded";
      transport.stream.mockImplementationOnce(async ({ executionId }) =>
        stream(terminalEvents(executionId, outcome))
      );
      const { run, lifecycle } = workspace({});
      try {
        await expect(run.submit(query)).rejects.toThrow("lost acknowledgment");
        expect(transport.stream).not.toHaveBeenCalled();
        await expect(run.submit(query)).resolves.toBeNull();
        const turnIds = transport.submit.mock.calls.map(([request]) =>
          request.data.get("client_turn_id")
        );
        expect(turnIds).toEqual([expect.stringMatching(/^turn-/), turnIds[0]]);
        await vi.advanceTimersByTimeAsync(0);
        expect(transport.stream).toHaveBeenCalledOnce();
        expect(transport.stream).toHaveBeenCalledWith(
          expect.objectContaining({ executionId: turnIds[0], afterSeq: 0 })
        );
        expect(run.state.value).toMatchObject({
          phase: outcome,
          error: null,
          finalReport: outcome === "succeeded" ? report : "",
        });
        expect(transport.request).not.toHaveBeenCalled();
      } finally {
        lifecycle.dispose();
      }
    }
  );

  it.each(["succeeded", "failed", "cancelled", "timed_out"])(
    "resumes a projection-free execution and retains %s on remount",
    async (status) => {
      const executionId = "turn-network-resume";
      const owned = { executionId, dialogueId, messageId: "19" };
      transport.stream.mockResolvedValueOnce(
        stream(terminalEvents(executionId, status))
      );
      const { run, lifecycle } = workspace(owned);
      try {
        await vi.advanceTimersByTimeAsync(0);
        expect(run.state.value.phase).toBe(status);
        const finalReport = status === "succeeded" ? report : "";
        expect(run.state.value.finalReport).toBe(finalReport);
        lifecycle.dispose();
        const restored = workspace(owned);
        try {
          await vi.advanceTimersByTimeAsync(0);
          expect(restored.run.state.value).toMatchObject({
            phase: status,
            finalReport,
          });
          expect(transport.stream).toHaveBeenCalledOnce();
          expect(transport.request).not.toHaveBeenCalled();
          expect(transport.submit).not.toHaveBeenCalled();
        } finally {
          restored.lifecycle.dispose();
        }
      } finally {
        lifecycle.dispose();
      }
    }
  );

  it.each([
    { execution_id: "turn-other" },
    { execution_id: "" },
    { dialogue_id: "../foreign" },
    { id: 0 },
    { tool_name: "DigitalDesignAgent" },
    { schema_version: 1 },
  ])("rejects invalid admission %j without attaching", async (overrides) => {
    transport.submit.mockImplementationOnce(async ({ data }) =>
      admission(data, overrides)
    );
    const { run, lifecycle } = workspace({});
    try {
      await expect(run.submit(query)).rejects.toThrow();
      await vi.advanceTimersByTimeAsync(0);
      expect(run.state.value.phase).toBe("failed");
      expect(transport.stream).not.toHaveBeenCalled();
      expect(transport.request).not.toHaveBeenCalled();
    } finally {
      lifecycle.dispose();
    }
  });
});
