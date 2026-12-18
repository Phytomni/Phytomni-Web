import type { ChatMessage } from "../types";

export interface MessageActionCapabilities {
  canRefresh: boolean;
  canReact: boolean;
  generatedFormats: string[];
}

const GENERATED_DOWNLOAD_TOOLS = new Set([
  "ChatAgent",
  "KnowledgeAgent",
  "DataAgent",
  "ReviewAgent",
  "BriefGeneAgent",
  "DeepGenomeAgent",
]);

const ACTIVE_OR_WAITING_STATUSES = new Set([
  "ADMITTED",
  "QUEUED",
  "DISPATCHING",
  "SUBMITTED",
  "SUBMITTING",
  "ACKNOWLEDGED",
  "PREPARING",
  "RESOLVING_INPUTS",
  "PLANNING",
  "RUNNING",
  "WAITING",
  "RETRY_SCHEDULED",
  "CANCELLATION_REQUESTED",
  "FINALIZING",
  "PENDING",
  "INPUT_REQUIRED",
  "WAITING_INPUT",
]);

const TERMINAL_FAILURE_STATUSES = new Set(["FAILED", "TIMED_OUT", "CANCELLED"]);

function normalizeCapabilityStatus(status?: string | null): string {
  const normalized = status?.trim().toUpperCase() ?? "";
  if (normalized === "TIMEOUT") return "TIMED_OUT";
  if (normalized === "CANCELED") return "CANCELLED";
  return normalized;
}

function resolveCapabilityStatus(
  message: Pick<
    ChatMessage,
    "status" | "executionRun" | "botProjection" | "botLifecycle"
  >
): string {
  const terminalFromRun = normalizeCapabilityStatus(
    message.executionRun?.terminal?.status
  );
  if (terminalFromRun) return terminalFromRun;

  const projectionStatus = normalizeCapabilityStatus(
    message.botProjection?.status ?? message.botLifecycle?.status
  );
  if (projectionStatus) return projectionStatus;

  const runStatus = normalizeCapabilityStatus(message.executionRun?.status);
  if (runStatus) return runStatus;

  return normalizeCapabilityStatus(message.status);
}

export function generatedFormatsForTool(
  tool: string | null | undefined
): string[] {
  if (!tool || !GENERATED_DOWNLOAD_TOOLS.has(tool)) return [];
  return tool === "DataAgent"
    ? ["PDF", "Markdown", "Xlsx"]
    : ["PDF", "Markdown", "Word"];
}

export function messageActionCapabilities(
  message: Pick<
    ChatMessage,
    | "role"
    | "id"
    | "streaming"
    | "tool_name"
    | "status"
    | "streamTerminalFailure"
    | "executionRun"
    | "botProjection"
    | "botLifecycle"
  >
): MessageActionCapabilities {
  const serverBackedAssistant =
    message.role === "assistant" && !!message.id && !message.streaming;

  if (!serverBackedAssistant) {
    return {
      canRefresh: false,
      canReact: false,
      generatedFormats: [],
    };
  }

  const status = resolveCapabilityStatus(message);
  if (ACTIVE_OR_WAITING_STATUSES.has(status)) {
    return {
      canRefresh: false,
      canReact: false,
      generatedFormats: [],
    };
  }

  if (
    message.streamTerminalFailure !== undefined ||
    TERMINAL_FAILURE_STATUSES.has(status) ||
    status === "DEGRADED"
  ) {
    return {
      canRefresh: true,
      canReact: false,
      generatedFormats: [],
    };
  }

  const runDelivery = message.executionRun?.delivery;
  if (
    message.executionRun &&
    message.executionRun.terminal === null &&
    (runDelivery === "reconnecting" ||
      runDelivery === "gap" ||
      runDelivery === "stale" ||
      runDelivery === "degraded")
  ) {
    return {
      canRefresh: runDelivery === "stale" || runDelivery === "degraded",
      canReact: false,
      generatedFormats: [],
    };
  }

  return {
    canRefresh: true,
    canReact: true,
    generatedFormats: generatedFormatsForTool(message.tool_name),
  };
}
