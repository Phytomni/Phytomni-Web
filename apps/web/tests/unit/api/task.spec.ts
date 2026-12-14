import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/utils/request", () => ({
  default: vi.fn(),
  createAbortableRequest: vi.fn(),
}));

import request, { createAbortableRequest } from "@/utils/request";
import { cancelTask, getTaskLifecycle, getTaskList } from "@/api/task";

const mockCreateAbortableRequest = vi.mocked(createAbortableRequest);
const mockRequest = vi.mocked(request);

describe("getTaskLifecycle — wire contract", () => {
  beforeEach(() => {
    mockCreateAbortableRequest.mockReset();
  });

  it("uses the caller request ID for a quiet abortable lifecycle read", async () => {
    const data = {
      id: 42,
      phase: "PREPARING",
      terminal: false,
      child_task_count: 0,
      child_work_accepted: false,
      report_revision: 0,
      artifact_summary: {
        image_count: 0,
        output_directory_count: 0,
        has_report: false,
      },
      reconciliation: "CACHED",
      tracking_degraded: false,
      error_code: null,
    };
    mockCreateAbortableRequest.mockResolvedValueOnce({ code: 200, data });

    await expect(getTaskLifecycle("42", "lifecycle-42")).resolves.toEqual({
      code: 200,
      data,
    });
    expect(mockCreateAbortableRequest).toHaveBeenCalledWith({
      url: "/api/v1/async-tasks/42/lifecycle",
      method: "get",
      requestId: "lifecycle-42",
      suppressErrorToast: true,
    });
  });

  it.each(["", "0", "-1", "1.5", "bot-run", "9007199254740992"])(
    "rejects invalid local task ID %s before Axios",
    (id) => {
      expect(() => getTaskLifecycle(id, "lifecycle-invalid")).toThrow(
        "Invalid task row ID"
      );
      expect(mockCreateAbortableRequest).not.toHaveBeenCalled();
    }
  );
});

describe("cancelTask — execution control contract", () => {
  const task = { id: 42, execution_id: "turn-42", status: "RUNNING" };
  const snapshot = {
    schema_version: 2,
    execution_id: task.execution_id,
    latest_seq: 0,
    status: "admitted",
    output_revision: 0,
    output_offset: 0,
    operation_revision: 7,
    tracking_health: "pending",
    active_span_ids: [],
    todos: [],
    results: [],
    targets: [],
    warnings: [],
  };

  beforeEach(() => {
    mockRequest.mockReset();
  });

  it("decodes only the supplied execution id and never derives it from a legacy id", async () => {
    const rows = [task, { id: 43, status: "RUNNING" }];
    mockRequest.mockResolvedValueOnce({
      code: 200,
      data: { total: 2, total_pages: 1, gene_list: rows },
    });
    expect((await getTaskList()).data.gene_list).toEqual(rows);
  });

  it("reads the matching owner snapshot then posts its operation revision and checks the receipt", async () => {
    mockRequest.mockResolvedValueOnce({ code: 200, data: snapshot });
    mockRequest.mockImplementationOnce(async (config) => ({
      schema_version: 2,
      execution_id: task.execution_id,
      request_id: (config.data as { request_id: string }).request_id,
      supervisor_revision: 8,
      status: "cancelled",
      cancellation_outcome: "confirmed",
    }));
    await expect(cancelTask(task)).resolves.toMatchObject({
      status: "cancelled",
      cancellation_outcome: "confirmed",
    });
    expect(mockRequest).toHaveBeenNthCalledWith(1, {
      url: "/api/v1/executions/turn-42",
      method: "get",
      suppressErrorToast: true,
    });
    expect(mockRequest).toHaveBeenNthCalledWith(2, {
      url: "/api/v1/executions/turn-42/cancel",
      method: "post",
      suppressErrorToast: true,
      data: {
        request_id: expect.stringMatching(/^cancel-turn-/),
        expected_revision: 7,
        reason: "user_requested",
      },
    });
  });

  it.each([undefined, "", "../task", "bad id", "x".repeat(129)])(
    "rejects an absent or malformed execution id %s before Axios",
    async (execution_id) => {
      await expect(cancelTask({ ...task, execution_id })).rejects.toThrow();
      expect(mockRequest).not.toHaveBeenCalled();
    }
  );

  it.each(["", "0", "-1", "bot-run"])(
    "rejects an invalid local task id %s before Axios",
    async (id) => {
      await expect(cancelTask({ ...task, id: Number(id) })).rejects.toThrow();
      expect(mockRequest).not.toHaveBeenCalled();
    }
  );

  it.each([
    { execution_id: "another-turn" },
    { status: "succeeded" },
    { status: "cancellation_requested" },
    { operation_revision: -1 },
    { terminal: { event_id: "event-1", status: "cancelled" } },
  ])("does not submit an invalid or stale cancellation: %o", async (patch) => {
    mockRequest.mockResolvedValueOnce({
      code: 200,
      data: { ...snapshot, ...patch },
    });
    await expect(cancelTask(task)).rejects.toThrow();
    expect(mockRequest).toHaveBeenCalledOnce();
  });

  it("does not accept a mismatched execution receipt", async () => {
    mockRequest
      .mockResolvedValueOnce({ code: 200, data: snapshot })
      .mockResolvedValueOnce({
        schema_version: 2,
        execution_id: "turn-42",
        request_id: "other",
        status: "cancelled",
        supervisor_revision: 8,
      });
    await expect(cancelTask(task)).rejects.toThrow(
      "Invalid execution operation receipt"
    );
  });
});
