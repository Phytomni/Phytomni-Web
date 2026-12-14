import type {
  AgentTaskLifecycle,
  ApiEnvelope,
  AsyncTaskListResponse,
  AsyncTaskRecord,
} from "@/api/types";
import {
  cancelExecution,
  getExecutionProjectionById,
} from "@/api/execution-events";
import { createClientTurnId } from "@/views/chat/utils/client-turn-id";
import {
  decodeAgentTaskLifecycle,
  decodeAsyncTaskListResponse,
  isTaskExecutionId,
  requestAbortableApi,
  requestApi,
} from "@/api/types";

export interface TaskListQuery {
  current?: number;
  size?: number;
}

export function normalizePositiveTaskRowId(value: string | number): string {
  const text = typeof value === "number" ? String(value) : value;
  if (!/^[0-9]+$/u.test(text)) throw new TypeError("Invalid task row ID");
  const id = Number(text);
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new TypeError("Invalid task row ID");
  }
  return text;
}

// Task list
export const getTaskList = (
  params?: TaskListQuery
): Promise<ApiEnvelope<AsyncTaskListResponse>> =>
  requestApi(
    {
      url: "/api/v1/async-tasks",
      method: "get",
      params,
    },
    decodeAsyncTaskListResponse
  );

export const getTaskLifecycle = (
  id: string | number,
  requestId?: string
): Promise<ApiEnvelope<AgentTaskLifecycle>> => {
  const rowId = normalizePositiveTaskRowId(id);
  return requestAbortableApi(
    {
      url: `/api/v1/async-tasks/${rowId}/lifecycle`,
      method: "get",
      requestId,
      suppressErrorToast: true,
    },
    decodeAgentTaskLifecycle
  );
};

export const cancelTask = async (row: AsyncTaskRecord) => {
  normalizePositiveTaskRowId(row.id ?? "");
  const executionId = row.execution_id;
  if (!isTaskExecutionId(executionId)) {
    throw new TypeError("Invalid task execution ID");
  }
  const { code, data } = await getExecutionProjectionById({ executionId });
  if (
    code !== 200 ||
    data?.schemaVersion !== 2 ||
    data.executionId !== executionId ||
    data.operationRevision === undefined ||
    data.terminal ||
    [
      "succeeded",
      "partial",
      "failed",
      "cancelled",
      "timed_out",
      "skipped",
      "cancellation_requested",
    ].includes(data.status)
  ) {
    throw new Error("Execution cannot be cancelled");
  }
  return cancelExecution({
    executionId,
    requestId: `cancel-${createClientTurnId()}`,
    expectedRevision: data.operationRevision,
    reason: "user_requested",
  });
};
