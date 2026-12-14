import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ElMessage } from "element-plus";
import { postExecutionAction } from "@/api/execution-events";
import i18n from "@/locales";
import {
  useBotRemoteAgentRun,
  type RemoteAgentChatState,
} from "@/views/chat/composables/useBotRemoteAgentRun";
import { useRemoteAgentLifecycle } from "@/views/chat/composables/useRemoteAgentLifecycle";
import { deferred } from "../../../helpers/mockFactories";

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

function cancellationReceipt(executionId: string, overrides = {}) {
  return {
    schema_version: 2,
    execution_id: executionId,
    request_id: transport.request.mock.calls[0][0].data.request_id,
    status: "cancelled",
    cancellation_outcome: "confirmed",
    supervisor_revision: 0,
    ...overrides,
  };
}

function stream(events: unknown[], name = "execution_event") {
  return new Response(
    events
      .map((event) => `event: ${name}\ndata: ${JSON.stringify(event)}\n\n`)
      .join(""),
    { headers: { "Content-Type": "text/event-stream" } }
  );
}

describe("dedicated product execution V2", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.resetAllMocks();
    vi.spyOn(ElMessage, "error").mockImplementation(vi.fn());
    transport.submit.mockImplementation(async ({ data }) => admission(data));
  });

  afterEach(() => {
    vi.restoreAllMocks();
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

  it("accepts only matching raw V2 action receipts", async () => {
    const action = {
      executionId: "turn-action",
      actionId: "action-1",
      expectedRevision: 7,
      surfaceId: "surface-1",
      widget: "choice",
      payload: { choice: "a" },
    };
    const receipt = {
      schema_version: 2,
      execution_id: action.executionId,
      operation_id: action.actionId,
      status: "running",
      supervisor_revision: 8,
    };
    transport.request.mockResolvedValueOnce(receipt);
    await expect(postExecutionAction(action)).resolves.toEqual(receipt);
    for (const invalid of [
      { code: 200, data: receipt },
      { ...receipt, operation_id: "other" },
      { ...receipt, schema_version: 1 },
      { ...receipt, supervisor_revision: -1 },
    ]) {
      transport.request.mockResolvedValueOnce(invalid);
      await expect(postExecutionAction(action)).rejects.toThrow(TypeError);
    }
  });

  it("sends one cancellation per pending execution and allows a retry after conflict", async () => {
    const { run, lifecycle } = workspace({});
    const pending = deferred<unknown>();
    transport.stream.mockReturnValueOnce(deferred<Response>().promise);
    transport.request.mockReturnValueOnce(pending.promise);
    try {
      await run.submit(query);
      expect(run.cancel()).toBe(true);
      expect(run.cancel()).toBe(false);
      expect(transport.request).toHaveBeenCalledOnce();

      pending.reject({ response: { status: 409 } });
      await vi.advanceTimersByTimeAsync(0);
      expect(ElMessage.error).toHaveBeenCalledOnce();
      expect(run.state.value.phase).toBe("running");

      transport.request.mockImplementationOnce(async ({ data }) => ({
        ...cancellationReceipt(transport.stream.mock.calls[0][0].executionId),
        request_id: data.request_id,
      }));
      expect(run.cancel()).toBe(true);
      await vi.advanceTimersByTimeAsync(0);
      expect(transport.request).toHaveBeenCalledTimes(2);
      expect(run.state.value.phase).toBe("cancelled");
    } finally {
      lifecycle.dispose();
    }
  });

  it.each(["conflict", "best_effort"])(
    "requests cancellation at the tracked revision and keeps tracking after %s",
    async (outcome) => {
      const owned: RemoteAgentChatState = {};
      const { run, lifecycle } = workspace(owned);
      transport.stream.mockImplementationOnce(async ({ executionId }) =>
        stream(
          [
            {
              schema_version: 2,
              execution_id: executionId,
              status: "running",
              latest_seq: 0,
              output_revision: 3,
              output_offset: 0,
              operation_revision: 7,
              tracking_health: "healthy",
              results: [],
              targets: [],
            },
          ],
          "execution_snapshot"
        )
      );
      try {
        await run.submit(query);
        await vi.advanceTimersByTimeAsync(0);
        const executionId = transport.stream.mock.calls[0][0].executionId;
        const before = run.state.value;
        if (outcome === "conflict") {
          transport.request.mockRejectedValueOnce({
            response: { status: 409 },
          });
        } else {
          transport.request.mockImplementationOnce(async () =>
            cancellationReceipt(executionId, {
              status: "running",
              cancellation_outcome: outcome,
            })
          );
        }
        run.cancel();
        expect(transport.request).toHaveBeenCalledExactlyOnceWith({
          url: `/api/v1/executions/${executionId}/cancel`,
          method: "post",
          suppressErrorToast: true,
          data: {
            request_id: expect.stringMatching(/^cancel-.+/),
            expected_revision: 7,
            reason: "user_requested",
          },
        });
        expect(run.state.value).toBe(before);
        await vi.advanceTimersByTimeAsync(0);
        expect(run.state.value.phase).toBe("running");
        expect(owned.generationStopped).toBe(false);
        expect(owned.botLifecycle?.status).toBe("RUNNING");
        expect(transport.stream.mock.calls[0][0].signal.aborted).toBe(false);
        if (outcome === "conflict") {
          expect(ElMessage.error).toHaveBeenCalledWith(
            i18n.global.t("chat.execution.cancelFailed")
          );
        } else {
          expect(ElMessage.error).not.toHaveBeenCalled();
        }
      } finally {
        lifecycle.dispose();
      }
    }
  );

  it.each([
    ["matching", {}, "cancelled"],
    ["wrong request", { request_id: "cancel-other" }, "running"],
    ["wrong execution", { execution_id: "turn-other" }, "running"],
    ["not cancelled", { status: "succeeded" }, "running"],
    ["not confirmed", { cancellation_outcome: "best_effort" }, "running"],
  ] as const)(
    "handles a %s cancellation receipt before dispatch without a Bot event",
    async (_, overrides, phase) => {
      const owned: RemoteAgentChatState = {};
      const { run, lifecycle } = workspace(owned);
      transport.stream.mockReturnValueOnce(deferred<Response>().promise);
      try {
        await run.submit(query);
        const { executionId, signal } = transport.stream.mock.calls[0][0];
        expect(lifecycle.snapshot.value?.phase).toBe("PREPARING");
        transport.request.mockImplementationOnce(async () =>
          cancellationReceipt(executionId, overrides)
        );
        run.cancel();
        expect(run.state.value.phase).toBe("running");
        await vi.advanceTimersByTimeAsync(0);
        expect(run.state.value.phase).toBe(phase);
        expect(owned.botLifecycle?.status).toBe(phase.toUpperCase());
        expect(lifecycle.snapshot.value).toMatchObject({
          phase: phase === "cancelled" ? "CANCELLED" : "PREPARING",
          terminal: phase === "cancelled",
        });
        expect(signal.aborted).toBe(phase === "cancelled");
      } finally {
        lifecycle.dispose();
      }
    }
  );

  it.each(["succeeded", "cancelled"])(
    "preserves the %s execution event over a late cancellation receipt",
    async (status) => {
      const { run, lifecycle } = workspace({});
      const events = deferred<Response>();
      const receipt = deferred<unknown>();
      transport.stream.mockReturnValueOnce(events.promise);
      transport.request.mockReturnValueOnce(receipt.promise);
      try {
        await run.submit(query);
        const executionId = transport.stream.mock.calls[0][0].executionId;
        run.cancel();
        expect(run.state.value.phase).toBe("running");
        events.resolve(stream(terminalEvents(executionId, status)));
        await vi.advanceTimersByTimeAsync(0);
        expect(run.state.value.phase).toBe(status);
        receipt.resolve(cancellationReceipt(executionId));
        await vi.advanceTimersByTimeAsync(0);
        expect(run.state.value.phase).toBe(status);
        expect(ElMessage.error).not.toHaveBeenCalled();
        expect(run.state.value.finalReport).toBe(
          status === "succeeded" ? report : ""
        );
        expect(run.cancel()).toBe(false);
        expect(transport.request).toHaveBeenCalledOnce();
      } finally {
        lifecycle.dispose();
      }
    }
  );

  it("ignores an otherwise confirmed receipt after reset and resubmission", async () => {
    const { run, lifecycle } = workspace({});
    const receipt = deferred<unknown>();
    transport.stream.mockReturnValue(deferred<Response>().promise);
    transport.request.mockReturnValueOnce(receipt.promise);
    try {
      await run.submit(query);
      const { executionId } = transport.stream.mock.calls[0][0];
      run.cancel();
      lifecycle.reset();
      run.reset();
      await run.submit(query);
      const replacement = run.state.value;
      expect(replacement.executionId).not.toBe(executionId);
      receipt.resolve(cancellationReceipt(executionId));
      await vi.advanceTimersByTimeAsync(0);
      expect(run.state.value).toBe(replacement);
      expect(run.state.value.phase).toBe("running");
      expect(ElMessage.error).not.toHaveBeenCalled();
    } finally {
      lifecycle.dispose();
    }
  });

  it("does not cancel a stale or detached execution", async () => {
    const owned: RemoteAgentChatState = {};
    const { run, lifecycle } = workspace(owned);
    transport.stream.mockReturnValueOnce(deferred<Response>().promise);
    try {
      await run.submit(query);
      const executionId = owned.executionId;
      owned.executionId = "turn-replacement";
      expect(run.cancel()).toBe(false);
      owned.executionId = executionId;
      lifecycle.reset();
      expect(run.cancel()).toBe(false);
      expect(transport.request).not.toHaveBeenCalled();
      expect(run.state.value.phase).toBe("running");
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
