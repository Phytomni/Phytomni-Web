import i18n from "@/locales";
import { isRecord } from "@/api/contracts";
import { requestApi, type ApiEnvelope } from "@/api/types";
import { getToken } from "@/utils/auth";
import request from "@/utils/request";
import {
  decodeExecutionEvent,
  decodeExecutionEventPage,
  decodeExecutionProjection,
  decodeExecutionTargetResolution,
  type ExecutionEvent,
  type ExecutionEventPage,
  type ExecutionProjection,
  type ExecutionTarget,
  type ExecutionTargetResolution,
} from "@/views/chat/streaming/executionEvents";

function required<T>(
  result: { ok: true; value: T } | { ok: false; reason: string }
): T {
  if (!result.ok) throw new TypeError(result.reason);
  return result.value;
}

function executionURL(
  dialogueId: string,
  runId: string,
  suffix: string
): string {
  return (
    `/api/v1/conversations/${encodeURIComponent(dialogueId)}` +
    `/runs/${encodeURIComponent(runId)}/${suffix}`
  );
}

function publicExecutionURL(executionId: string, suffix = ""): string {
  const base = `/api/v1/executions/${encodeURIComponent(executionId)}`;
  return suffix ? `${base}/${suffix}` : base;
}

export function getExecutionEvents(data: {
  dialogueId: string;
  runId: string;
  afterSeq?: number;
  limit?: number;
}): Promise<ApiEnvelope<ExecutionEventPage>> {
  return requestApi(
    {
      url: executionURL(data.dialogueId, data.runId, "events"),
      method: "get",
      params: { after_seq: data.afterSeq ?? 0, limit: data.limit ?? 200 },
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionEventPage(value))
  );
}

export function getExecutionProjection(data: {
  dialogueId: string;
  runId: string;
}): Promise<ApiEnvelope<ExecutionProjection>> {
  return requestApi(
    {
      url: executionURL(data.dialogueId, data.runId, "event-projection"),
      method: "get",
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionProjection(value))
  );
}

export function getExecutionEvent(data: {
  dialogueId: string;
  runId: string;
  eventId: string;
}): Promise<ApiEnvelope<ExecutionEvent>> {
  return requestApi(
    {
      url: executionURL(
        data.dialogueId,
        data.runId,
        `events/${encodeURIComponent(data.eventId)}`
      ),
      method: "get",
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionEvent(value))
  );
}

export function getExecutionTarget(data: {
  dialogueId: string;
  runId: string;
  target: ExecutionTarget;
}): Promise<ApiEnvelope<ExecutionTargetResolution>> {
  return requestApi(
    {
      url: executionURL(
        data.dialogueId,
        data.runId,
        `targets/${encodeURIComponent(data.target.kind)}/${encodeURIComponent(
          data.target.id
        )}`
      ),
      method: "get",
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionTargetResolution(value))
  );
}

export function getExecutionEventsById(data: {
  executionId: string;
  afterSeq?: number;
  limit?: number;
}): Promise<ApiEnvelope<ExecutionEventPage>> {
  return requestApi(
    {
      url: publicExecutionURL(data.executionId, "events"),
      method: "get",
      params: { after_seq: data.afterSeq ?? 0, limit: data.limit ?? 200 },
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionEventPage(value))
  );
}

export function getExecutionProjectionById(data: {
  executionId: string;
}): Promise<ApiEnvelope<ExecutionProjection>> {
  return requestApi(
    {
      url: publicExecutionURL(data.executionId),
      method: "get",
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionProjection(value))
  );
}

export function getExecutionTargetById(data: {
  executionId: string;
  target: ExecutionTarget;
  afterSeq?: number;
  limit?: number;
}): Promise<ApiEnvelope<ExecutionTargetResolution>> {
  return requestApi(
    {
      url: publicExecutionURL(
        data.executionId,
        `targets/${encodeURIComponent(data.target.kind)}/${encodeURIComponent(
          data.target.id
        )}`
      ),
      method: "get",
      ...(data.target.kind === "trace"
        ? {
            params: { after_seq: data.afterSeq ?? 0, limit: data.limit ?? 100 },
          }
        : {}),
      suppressErrorToast: true,
    },
    (value) => required(decodeExecutionTargetResolution(value))
  );
}

export function openExecutionEventStreamById(data: {
  executionId: string;
  afterSeq: number;
  afterRevision?: number;
  afterOffset?: number;
  signal: AbortSignal;
}): Promise<Response> {
  const token = getToken();
  return fetch(
    `${publicExecutionURL(data.executionId, "events/stream")}` +
      `?after_seq=${encodeURIComponent(String(data.afterSeq))}` +
      `&after_revision=${encodeURIComponent(String(data.afterRevision ?? 0))}` +
      `&after_offset=${encodeURIComponent(String(data.afterOffset ?? 0))}`,
    {
      method: "GET",
      signal: data.signal,
      headers: {
        Accept: "text/event-stream",
        "Accept-Language": i18n.global.locale.value,
        platform: "bcemis",
        ...(token ? { Authorization: `Bearer ${token}`, satoken: token } : {}),
        ...(data.afterSeq > 0
          ? { "Last-Event-ID": String(data.afterSeq) }
          : {}),
      },
    }
  );
}

// The two control endpoints return a raw HTTP 202 operation receipt.
async function postExecutionOperation(
  executionId: string,
  operation: "actions" | "cancel",
  data: Record<string, unknown>
): Promise<Record<string, unknown>> {
  const receipt = await request<unknown>({
    url: publicExecutionURL(executionId, operation),
    method: "post",
    data,
    suppressErrorToast: true,
  });
  if (
    !isRecord(receipt) ||
    receipt.schema_version !== 2 ||
    receipt.execution_id !== executionId ||
    (operation === "cancel"
      ? receipt.request_id !== data.request_id
      : receipt.operation_id !== data.action_id) ||
    typeof receipt.status !== "string" ||
    !receipt.status.trim() ||
    typeof receipt.supervisor_revision !== "number" ||
    !Number.isSafeInteger(receipt.supervisor_revision) ||
    receipt.supervisor_revision < 0 ||
    (receipt.cancellation_outcome !== undefined &&
      typeof receipt.cancellation_outcome !== "string")
  ) {
    throw new TypeError("Invalid execution operation receipt");
  }
  return receipt;
}

export function postExecutionAction(data: {
  executionId: string;
  actionId: string;
  expectedRevision: number;
  surfaceId: string;
  widget: string;
  payload: Readonly<Record<string, unknown>>;
}): Promise<Record<string, unknown>> {
  return postExecutionOperation(data.executionId, "actions", {
    action_id: data.actionId,
    expected_revision: data.expectedRevision,
    surface_id: data.surfaceId,
    widget: data.widget,
    payload: data.payload,
  });
}

export function cancelExecution(data: {
  executionId: string;
  requestId: string;
  expectedRevision: number;
  reason?: string;
}): Promise<Record<string, unknown>> {
  return postExecutionOperation(data.executionId, "cancel", {
    request_id: data.requestId,
    expected_revision: data.expectedRevision,
    reason: data.reason ?? "user_requested",
  });
}
