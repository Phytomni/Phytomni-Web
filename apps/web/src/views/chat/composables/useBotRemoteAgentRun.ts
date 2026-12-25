import { ref, watch, type Ref } from "vue";
import { ElMessage } from "element-plus";
import { runAgentProductAbortable } from "@/api/chat";
import { isSuccessfulDataEnvelope } from "@/api/contracts";
import {
  cancelExecution,
  normalizeDeliveryControlsPayload,
  type DeliveryControlsPayload,
} from "@/api/execution-events";
import type { GenomeDeliveryView } from "@/utils/genome-delivery";
import i18n from "@/locales";
import { abortRequest } from "@/utils/request";
import {
  decodeAgentResultDelivery,
  type AgentResultDelivery,
  type AssetAttachmentRef,
  type ConversationArtifactLink,
} from "@/api/types";
import type { TransferSnapshot } from "@/utils/transfer-progress";
import {
  REMOTE_AGENT_PRODUCT_REGISTRY,
  type RemoteAgentTool,
} from "@/constants/agents";
import type {
  BotCapability,
  BotResearchInputCapability,
} from "./useBotCapabilities";
import { useBotCapabilities } from "./useBotCapabilities";
import type { RemoteAgentLifecycleRun } from "./useRemoteAgentLifecycle";
import { parseBotProjection, type BotRunProjection } from "../botProjection";
import {
  cloneBotInterop,
  initBotLifecycleState,
  reduceBotFailure,
  reduceBotProjection,
  type BotLifecycleStatus,
  type BotLifecycleState,
} from "../streaming/botLifecycleReducer";
import { isSafeAssetId } from "../utils/asset-attachments";
import {
  clientTurnDraftFingerprint,
  createClientTurnId,
} from "../utils/client-turn-id";

export type RemoteAgentRunPhase =
  | "idle"
  | "submitting"
  | "running"
  | "input_required"
  | "succeeded"
  | "failed"
  | "timed_out"
  | "cancelled";

export type RemoteAgentResolver = {
  geneId?: string;
  gene_id?: string;
  toId?: string;
  to_id?: string;
  speciesCode?: string;
  species_code?: string;
};

export type RemoteAgentSubmitInput = {
  query: string;
  attachments?: readonly AssetAttachmentRef[];
  resolver?: RemoteAgentResolver;
  interopMode?: "off" | "auto" | "required";
  interopTargets?: string[];
  deliveryControls?: DeliveryControlsPayload;
};

export interface RemoteAgentChatState {
  isSending?: boolean;
  /** Upload progress is owned by the resumable queue, not this runner. */
  uploadTransfer?: TransferSnapshot | null;
  activeRequestId?: string;
  generationStopped?: boolean;
  botProjection?: BotRunProjection;
  botLifecycle?: BotLifecycleState;
  artifactLinks?: ConversationArtifactLink[];
  dialogueId?: string;
  messageId?: string;
  executionId?: string;
}

type RefLike<T> = { readonly value: T };

export type RemoteAgentCapabilitySource =
  | {
      byTool:
        | RefLike<Record<string, Partial<BotCapability> | undefined>>
        | Record<string, Partial<BotCapability> | undefined>;
      researchInput?:
        RefLike<BotResearchInputCapability> | BotResearchInputCapability;
      load?: (force?: boolean) => Promise<unknown>;
    }
  | RefLike<unknown>
  | Record<string, Partial<BotCapability> | undefined>;

export type BotRemoteAgentRunErrorCode =
  | "unknown_agent"
  | "capability_disabled"
  | "attachments_disabled"
  | "artifacts_disabled"
  | "resolver_disabled"
  | "invalid_dialogue"
  | "invalid_query"
  | "run_in_progress";

export class BotRemoteAgentRunError extends Error {
  readonly code: BotRemoteAgentRunErrorCode;

  constructor(code: BotRemoteAgentRunErrorCode, message: string) {
    super(message);
    this.name = "BotRemoteAgentRunError";
    this.code = code;
  }
}

export interface BotRemoteAgentRunState extends BotLifecycleState {
  phase: RemoteAgentRunPhase;
  requestId: string | null;
  /** Upload progress is owned by the resumable queue, not this runner. */
  uploadTransfer: TransferSnapshot | null;
  projection: BotRunProjection | null;
  artifactLinks: ConversationArtifactLink[];
  dialogueId: string | null;
  messageId: string | null;
  executionId: string | null;
  error:
    BotRemoteAgentRunErrorCode | "request_failed" | "projection_invalid" | null;
}

export type UseBotRemoteAgentRunOptions = {
  tool: RemoteAgentTool;
  dialogueId: string;
  getChatState?: (dialogueId: string) => RemoteAgentChatState;
  capabilities?: RemoteAgentCapabilitySource;
};

export type RemoteAgentRunIdentity = {
  dialogueId: string | null;
  messageId: string | null;
  executionId: string | null;
  artifactLinks?: readonly ConversationArtifactLink[];
};

let requestSequence = 0;
const localChatStates = new Map<string, RemoteAgentChatState>();
const SAFE_DIALOGUE_ID_PATTERN = /^[A-Za-z0-9_-]{1,128}$/u;
const LEGACY_REMOTE_AGENT_ATTACHMENT_LIMIT = 10;
const HARD_REMOTE_AGENT_ATTACHMENT_LIMIT = 256;
const RESEARCH_INPUT_PROTOCOL = "research_input_resolution_v1";

type RemoteRequestToken = {
  id: string;
  cancelled: boolean;
};

function localStateFor(dialogueId: string): RemoteAgentChatState {
  const existing = localChatStates.get(dialogueId);
  if (existing) return existing;
  const created: RemoteAgentChatState = {
    isSending: false,
    uploadTransfer: null,
    activeRequestId: "",
    generationStopped: false,
  };
  localChatStates.set(dialogueId, created);
  return created;
}

function isRefLike(value: unknown): value is RefLike<unknown> {
  return typeof value === "object" && value !== null && "value" in value;
}

function capabilityFor(
  source: RemoteAgentCapabilitySource,
  tool: RemoteAgentTool
): Partial<BotCapability> | undefined {
  const unwrappedSource = isRefLike(source) ? source.value : source;
  const raw =
    unwrappedSource &&
    typeof unwrappedSource === "object" &&
    "byTool" in unwrappedSource
      ? (unwrappedSource as { byTool: unknown }).byTool
      : unwrappedSource &&
          typeof unwrappedSource === "object" &&
          "capabilities" in unwrappedSource
        ? (unwrappedSource as { capabilities: unknown }).capabilities
        : unwrappedSource;
  const byTool = isRefLike(raw) ? raw.value : raw;
  if (Array.isArray(byTool)) {
    return byTool.find(
      (candidate) =>
        candidate &&
        typeof candidate === "object" &&
        (candidate as { tool?: unknown }).tool === tool
    ) as Partial<BotCapability> | undefined;
  }
  if (byTool && typeof byTool === "object") {
    return (byTool as Record<string, Partial<BotCapability> | undefined>)[tool];
  }
  return undefined;
}

function researchAttachmentLimit(
  source: RemoteAgentCapabilitySource
): number | null {
  const unwrappedSource = isRefLike(source) ? source.value : source;
  if (
    !unwrappedSource ||
    typeof unwrappedSource !== "object" ||
    !("researchInput" in unwrappedSource)
  ) {
    return null;
  }
  const raw = (unwrappedSource as { researchInput: unknown }).researchInput;
  const capability = isRefLike(raw) ? raw.value : raw;
  if (
    !capability ||
    typeof capability !== "object" ||
    Array.isArray(capability)
  ) {
    return null;
  }
  const descriptor = capability as Partial<BotResearchInputCapability>;
  const limit = descriptor.max_attachments_per_request;
  if (
    descriptor.enabled !== true ||
    descriptor.protocol !== RESEARCH_INPUT_PROTOCOL ||
    typeof limit !== "number" ||
    !Number.isSafeInteger(limit) ||
    limit < 1 ||
    limit > HARD_REMOTE_AGENT_ATTACHMENT_LIMIT
  ) {
    return null;
  }
  return limit;
}

function initialState(owned: RemoteAgentChatState): BotRemoteAgentRunState {
  const cached = owned.botLifecycle
    ? {
        ...owned.botLifecycle,
        degradedInterop: owned.botLifecycle.degradedInterop === true,
        interop: cloneBotInterop(owned.botLifecycle.interop),
      }
    : initBotLifecycleState();
  const projection = safeProjectionCopy(owned.botProjection);
  const lifecycle = projection
    ? reduceBotProjection(cached, projection)
    : cached;
  const delivery = safeDeliveryCopy(lifecycle.delivery);
  return {
    ...lifecycle,
    ...(delivery ? { delivery } : {}),
    phase: initialPhase(lifecycle.status, projection, owned.executionId),
    requestId: owned.activeRequestId?.trim() || null,
    uploadTransfer: owned.uploadTransfer ?? null,
    projection,
    artifactLinks: cloneArtifactLinks(owned.artifactLinks),
    dialogueId: owned.dialogueId ?? null,
    messageId: owned.messageId ?? null,
    executionId: owned.executionId ?? null,
    error: null,
  };
}

function safeDeliveryCopy(
  delivery: AgentResultDelivery | undefined
): AgentResultDelivery | undefined {
  if (!delivery) return undefined;
  try {
    return decodeAgentResultDelivery(delivery);
  } catch {
    return undefined;
  }
}

function cloneArtifactLinks(
  links: readonly ConversationArtifactLink[] | undefined
): ConversationArtifactLink[] {
  if (!Array.isArray(links)) return [];
  const kinds = new Set(["file", "report", "table", "image", "archive"]);
  const seen = new Set<string>();
  const cloned: ConversationArtifactLink[] = [];
  for (const link of links) {
    if (
      !link ||
      typeof link.id !== "string" ||
      typeof link.name !== "string" ||
      !kinds.has(link.kind) ||
      !/^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/u.test(link.id) ||
      link.name.length === 0 ||
      seen.has(link.id) ||
      cloned.length >= 50
    ) {
      continue;
    }
    seen.add(link.id);
    cloned.push({ ...link });
  }
  return cloned;
}

function phaseFor(status: BotRunProjection["status"]): RemoteAgentRunPhase {
  switch (status) {
    case "INPUT_REQUIRED":
      return "input_required";
    case "SUCCEEDED":
      return "succeeded";
    case "FAILED":
      return "failed";
    case "TIMED_OUT":
      return "timed_out";
    case "CANCELLED":
      return "cancelled";
    case "PENDING":
    case "QUEUED":
    case "RUNNING":
    default:
      return "running";
  }
}

function committedPhase(
  status: BotLifecycleStatus,
  currentPhase?: RemoteAgentRunPhase
): RemoteAgentRunPhase | null {
  if (currentPhase === "cancelled") return "cancelled";
  switch (status) {
    case "SUCCEEDED":
      return "succeeded";
    case "FAILED":
      return "failed";
    case "TIMED_OUT":
      return "timed_out";
    case "CANCELLED":
      return "cancelled";
    default:
      return null;
  }
}

function initialPhase(
  status: BotLifecycleStatus,
  projection: BotRunProjection | null,
  executionId?: string
): RemoteAgentRunPhase {
  return (
    committedPhase(status) ??
    (projection
      ? phaseFor(projection.status)
      : executionId
        ? "running"
        : "idle")
  );
}

function requestIdFor(dialogueId: string): string {
  requestSequence += 1;
  const safeDialogueId = dialogueId
    .replace(/[^A-Za-z0-9_-]/gu, "_")
    .slice(0, 64);
  return `remote-agent-${
    safeDialogueId || "dialogue"
  }-${Date.now()}-${requestSequence}`;
}

function normalizeDialogueId(dialogueId: string): string {
  const normalized = dialogueId.trim();
  if (!SAFE_DIALOGUE_ID_PATTERN.test(normalized)) {
    throw new BotRemoteAgentRunError(
      "invalid_dialogue",
      "Remote agent dialogue identity is invalid"
    );
  }
  return normalized;
}

function appendOptional(formData: FormData, key: string, value: unknown): void {
  if (typeof value === "string" && value.trim() !== "") {
    formData.append(key, value.trim());
  }
}

function buildFormData(
  input: RemoteAgentSubmitInput,
  dialogueId: string,
  tool: RemoteAgentTool,
  clientTurnId: string
): FormData {
  const formData = new FormData();
  formData.append("id", dialogueId);
  formData.append("query", input.query);
  formData.append("attachments", JSON.stringify(input.attachments ?? []));
  formData.append("client_turn_id", clientTurnId);

  const resolver = input.resolver;
  if (resolver && tool !== "InSilicoResearchAgent") {
    appendOptional(formData, "gene_id", resolver.geneId ?? resolver.gene_id);
    appendOptional(formData, "to_id", resolver.toId ?? resolver.to_id);
    appendOptional(
      formData,
      "species_code",
      resolver.speciesCode ?? resolver.species_code
    );
  }

  appendOptional(formData, "interop_mode", input.interopMode);
  if (input.interopTargets && input.interopTargets.length > 0) {
    formData.append("interop_targets", JSON.stringify(input.interopTargets));
  }
  const deliveryControls = normalizeDeliveryControlsPayload(
    input.deliveryControls
  );
  if (deliveryControls) {
    formData.append("delivery_controls", JSON.stringify(deliveryControls));
  }
  return formData;
}

function responsePayload(response: unknown): unknown {
  if (isSuccessfulDataEnvelope(response)) return response.data;
  return response;
}

function safeProjectionCopy(
  projection: BotRunProjection | null | undefined
): BotRunProjection | null {
  if (!projection) return null;
  try {
    // Re-run the boundary parser before a projection enters message-owned
    // state. This strips unknown/private fields even when hydrate is called by
    // a history consumer rather than by the axios response path.
    return parseBotProjection(projection);
  } catch {
    return null;
  }
}

function safeIdentity(value: unknown, pattern: RegExp): string | null {
  const normalized =
    typeof value === "number" && Number.isSafeInteger(value)
      ? String(value)
      : typeof value === "string"
        ? value.trim()
        : "";
  return normalized && pattern.test(normalized) ? normalized : null;
}

function responseIdentity(response: unknown): RemoteAgentRunIdentity {
  const payload = responsePayload(response);
  if (!payload || typeof payload !== "object" || Array.isArray(payload)) {
    return { dialogueId: null, messageId: null, executionId: null };
  }
  const record = payload as Record<string, unknown>;
  return {
    dialogueId: safeIdentity(record.dialogue_id, SAFE_DIALOGUE_ID_PATTERN),
    messageId: safeIdentity(record.id, /^[1-9]\d{0,18}$/u),
    executionId: safeIdentity(
      record.execution_id,
      /^turn-[A-Za-z0-9_-]{1,128}$/u
    ),
  };
}

function isCanceledRequest(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const candidate = error as { code?: unknown; name?: unknown };
  return (
    candidate.code === "ERR_CANCELED" || candidate.name === "CanceledError"
  );
}

function normalizeAttachments(
  attachments: readonly AssetAttachmentRef[] | undefined,
  maxAttachments: number
): AssetAttachmentRef[] {
  if (attachments === undefined) return [];
  if (!Array.isArray(attachments) || attachments.length > maxAttachments) {
    throw new BotRemoteAgentRunError("invalid_query", "Invalid attachment");
  }
  const seen = new Set<string>();
  const normalized: AssetAttachmentRef[] = [];
  for (const attachment of attachments) {
    if (
      !attachment ||
      typeof attachment !== "object" ||
      Array.isArray(attachment) ||
      Object.keys(attachment).some((key) => key !== "asset_id") ||
      !isSafeAssetId(attachment.asset_id) ||
      seen.has(attachment.asset_id)
    ) {
      throw new BotRemoteAgentRunError("invalid_query", "Invalid attachment");
    }
    seen.add(attachment.asset_id);
    normalized.push({ asset_id: attachment.asset_id });
  }
  return normalized;
}

function capabilityLoader(
  source: RemoteAgentCapabilitySource
): ((force?: boolean) => Promise<unknown>) | undefined {
  const unwrappedSource = isRefLike(source) ? source.value : source;
  if (
    unwrappedSource &&
    typeof unwrappedSource === "object" &&
    "load" in unwrappedSource &&
    typeof (unwrappedSource as { load?: unknown }).load === "function"
  ) {
    return (unwrappedSource as { load: (force?: boolean) => Promise<unknown> })
      .load;
  }
  return undefined;
}

function cancelTrackedExecution(
  run: RemoteAgentLifecycleRun,
  owned: RemoteAgentChatState,
  pending: Set<string>
): boolean {
  const { executionId, dialogueId, messageId } = run.state.value;
  const currentExecution = () => {
    const live = run.executionRun?.value;
    return live?.schemaVersion === 2 &&
      !live.terminal &&
      live.executionId === executionId &&
      owned.executionId === executionId &&
      owned.dialogueId === dialogueId &&
      owned.messageId === messageId
      ? live
      : null;
  };
  const execution = currentExecution();
  if (!execution || pending.has(execution.executionId)) return false;
  pending.add(execution.executionId);
  void cancelExecution({
    executionId: execution.executionId,
    requestId: `cancel-${createClientTurnId()}`,
    expectedRevision: execution.operationRevision,
    reason: "user_requested",
  })
    .then((receipt) => {
      // A confirmed pre-dispatch cancellation has no Bot terminal event.
      if (
        receipt.status === "cancelled" &&
        receipt.cancellation_outcome === "confirmed" &&
        currentExecution()
      ) {
        run.state.value = {
          ...run.state.value,
          phase: "cancelled",
          status: "CANCELLED",
        };
      }
    })
    .catch(() => {
      if (currentExecution()) {
        ElMessage.error(i18n.global.t("chat.execution.cancelFailed"));
      }
    })
    .finally(() => {
      pending.delete(execution.executionId);
    });
  return true;
}

export function useBotRemoteAgentRun(options: UseBotRemoteAgentRunOptions): {
  state: Ref<BotRemoteAgentRunState>;
  submit: (input: RemoteAgentSubmitInput) => Promise<BotRunProjection | null>;
  hydrate: (
    projection: BotRunProjection,
    identity?: Partial<RemoteAgentRunIdentity>
  ) => void;
  setDeliveryView: (deliveryView: GenomeDeliveryView) => void;
  cancel: () => boolean;
  abortTransport: () => boolean;
  reset: () => void;
} {
  const { tool, dialogueId } = options;
  const getChatState = options.getChatState ?? localStateFor;
  const capabilities =
    options.capabilities ??
    (useBotCapabilities(dialogueId) as RemoteAgentCapabilitySource);
  const owned = getChatState(dialogueId);
  const state = ref<BotRemoteAgentRunState>(initialState(owned));
  const pendingCancels = new Set<string>();
  let activeToken: RemoteRequestToken | null = null;
  let capabilityLoadPromise: Promise<void> | null = null;
  let pendingTurn: { id: string; fingerprint: string } | null = null;

  const clearPendingTurn = (
    clientTurnId: string,
    fingerprint: string
  ): void => {
    if (
      pendingTurn?.id === clientTurnId &&
      pendingTurn.fingerprint === fingerprint
    ) {
      pendingTurn = null;
    }
  };

  const syncOwnedState = () => {
    if (state.value.phase === "idle") return;
    const delivery = safeDeliveryCopy(state.value.delivery);
    owned.botProjection =
      safeProjectionCopy(state.value.projection) ?? undefined;
    owned.botLifecycle = {
      runId: state.value.runId,
      status: state.value.status,
      reportRevision: state.value.reportRevision,
      report: state.value.report ? { ...state.value.report } : undefined,
      reportWarningCodes: state.value.reportWarningCodes
        ? [...state.value.reportWarningCodes]
        : undefined,
      reportStage: state.value.reportStage,
      reportUpdatedAt: state.value.reportUpdatedAt,
      progress: state.value.progress ? { ...state.value.progress } : undefined,
      trackingDegraded: state.value.trackingDegraded,
      visibleReport: state.value.visibleReport,
      intermediateReport: state.value.intermediateReport,
      finalReport: state.value.finalReport,
      degraded: state.value.degraded,
      degradedInterop: state.value.degradedInterop === true,
      interop: state.value.interop ? { ...state.value.interop } : null,
      failures: [...state.value.failures],
      artifacts: state.value.artifacts.map((artifact) => ({
        outputDir: artifact.outputDir,
        paths: [...artifact.paths],
      })),
      ...(delivery ? { delivery } : {}),
    };
    owned.artifactLinks = cloneArtifactLinks(state.value.artifactLinks);
    owned.dialogueId = state.value.dialogueId ?? undefined;
    owned.messageId = state.value.messageId ?? undefined;
    owned.executionId = state.value.executionId ?? undefined;
  };

  // Execution settlement can change the phase without a Bot projection.
  watch(state, syncOwnedState, { flush: "sync" });

  const hydrate = (
    projection: BotRunProjection,
    identity: Partial<RemoteAgentRunIdentity> = {}
  ): void => {
    const safeProjection = parseBotProjection(projection);
    const previousTerminalPhase = committedPhase(
      state.value.status,
      state.value.phase
    );
    const lifecycle = reduceBotProjection(state.value, safeProjection);
    const dialogueId =
      identity.dialogueId === undefined
        ? state.value.dialogueId
        : safeIdentity(identity.dialogueId, SAFE_DIALOGUE_ID_PATTERN);
    const messageId =
      identity.messageId === undefined
        ? state.value.messageId
        : safeIdentity(identity.messageId, /^[1-9]\d{0,18}$/u);
    const executionId =
      identity.executionId === undefined
        ? state.value.executionId
        : safeIdentity(identity.executionId, /^turn-[A-Za-z0-9_-]{1,128}$/u);
    state.value = {
      ...state.value,
      ...lifecycle,
      phase: previousTerminalPhase ?? phaseFor(safeProjection.status),
      requestId: null,
      uploadTransfer: null,
      projection: safeProjection,
      artifactLinks:
        identity.artifactLinks === undefined
          ? cloneArtifactLinks(state.value.artifactLinks)
          : cloneArtifactLinks(identity.artifactLinks),
      dialogueId,
      messageId,
      executionId,
      error: null,
    };
  };

  const syncCancelledOwner = () => {
    const cancelledProjection = state.value.projection
      ? {
          ...state.value.projection,
          status: "CANCELLED" as const,
        }
      : null;
    const failedLifecycle = reduceBotFailure(state.value, {
      code: "cancelled",
    });
    state.value = {
      ...state.value,
      ...failedLifecycle,
      phase: "cancelled",
      requestId: null,
      uploadTransfer: null,
      projection: cancelledProjection,
      error: null,
    };
    owned.activeRequestId = "";
    owned.isSending = false;
    owned.uploadTransfer = null;
  };

  const ensureCapabilitiesLoaded = async (): Promise<void> => {
    const load = capabilityLoader(capabilities);
    if (!load) return;
    if (!capabilityLoadPromise) {
      capabilityLoadPromise = Promise.resolve(load(false)).then(
        () => undefined
      );
    }
    await capabilityLoadPromise;
  };

  const submit = async (
    input: RemoteAgentSubmitInput
  ): Promise<BotRunProjection | null> => {
    if (
      !Object.prototype.hasOwnProperty.call(REMOTE_AGENT_PRODUCT_REGISTRY, tool)
    ) {
      throw new BotRemoteAgentRunError("unknown_agent", "Unknown remote agent");
    }

    const normalizedDialogueId = normalizeDialogueId(dialogueId);
    try {
      await ensureCapabilitiesLoaded();
    } catch {
      throw new BotRemoteAgentRunError(
        "capability_disabled",
        "Remote agent capability is unavailable"
      );
    }

    const capability = capabilityFor(capabilities, tool);
    if (
      !capability ||
      capability.enabled !== true ||
      capability.execution !== "agent_run"
    ) {
      throw new BotRemoteAgentRunError(
        "capability_disabled",
        "Remote agent capability is disabled"
      );
    }

    if (capability.artifacts !== true) {
      throw new BotRemoteAgentRunError(
        "artifacts_disabled",
        "Remote agent artifacts are disabled"
      );
    }

    const maxAttachments =
      tool === "InSilicoResearchAgent"
        ? researchAttachmentLimit(capabilities)
        : LEGACY_REMOTE_AGENT_ATTACHMENT_LIMIT;
    if (maxAttachments === null) {
      throw new BotRemoteAgentRunError(
        "capability_disabled",
        "Research input capability is unavailable"
      );
    }
    const attachments = normalizeAttachments(input.attachments, maxAttachments);
    if (attachments.length > 0 && capability.attachments !== true) {
      throw new BotRemoteAgentRunError(
        "attachments_disabled",
        "Remote agent attachments are disabled"
      );
    }

    const resolver = input.resolver;
    const hasResolverValues =
      tool !== "InSilicoResearchAgent" &&
      !!resolver &&
      [
        resolver.geneId ?? resolver.gene_id,
        resolver.toId ?? resolver.to_id,
        resolver.speciesCode ?? resolver.species_code,
      ].some((value) => typeof value === "string" && value.trim() !== "");
    if (hasResolverValues && capability.resolver !== true) {
      throw new BotRemoteAgentRunError(
        "resolver_disabled",
        "Remote agent resolver is disabled"
      );
    }

    if (typeof input.query !== "string" || input.query.trim() === "") {
      throw new BotRemoteAgentRunError("invalid_query", "A query is required");
    }
    if (owned.activeRequestId) {
      throw new BotRemoteAgentRunError(
        "run_in_progress",
        "A remote run is already active"
      );
    }

    const normalizedDeliveryControls = normalizeDeliveryControlsPayload(
      input.deliveryControls
    );
    const turnFingerprint = `${clientTurnDraftFingerprint({
      parentRowId: 0,
      operation: "append",
      mode: "instant",
      selectedAgent: tool,
      query: input.query,
      attachments: attachments.map(({ asset_id }) => asset_id),
      interopMode: input.interopMode,
      interopTargets: input.interopTargets,
    })}|${resolver?.geneId ?? resolver?.gene_id ?? ""}|${
      resolver?.toId ?? resolver?.to_id ?? ""
    }|${resolver?.speciesCode ?? resolver?.species_code ?? ""}${
      normalizedDeliveryControls
        ? `|${JSON.stringify(normalizedDeliveryControls)}`
        : ""
    }`;
    const clientTurnId =
      pendingTurn?.fingerprint === turnFingerprint
        ? pendingTurn.id
        : createClientTurnId();
    pendingTurn = { id: clientTurnId, fingerprint: turnFingerprint };
    const formData = buildFormData(
      { ...input, attachments },
      normalizedDialogueId,
      tool,
      clientTurnId
    );
    const requestId = requestIdFor(normalizedDialogueId);
    const token: RemoteRequestToken = { id: requestId, cancelled: false };
    activeToken = token;
    const freshLifecycle = initBotLifecycleState();
    owned.activeRequestId = requestId;
    owned.isSending = true;
    owned.generationStopped = false;
    state.value = {
      ...freshLifecycle,
      phase: "submitting",
      requestId,
      uploadTransfer: null,
      projection: null,
      artifactLinks: [],
      dialogueId: null,
      messageId: null,
      executionId: null,
      error: null,
    };

    try {
      const response = await runAgentProductAbortable(
        tool,
        formData,
        requestId
      );

      if (activeToken !== token || token.cancelled) return null;

      if (!isSuccessfulDataEnvelope(response)) {
        throw new Error("invalid response envelope");
      }
      const identity = responseIdentity(response);
      if (identity.executionId && identity.executionId !== clientTurnId) {
        throw new Error("execution identity mismatch");
      }
      // A retried V2 admission echoes the current turn status, not the answer.
      const admitted = response.data?.schema_version === 2;
      if (
        admitted &&
        (response.data.tool_name !== tool ||
          response.data.execution_id !== clientTurnId ||
          !response.data.status?.trim() ||
          !identity.dialogueId ||
          !identity.messageId ||
          !Number.isSafeInteger(Number(identity.messageId)))
      ) {
        throw new Error("invalid execution admission");
      }
      const projection = admitted ? null : parseBotProjection(response.data);
      state.value = {
        ...state.value,
        ...(projection
          ? reduceBotProjection(state.value, projection)
          : freshLifecycle),
        phase: projection ? phaseFor(projection.status) : "running",
        requestId,
        projection,
        dialogueId: identity.dialogueId,
        messageId: identity.messageId,
        executionId: identity.executionId ?? clientTurnId,
        error: null,
      };
      clearPendingTurn(clientTurnId, turnFingerprint);
      return projection;
    } catch (error) {
      if (
        activeToken !== token ||
        token.cancelled ||
        isCanceledRequest(error)
      ) {
        return null;
      }

      state.value = {
        ...state.value,
        ...reduceBotFailure(state.value, error),
        phase: "failed",
        error:
          error instanceof TypeError &&
          error.message.startsWith("Invalid Bot projection")
            ? "projection_invalid"
            : "request_failed",
      };
      throw error;
    } finally {
      const ownsRequest = activeToken === token;
      if (ownsRequest && owned.activeRequestId === requestId) {
        owned.activeRequestId = "";
        owned.isSending = false;
        owned.uploadTransfer = null;
      }
      if (ownsRequest && state.value.requestId === requestId) {
        state.value = { ...state.value, requestId: null, uploadTransfer: null };
      }
      if (ownsRequest) activeToken = null;
    }
  };

  const abortTransport = (): boolean => {
    const token = activeToken;
    if (!token || token.cancelled) {
      return false;
    }
    token.cancelled = true;
    return abortRequest(token.id);
  };

  const cancel = (): boolean => {
    if (state.value.executionId) {
      return cancelTrackedExecution(run, owned, pendingCancels);
    }
    const token = activeToken;
    if (!token || token.cancelled || owned.activeRequestId !== token.id) {
      return false;
    }
    owned.generationStopped = true;
    syncCancelledOwner();
    token.cancelled = true;
    abortRequest(token.id);
    return true;
  };

  const reset = (): void => {
    pendingTurn = null;
    const token = activeToken;
    if (token) {
      token.cancelled = true;
      abortRequest(token.id);
      activeToken = null;
    }
    owned.activeRequestId = "";
    owned.isSending = false;
    owned.uploadTransfer = null;
    owned.generationStopped = false;
    owned.dialogueId = undefined;
    owned.messageId = undefined;
    owned.executionId = undefined;
    delete owned.botProjection;
    delete owned.botLifecycle;
    delete owned.artifactLinks;
    state.value = {
      ...initBotLifecycleState(),
      phase: "idle",
      requestId: null,
      uploadTransfer: null,
      projection: null,
      artifactLinks: [],
      dialogueId: null,
      messageId: null,
      executionId: null,
      error: null,
    };
  };

  const setDeliveryView = (deliveryView: GenomeDeliveryView): void => {
    if (owned.botLifecycle) {
      owned.botLifecycle = { ...owned.botLifecycle, deliveryView };
    }
    state.value = {
      ...state.value,
      deliveryView,
    };
  };

  const run = {
    state,
    submit,
    hydrate,
    setDeliveryView,
    cancel,
    abortTransport,
    reset,
  };
  return run;
}
