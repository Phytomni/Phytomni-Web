import { beforeEach, describe, expect, it, vi } from "vitest";
import request from "@/utils/request";
import {
  normalizeDeliveryControlsPayload,
  stopPendingLateDelivery,
} from "@/api/execution-events";

vi.mock("@/utils/request", () => ({
  default: vi.fn(),
}));

const mockRequest = vi.mocked(request);

describe("execution delivery API helpers", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("normalizes delivery controls cleanly and drops empty payloads", () => {
    expect(normalizeDeliveryControlsPayload(undefined)).toBeUndefined();
    expect(
      normalizeDeliveryControlsPayload({ recompute: false })
    ).toBeUndefined();
    expect(
      normalizeDeliveryControlsPayload({
        recompute: true,
        reference_ids: [" file-1 ", "", "file-1", "file-2"],
        confirmation_id: " conf-7 ",
      })
    ).toEqual({
      recompute: true,
      reference_ids: ["file-1", "file-2"],
      confirmation_id: "conf-7",
    });
  });

  it("posts stopPendingLateDelivery without owner fields and validates response", async () => {
    mockRequest.mockResolvedValueOnce({
      code: 200,
      data: {
        schema_version: 2,
        execution_id: "exec-stop-1",
        run_id: "run-stop-1",
        pending_late_delivery_stopped: true,
        stop_pending_late_delivery_at: "2026-12-25T12:20:00Z",
        idempotent_replay: false,
      },
    });

    const result = await stopPendingLateDelivery({
      executionId: "exec-stop-1",
      reason: "  close late window  ",
    });

    expect(mockRequest).toHaveBeenCalledWith({
      url: "/api/v1/executions/exec-stop-1/delivery/stop-late-delivery",
      method: "post",
      data: {
        stop_pending_late_delivery: true,
        reason: "close late window",
      },
      suppressErrorToast: true,
    });
    expect(result.data.pending_late_delivery_stopped).toBe(true);
    expect(result.data.run_id).toBe("run-stop-1");
  });

  it("rejects stopPendingLateDelivery responses carrying forbidden private keys in delivery_view", async () => {
    mockRequest.mockResolvedValueOnce({
      code: 200,
      data: {
        schema_version: 2,
        execution_id: "exec-stop-2",
        run_id: "run-stop-2",
        pending_late_delivery_stopped: true,
        stop_pending_late_delivery_at: "2026-12-25T12:20:00Z",
        idempotent_replay: false,
        delivery_view: {
          contract_version: "0",
          contract_mode: "legacy_readonly",
          authorized: true,
          run_id: "run-stop-2",
          status: "failed",
          service: "failed",
          complete: false,
          formal_missing: [],
          reusable: false,
          rejection_reasons: [],
          owner_secret: "leaked",
        },
      },
    });

    await expect(
      stopPendingLateDelivery({ executionId: "exec-stop-2" })
    ).rejects.toThrow(/forbidden_private_field/);
  });
});
