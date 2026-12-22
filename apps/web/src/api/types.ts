import type { AxiosResponse } from "axios";

import request, {
  createAbortableRequest,
  type PhytomniRequestConfig,
} from "@/utils/request";
import {
  isRecord,
  optionalString,
  type Decoder,
  type GatewayErrorDetail,
} from "@/api/contracts";
import {
  parseBotProjection,
  type BotInteropPayload,
  type BotRunProjection,
} from "@/views/chat/botProjection";
import type { CitationDocument } from "@/views/chat/messageTypes";
import type { DeepGenomeReferenceMaterial } from "@/components/research/deep-genome-report";
import type { AuthorizedScientificResource } from "@/utils/scientific-markdown/types";
import {
  decodeCitationPresentation,
  decodeClaimEvidenceStrict,
  decodeJournalCitationReferences,
  type ClaimEvidenceItem,
} from "@/utils/citation-presentation";
import {
  decodeC3MessageClaimEvidenceRecord,
  decodeEvidenceRef,
  type C3MessageClaimEvidenceRecord,
  type EvidenceRef,
  type VerificationRequest,
} from "@/utils/claim-evidence-v2";
import { indexScientificResources } from "@/utils/scientific-markdown/resources";

export type ApiDetail = GatewayErrorDetail | string | null;

/** The JSON envelope emitted by the Go gateway and returned by the interceptor. */
export interface ApiEnvelope<T> {
  code: number;
  message?: string;
  msg?: string;
  data: T;
  detail?: ApiDetail;
  token?: string;
  locked?: boolean;
  request_id?: string | null;
}

export interface LoginRequest {
  email: string;
  password: string;
}

export interface LoginResponse {
  token: string;
  user_name: string;
  login_status: string;
  password_warning?: string;
  locked?: boolean;
}

export interface AuthCapabilitiesResponse {
  registration_enabled: boolean;
}

export interface BotUploadCapability {
  enabled: boolean;
  protocol: string;
  upload_origin: string;
  max_file_bytes: number;
  max_attachments: number;
}

export interface AssetAttachmentRef {
  asset_id: string;
}

export interface RegistrationRequest {
  email: string;
  password: string;
}

export interface ChangePasswordRequest {
  password: string;
  new_password: string;
}

export interface CreateUserRequest {
  email: string;
  password: string;
  code: string;
  phone?: string;
  organization?: string;
  position?: string;
  chat_limit?: number | null;
}

export interface ChangePermissionRequest {
  id: number | string;
  code: string;
  password?: string;
  phone?: string;
  organization?: string;
  position?: string;
  chat_limit?: number | null;
}

export interface UserSummary {
  id: number;
  email: string;
  code: string;
  description?: string;
  locked_until?: string | null;
  last_login_at?: string | null;
  phone?: string;
  organization?: string;
  position?: string;
  chat_limit?: number | null;
}

export interface UserListResponse {
  total: number;
  total_pages: number;
  user_list: UserSummary[];
}

export interface UserProfileResponse extends UserSummary {
  dialogue_count: number;
}

export interface UserToolResponse {
  permission: string;
  tool_list: string[];
  permission_list?: string[];
  expert_enabled?: boolean;
}

export interface QueryRequest {
  query: string;
  id?: number;
  tool?: string;
  attachments?: AssetAttachmentRef[];
  refresh_id?: number;
  mode?: "instant" | "expert";
  interop_mode?: "off" | "auto" | "required";
  interop_targets?: string[];
  verification?: VerificationRequest;
}

export interface ConversationContextNotice {
  context_rebuilt?: boolean;
  context_degraded?: boolean;
}

export type ConversationArtifactKind =
  "file" | "report" | "table" | "image" | "cif" | "archive";

export interface ConversationArtifactLink {
  id: string;
  name: string;
  kind: ConversationArtifactKind;
  media_type?: string;
}

export type ResultDeliveryErrorCode =
  | "artifact_listing_failed"
  | "artifact_manifest_invalid"
  | "no_user_deliverables"
  | "archive_inventory_limit_exceeded"
  | "archive_generation_failed"
  | "archive_publish_failed"
  | "archive_contract_invalid";

export interface AgentResultDelivery {
  schema_version: 1;
  required: true;
  status: "pending" | "ready" | "failed";
  revision: number;
  name: string | null;
  size_bytes: number | null;
  error_code: ResultDeliveryErrorCode | null;
  retryable: boolean;
}

export interface QueryData extends ConversationContextNotice {
  /** Backend QuestionAgentLog IDs are JSON numbers; legacy adapters may use strings. */
  id?: number | string;
  final_answer?: string;
  answer?: string;
  follow_up_questions?: string | string[];
  status?: string;
  tool_name?: string;
  upload_path?: string;
  download_path?: string;
  server_file_path?: string;
  image_paths?: string | string[];
  compute_resource?: string;
  reaction_type?: string;
  dialogue_id?: string;
  task_id?: string;
  bot_run_id?: string | null;
  tracking_degraded?: boolean;
  report_revision?: number;
  projection?: BotRunProjection;
  request_id?: string | null;
  degraded_interop?: boolean;
  interop?: BotInteropPayload | null;
  mode?: "instant" | "expert";
  query?: string;
  steps?: unknown[];
  /** The A2UI parser owns the nested surface contract. */
  a2ui?: unknown;
  artifacts?: ConversationArtifactLink[];
  attachments?: AssetAttachmentRef[];
  result_archive_v1?: boolean;
  delivery?: AgentResultDelivery;
  claim_evidence?: ClaimEvidenceItem[];
  claim_evidence_v2?: C3MessageClaimEvidenceRecord;
  claim_evidence_ref?: EvidenceRef;
  route_reason_code?: string;
  schema_version?: number;
  execution_id?: string;
  user_message_id?: string;
  assistant_message_id?: string;
  event_cursor?: number;
}

export interface ConversationSummary {
  id: number;
  dialogue_id: string;
  title_query: string;
  created_at: string;
  title?: string;
  query?: string;
  date?: string;
}

export type ChatHistoryRecord = QueryData & {
  id: string;
  title_query?: string;
  created_at?: string;
  f_dialogue_id?: string;
};

export interface ConversationTimelineItemV2 {
  message_id: string;
  conversation_id: string;
  message_index: number;
  execution_id: string;
  legacy_message_id?: number;
  source_message_id: string;
  parent_message_id?: string;
  type: string;
  role: string;
  visibility: "user" | "collapsed";
  source_event_id?: string;
  tool_call_id?: string;
  content_revision: number;
  content_offset: number;
  content_length: number;
  content_sha256?: string;
  content: string;
  references?: ReadonlyArray<Readonly<Record<string, unknown>>>;
  claim_evidence?: ClaimEvidenceItem[];
  status: string;
  occurred_at: string;
}

function decodeConversationCitationReferences(
  value: unknown
): ReadonlyArray<Readonly<Record<string, unknown>>> | undefined {
  const decoded = decodeJournalCitationReferences(value);
  if (!decoded.ok) invalid("conversation history v2");
  return decoded.value;
}

function decodeConversationClaimEvidence(
  value: unknown
): ClaimEvidenceItem[] | undefined {
  const decoded = decodeClaimEvidenceStrict(value);
  if (!decoded.ok) invalid("conversation history v2");
  return decoded.value;
}

export interface ConversationExecutionHistoryV2 {
  execution_id: string;
  user_message_id?: string;
  assistant_message_id?: string;
  status: string;
  event_cursor: number;
  projection_revision: number;
  content_revision: number;
  content_offset: number;
  tracking_health: string;
  stale: boolean;
  projection: Readonly<Record<string, unknown>> | null;
  events: ReadonlyArray<Readonly<Record<string, unknown>>>;
}

export interface ConversationHistoryV2 {
  schema_version: 2;
  conversation_id: string;
  messages: ConversationTimelineItemV2[];
  executions: ConversationExecutionHistoryV2[];
  claim_evidence_v2?: Record<string, C3MessageClaimEvidenceRecord>;
}

export interface FeedbackRequest {
  feedback_type: string;
  feedback_content: string;
}

export interface FeedbackResponse {
  user_id: number;
}

export interface GeneRecord {
  id: number;
  species_code: string;
  gene_id: string;
  file_name: string;
  content?: string;
  created_at?: string;
  updated_at?: string;
}

export interface DecodedQueryData extends QueryData {
  id: string;
  answer: string;
  tool_name: string;
}

export interface GeneDetail extends GeneRecord {
  content: string;
  references: CitationDocument[];
  resources: AuthorizedScientificResource[];
  reference_materials: DeepGenomeReferenceMaterial[];
  report_revision: string;
}

export interface GeneListResponse {
  total: number;
  total_pages: number;
  gene_list: GeneRecord[];
}

export interface AsyncTaskRecord {
  id?: number;
  execution_id?: string;
  dialogue_id?: string;
  f_dialogue_id?: string;
  query?: string;
  status?: string;
  upload_path?: string;
  updated_at?: string;
  download_path?: string;
  task_id?: string;
  compute_resource?: string;
  server_file_path?: string;
  tool_name?: string;
}

export interface AsyncTaskListResponse {
  total: number;
  total_pages: number;
  gene_list: AsyncTaskRecord[];
}

export type AgentRunPhase =
  | "PREPARING"
  | "RESOLVING_INPUTS"
  | "PLANNING"
  | "RUNNING"
  | "FINALIZING"
  | "SUCCEEDED"
  | "FAILED"
  | "TIMED_OUT"
  | "CANCELLED";

export type AgentReconciliation = "FRESH" | "CACHED" | "DEGRADED";

export interface AgentArtifactSummary {
  image_count: number;
  output_directory_count: number;
  has_report: boolean;
}

export interface AgentTaskChild {
  ordinal: number;
  phase: "PREPARING" | "RUNNING" | "SUCCEEDED" | "FAILED" | "CANCELLED";
  kind: string;
  error_code: string | null;
}

export interface AgentTaskLifecycle {
  id: number;
  phase: AgentRunPhase;
  terminal: boolean;
  child_task_count: number;
  child_work_accepted: boolean;
  report_revision: number;
  artifact_summary: AgentArtifactSummary;
  reconciliation: AgentReconciliation;
  tracking_degraded: boolean;
  delivery?: AgentResultDelivery;
  children?: AgentTaskChild[];
  error_code: "bot_transport_failed" | "run_contract_invalid" | null;
}

export type AgentLogState =
  "PENDING" | "AVAILABLE" | "TERMINAL_EMPTY" | "DEGRADED";

export type AgentLogSource = "BOT_RUN" | "LEGACY_TASK";

export interface AnalystAgentLog {
  state: AgentLogState;
  source: AgentLogSource;
  text: string;
  revision: number;
  truncated: boolean;
  can_request_legacy_refresh: boolean;
  error_code: "log_refresh_unavailable" | null;
}

export type MutationData = string | number | { up_id: number } | null;

export type BinaryResponse = AxiosResponse<Blob>;

function invalid(label: string): never {
  throw new TypeError(`Invalid ${label}`);
}

function hasOwn(value: Record<string, unknown>, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(value, key);
}

function requiredString(
  value: Record<string, unknown>,
  key: string,
  label: string
): string {
  const candidate = optionalString(value, key);
  if (candidate === undefined || candidate.length === 0) invalid(label);
  return candidate;
}

function optionalStringField(
  value: Record<string, unknown>,
  key: string,
  label: string
): string | undefined {
  if (!hasOwn(value, key) || value[key] === undefined || value[key] === null) {
    return undefined;
  }
  const candidate = optionalString(value, key);
  if (candidate === undefined) invalid(label);
  return candidate;
}

function optionalNullableStringField(
  value: Record<string, unknown>,
  key: string,
  label: string
): string | null | undefined {
  if (!hasOwn(value, key) || value[key] === undefined) return undefined;
  if (value[key] === null) return null;
  return optionalStringField(value, key, label);
}

function requiredNumber(
  value: Record<string, unknown>,
  key: string,
  label: string
): number {
  const candidate = value[key];
  if (typeof candidate !== "number" || !Number.isFinite(candidate)) {
    invalid(label);
  }
  return candidate;
}

function optionalNumberField(
  value: Record<string, unknown>,
  key: string,
  label: string
): number | undefined {
  if (!hasOwn(value, key) || value[key] === undefined || value[key] === null) {
    return undefined;
  }
  return requiredNumber(value, key, label);
}

function optionalNullableNumberField(
  value: Record<string, unknown>,
  key: string,
  label: string
): number | null | undefined {
  if (!hasOwn(value, key) || value[key] === undefined) return undefined;
  if (value[key] === null) return null;
  return requiredNumber(value, key, label);
}

function optionalBooleanField(
  value: Record<string, unknown>,
  key: string,
  label: string
): boolean | undefined {
  if (!hasOwn(value, key) || value[key] === undefined || value[key] === null) {
    return undefined;
  }
  if (typeof value[key] !== "boolean") invalid(label);
  return value[key] as boolean;
}

function requiredBoolean(
  value: Record<string, unknown>,
  key: string,
  label: string
): boolean {
  if (typeof value[key] !== "boolean") invalid(label);
  return value[key] as boolean;
}

function requiredSafeInteger(
  value: Record<string, unknown>,
  key: string,
  label: string
): number {
  const candidate = value[key];
  if (typeof candidate !== "number" || !Number.isSafeInteger(candidate)) {
    invalid(label);
  }
  return candidate;
}

function requiredNonnegativeCount(
  value: Record<string, unknown>,
  key: string,
  maximum: number,
  label: string
): number {
  const candidate = requiredSafeInteger(value, key, label);
  if (candidate < 0 || candidate > maximum) invalid(label);
  return candidate;
}

function requireExactKeys(
  value: Record<string, unknown>,
  keys: readonly string[],
  label: string
): void {
  if (
    Object.keys(value).length !== keys.length ||
    Object.keys(value).some((key) => !keys.includes(key))
  ) {
    invalid(label);
  }
}

const MAX_CONVERSATION_ARTIFACTS = 50;
const MAX_CONVERSATION_ARTIFACT_ID_BYTES = 128;
const MAX_CONVERSATION_ARTIFACT_NAME_BYTES = 255;
const MAX_CONVERSATION_ARTIFACT_URL_BYTES = 2 << 10;
const MAX_AGENT_TASK_COUNT = 256;
const MAX_AGENT_LOG_BYTES = 512 << 10;
const CONVERSATION_ARTIFACT_KINDS = new Set<ConversationArtifactKind>([
  "file",
  "report",
  "table",
  "image",
  "cif",
  "archive",
]);
const ARTIFACT_MEDIA_TYPE_PATTERN =
  /^[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,126}\/[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,126}$/u;
const ARTIFACT_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/u;
const utf8Length = (value: string): number =>
  new TextEncoder().encode(value).length;

const AGENT_RUN_PHASES = new Set<AgentRunPhase>([
  "PREPARING",
  "RESOLVING_INPUTS",
  "PLANNING",
  "RUNNING",
  "FINALIZING",
  "SUCCEEDED",
  "FAILED",
  "TIMED_OUT",
  "CANCELLED",
]);
const AGENT_RECONCILIATIONS = new Set<AgentReconciliation>([
  "FRESH",
  "CACHED",
  "DEGRADED",
]);
const AGENT_CHILD_PHASES = new Set<AgentTaskChild["phase"]>([
  "PREPARING",
  "RUNNING",
  "SUCCEEDED",
  "FAILED",
  "CANCELLED",
]);
const AGENT_CHILD_TOKEN_PATTERN = /^[a-z][a-z0-9_]{0,63}$/u;
const AGENT_LIFECYCLE_ERROR_CODES = new Set<
  NonNullable<AgentTaskLifecycle["error_code"]>
>(["bot_transport_failed", "run_contract_invalid"]);
const AGENT_LOG_STATES = new Set<AgentLogState>([
  "PENDING",
  "AVAILABLE",
  "TERMINAL_EMPTY",
  "DEGRADED",
]);
const AGENT_LOG_SOURCES = new Set<AgentLogSource>(["BOT_RUN", "LEGACY_TASK"]);
const AGENT_LOG_ERROR_CODES = new Set<
  NonNullable<AnalystAgentLog["error_code"]>
>(["log_refresh_unavailable"]);
const RESULT_DELIVERY_STATUSES = new Set<AgentResultDelivery["status"]>([
  "pending",
  "ready",
  "failed",
]);
const RESULT_DELIVERY_ERROR_CODES = new Set<ResultDeliveryErrorCode>([
  "artifact_listing_failed",
  "artifact_manifest_invalid",
  "no_user_deliverables",
  "archive_inventory_limit_exceeded",
  "archive_generation_failed",
  "archive_publish_failed",
  "archive_contract_invalid",
]);
const RESULT_DELIVERY_RETRYABILITY: Record<ResultDeliveryErrorCode, boolean> = {
  artifact_listing_failed: true,
  artifact_manifest_invalid: false,
  no_user_deliverables: false,
  archive_inventory_limit_exceeded: false,
  archive_generation_failed: true,
  archive_publish_failed: true,
  archive_contract_invalid: false,
};
const RESULT_ARCHIVE_NAMES = new Set([
  "analyst-results.zip",
  "research-results.zip",
  "network-results.zip",
  "design-results.zip",
]);
const MAX_RESULT_ARCHIVE_SIZE_BYTES = 10 * 1024 * 1024 * 1024;

function requiredAllowedString<T extends string>(
  value: Record<string, unknown>,
  key: string,
  allowed: ReadonlySet<T>,
  label: string
): T {
  const candidate = requiredString(value, key, label);
  if (!allowed.has(candidate as T)) invalid(label);
  return candidate as T;
}

function requiredAllowedNullableError<T extends string>(
  value: Record<string, unknown>,
  allowed: ReadonlySet<T>,
  label: string
): T | null {
  const candidate = value.error_code;
  if (candidate === null) return null;
  if (typeof candidate !== "string" || !allowed.has(candidate as T)) {
    invalid(label);
  }
  return candidate as T;
}

/** Decode the complete browser-safe archive delivery DTO and nothing else. */
export function decodeAgentResultDelivery(value: unknown): AgentResultDelivery {
  const label = "result delivery";
  if (!isRecord(value)) invalid(label);
  requireExactKeys(
    value,
    [
      "schema_version",
      "required",
      "status",
      "revision",
      "name",
      "size_bytes",
      "error_code",
      "retryable",
    ],
    label
  );
  if (value.schema_version !== 1 || value.required !== true) invalid(label);
  const status = requiredAllowedString(
    value,
    "status",
    RESULT_DELIVERY_STATUSES,
    label
  );
  const revision = requiredSafeInteger(value, "revision", label);
  if (revision < 1) invalid(label);
  if (value.name !== null && typeof value.name !== "string") invalid(label);
  const name = value.name;
  if (name !== null && !RESULT_ARCHIVE_NAMES.has(name)) invalid(label);
  if (
    value.size_bytes !== null &&
    (typeof value.size_bytes !== "number" ||
      !Number.isSafeInteger(value.size_bytes) ||
      value.size_bytes < 1 ||
      value.size_bytes > MAX_RESULT_ARCHIVE_SIZE_BYTES)
  ) {
    invalid(label);
  }
  const sizeBytes = value.size_bytes;
  const errorCode = requiredAllowedNullableError(
    value,
    RESULT_DELIVERY_ERROR_CODES,
    label
  );
  const retryable = requiredBoolean(value, "retryable", label);

  if (status === "ready") {
    if (
      name === null ||
      sizeBytes === null ||
      errorCode !== null ||
      retryable
    ) {
      invalid(label);
    }
  } else if (status === "pending") {
    if (
      name !== null ||
      sizeBytes !== null ||
      errorCode !== null ||
      retryable
    ) {
      invalid(label);
    }
  } else if (
    name !== null ||
    sizeBytes !== null ||
    errorCode === null ||
    retryable !== RESULT_DELIVERY_RETRYABILITY[errorCode]
  ) {
    invalid(label);
  }

  return {
    schema_version: 1,
    required: true,
    status,
    revision,
    name,
    size_bytes: sizeBytes,
    error_code: errorCode,
    retryable,
  };
}

export function decodeAgentTaskLifecycle(value: unknown): AgentTaskLifecycle {
  const label = "agent task lifecycle";
  if (!isRecord(value)) invalid(label);
  const lifecycleKeys = [
    "id",
    "phase",
    "terminal",
    "child_task_count",
    "child_work_accepted",
    "report_revision",
    "artifact_summary",
    "reconciliation",
    "tracking_degraded",
    "error_code",
  ];
  if (
    lifecycleKeys.some((key) => !hasOwn(value, key)) ||
    Object.keys(value).some(
      (key) =>
        !lifecycleKeys.includes(key) && key !== "delivery" && key !== "children"
    )
  ) {
    invalid(label);
  }
  const id = requiredSafeInteger(value, "id", label);
  if (id <= 0) invalid(label);
  const phase = requiredAllowedString(value, "phase", AGENT_RUN_PHASES, label);
  const terminal = requiredBoolean(value, "terminal", label);
  if (
    terminal !==
    ["SUCCEEDED", "FAILED", "TIMED_OUT", "CANCELLED"].includes(phase)
  ) {
    invalid(label);
  }
  const childTaskCount = requiredNonnegativeCount(
    value,
    "child_task_count",
    MAX_AGENT_TASK_COUNT,
    label
  );
  const childWorkAccepted = requiredBoolean(
    value,
    "child_work_accepted",
    label
  );
  if (childWorkAccepted !== childTaskCount > 0) invalid(label);
  const reportRevision = requiredNonnegativeCount(
    value,
    "report_revision",
    Number.MAX_SAFE_INTEGER,
    label
  );
  if (!isRecord(value.artifact_summary)) invalid(label);
  requireExactKeys(
    value.artifact_summary,
    ["image_count", "output_directory_count", "has_report"],
    label
  );
  const artifactSummary: AgentArtifactSummary = {
    image_count: requiredNonnegativeCount(
      value.artifact_summary,
      "image_count",
      MAX_AGENT_TASK_COUNT,
      label
    ),
    output_directory_count: requiredNonnegativeCount(
      value.artifact_summary,
      "output_directory_count",
      MAX_AGENT_TASK_COUNT,
      label
    ),
    has_report: requiredBoolean(value.artifact_summary, "has_report", label),
  };
  const result: AgentTaskLifecycle = {
    id,
    phase,
    terminal,
    child_task_count: childTaskCount,
    child_work_accepted: childWorkAccepted,
    report_revision: reportRevision,
    artifact_summary: artifactSummary,
    reconciliation: requiredAllowedString(
      value,
      "reconciliation",
      AGENT_RECONCILIATIONS,
      label
    ),
    tracking_degraded: requiredBoolean(value, "tracking_degraded", label),
    error_code: requiredAllowedNullableError(
      value,
      AGENT_LIFECYCLE_ERROR_CODES,
      label
    ),
  };
  if (hasOwn(value, "delivery")) {
    result.delivery = decodeAgentResultDelivery(value.delivery);
  }
  if (hasOwn(value, "children")) {
    result.children = decodeAgentTaskChildren(value.children);
  }
  return result;
}

function decodeAgentTaskChildren(value: unknown): AgentTaskChild[] {
  const label = "agent task lifecycle";
  if (
    !Array.isArray(value) ||
    value.length < 1 ||
    value.length > MAX_AGENT_TASK_COUNT
  ) {
    invalid(label);
  }
  const seenOrdinals = new Set<number>();
  return value.map((item) => {
    if (!isRecord(item)) invalid(label);
    requireExactKeys(item, ["ordinal", "phase", "kind", "error_code"], label);
    const ordinal = requiredSafeInteger(item, "ordinal", label);
    if (
      ordinal < 1 ||
      ordinal > MAX_AGENT_TASK_COUNT ||
      seenOrdinals.has(ordinal)
    ) {
      invalid(label);
    }
    seenOrdinals.add(ordinal);
    if (typeof item.kind !== "string") invalid(label);
    if (item.kind !== "" && !AGENT_CHILD_TOKEN_PATTERN.test(item.kind)) {
      invalid(label);
    }
    let errorCode: string | null = null;
    if (item.error_code === null) {
      errorCode = null;
    } else if (
      typeof item.error_code === "string" &&
      AGENT_CHILD_TOKEN_PATTERN.test(item.error_code)
    ) {
      errorCode = item.error_code;
    } else {
      invalid(label);
    }
    return {
      ordinal,
      phase: requiredAllowedString(item, "phase", AGENT_CHILD_PHASES, label),
      kind: item.kind,
      error_code: errorCode,
    };
  });
}

export function decodeAnalystAgentLog(value: unknown): AnalystAgentLog {
  const label = "analyst agent log";
  if (!isRecord(value)) invalid(label);
  requireExactKeys(
    value,
    [
      "state",
      "source",
      "text",
      "revision",
      "truncated",
      "can_request_legacy_refresh",
      "error_code",
    ],
    label
  );
  const source = requiredAllowedString(
    value,
    "source",
    AGENT_LOG_SOURCES,
    label
  );
  const canRequestLegacyRefresh = requiredBoolean(
    value,
    "can_request_legacy_refresh",
    label
  );
  if (source === "BOT_RUN" && canRequestLegacyRefresh) invalid(label);
  const text = value.text;
  if (typeof text !== "string") invalid(label);
  if (utf8Length(text) > MAX_AGENT_LOG_BYTES) invalid(label);
  return {
    state: requiredAllowedString(value, "state", AGENT_LOG_STATES, label),
    source,
    text,
    revision: requiredNonnegativeCount(
      value,
      "revision",
      Number.MAX_SAFE_INTEGER,
      label
    ),
    truncated: requiredBoolean(value, "truncated", label),
    can_request_legacy_refresh: canRequestLegacyRefresh,
    error_code: requiredAllowedNullableError(
      value,
      AGENT_LOG_ERROR_CODES,
      label
    ),
  };
}

export function isConversationArtifactDownloadURL(
  value: unknown
): value is string {
  if (
    typeof value !== "string" ||
    utf8Length(value) > MAX_CONVERSATION_ARTIFACT_URL_BYTES ||
    !value.startsWith("/api/v1/downloads/relay-file?token=") ||
    value.includes("#")
  ) {
    return false;
  }
  const params = new URLSearchParams(value.slice(value.indexOf("?") + 1));
  const keys = [...params.keys()];
  if (
    keys.some((key) => key !== "token") ||
    params.getAll("token").length !== 1
  ) {
    return false;
  }
  const token = params.get("token");
  return (
    typeof token === "string" && token.length > 0 && !/[\s\u0000]/u.test(token)
  );
}

export function decodeConversationArtifacts(
  value: unknown
): ConversationArtifactLink[] {
  if (!Array.isArray(value) || value.length > MAX_CONVERSATION_ARTIFACTS) {
    invalid("chat response");
  }
  const seen = new Set<string>();
  return value.map((item) => {
    if (!isRecord(item)) invalid("chat response");
    for (const forbiddenKey of [
      "download_url",
      "display_url",
      "obs_path",
      "path",
      "token",
      "url",
    ]) {
      if (hasOwn(item, forbiddenKey)) invalid("chat response");
    }
    const id = requiredString(item, "id", "chat response");
    const name = requiredString(item, "name", "chat response");
    const kind = requiredString(item, "kind", "chat response");
    if (
      utf8Length(id) > MAX_CONVERSATION_ARTIFACT_ID_BYTES ||
      !ARTIFACT_ID_PATTERN.test(id) ||
      seen.has(id) ||
      utf8Length(name) > MAX_CONVERSATION_ARTIFACT_NAME_BYTES ||
      !CONVERSATION_ARTIFACT_KINDS.has(kind as ConversationArtifactKind)
    ) {
      invalid("chat response");
    }
    let mediaType: string | undefined;
    if (hasOwn(item, "media_type")) {
      const raw = item.media_type;
      if (
        typeof raw !== "string" ||
        utf8Length(raw) > 127 ||
        !ARTIFACT_MEDIA_TYPE_PATTERN.test(raw)
      ) {
        invalid("chat response");
      }
      mediaType = raw;
    }
    seen.add(id);
    return {
      id,
      name,
      kind: kind as ConversationArtifactKind,
      ...(mediaType ? { media_type: mediaType } : {}),
    };
  });
}

const MAX_ASSET_ATTACHMENTS = 256;
const ASSET_ATTACHMENT_ID_PATTERN = /^file_[A-Za-z0-9_-]{1,123}$/u;

function decodeAssetAttachments(value: unknown): AssetAttachmentRef[] {
  if (!Array.isArray(value) || value.length > MAX_ASSET_ATTACHMENTS) {
    invalid("chat response");
  }
  const seen = new Set<string>();
  return value.map((item) => {
    if (!isRecord(item) || Object.keys(item).length !== 1) {
      invalid("chat response");
    }
    const assetId = requiredString(item, "asset_id", "chat response");
    if (!ASSET_ATTACHMENT_ID_PATTERN.test(assetId) || seen.has(assetId)) {
      invalid("chat response");
    }
    seen.add(assetId);
    return { asset_id: assetId };
  });
}

function decodeDetail(value: unknown): ApiDetail {
  if (value === null || typeof value === "string") return value;
  if (!isRecord(value)) invalid("API response");

  const detail: GatewayErrorDetail = {};
  if (hasOwn(value, "code")) {
    detail.code = requiredNumber(value, "code", "API response");
  }
  if (hasOwn(value, "message")) {
    detail.message = requiredString(value, "message", "API response");
  }
  return detail;
}

export function decodeApiEnvelope<T>(
  value: unknown,
  decodeData: Decoder<T>
): ApiEnvelope<T> {
  if (!isRecord(value)) invalid("API response");
  const code = requiredNumber(value, "code", "API response");
  const result = { code } as ApiEnvelope<T>;

  const message = optionalStringField(value, "message", "API response");
  if (message !== undefined) result.message = message;
  const msg = optionalStringField(value, "msg", "API response");
  if (msg !== undefined) result.msg = msg;
  if (hasOwn(value, "detail")) result.detail = decodeDetail(value.detail);

  const token = optionalStringField(value, "token", "API response");
  if (token !== undefined) result.token = token;
  const locked = optionalBooleanField(value, "locked", "API response");
  if (locked !== undefined) result.locked = locked;
  if (hasOwn(value, "request_id")) {
    if (value.request_id !== null && typeof value.request_id !== "string") {
      invalid("API response");
    }
    result.request_id = value.request_id as string | null;
  }

  if (hasOwn(value, "data")) {
    result.data = decodeData(value.data);
  } else if (code === 200) {
    invalid("API response");
  }

  return result;
}

export function decodeString(value: unknown): string {
  if (typeof value !== "string") invalid("string response");
  return value;
}

export function decodeFeedbackResponse(value: unknown): FeedbackResponse {
  if (!isRecord(value)) invalid("feedback response");
  return {
    user_id: requiredNumber(value, "user_id", "feedback response"),
  };
}

function decodeMutationData(value: unknown): MutationData {
  if (
    value === null ||
    typeof value === "string" ||
    typeof value === "number"
  ) {
    return value;
  }
  if (
    isRecord(value) &&
    Object.keys(value).length === 1 &&
    hasOwn(value, "up_id")
  ) {
    return { up_id: requiredNumber(value, "up_id", "mutation response") };
  }
  invalid("mutation response");
}

export { decodeMutationData };

export function decodeAuthCapabilities(
  value: unknown
): AuthCapabilitiesResponse {
  if (!isRecord(value)) invalid("auth capabilities response");
  const registrationEnabled = optionalBooleanField(
    value,
    "registration_enabled",
    "auth capabilities response"
  );
  if (registrationEnabled === undefined) invalid("auth capabilities response");
  return { registration_enabled: registrationEnabled };
}

export function decodeLoginResponse(value: unknown): LoginResponse {
  if (!isRecord(value)) invalid("login response");
  const response: LoginResponse = {
    token: requiredString(value, "token", "login response"),
    user_name: requiredString(value, "user_name", "login response"),
    login_status: requiredString(value, "login_status", "login response"),
  };
  const warning = optionalStringField(
    value,
    "password_warning",
    "login response"
  );
  if (warning !== undefined) response.password_warning = warning;
  const locked = optionalBooleanField(value, "locked", "login response");
  if (locked !== undefined) response.locked = locked;
  return response;
}

function decodeUserSummary(value: unknown): UserSummary {
  if (!isRecord(value)) invalid("user list response");
  const result: UserSummary = {
    id: requiredNumber(value, "id", "user list response"),
    email: requiredString(value, "email", "user list response"),
    code: requiredString(value, "code", "user list response"),
  };
  const fields: Array<
    keyof Pick<
      UserSummary,
      | "description"
      | "locked_until"
      | "last_login_at"
      | "phone"
      | "organization"
      | "position"
    >
  > = [
    "description",
    "locked_until",
    "last_login_at",
    "phone",
    "organization",
    "position",
  ];
  fields.forEach((key) => {
    if (!hasOwn(value, key) || value[key] === null) {
      if (key === "locked_until" || key === "last_login_at") {
        result[key] = null;
      }
      return;
    }
    const field = optionalStringField(value, key, "user list response");
    if (field !== undefined) result[key] = field;
  });
  const chatLimit = optionalNullableNumberField(
    value,
    "chat_limit",
    "user list response"
  );
  if (chatLimit !== undefined) result.chat_limit = chatLimit;
  return result;
}

export function decodeUserListResponse(value: unknown): UserListResponse {
  try {
    if (!isRecord(value) || !Array.isArray(value.user_list)) {
      invalid("user list response");
    }
    return {
      total: requiredNumber(value, "total", "user list response"),
      total_pages: requiredNumber(value, "total_pages", "user list response"),
      user_list: value.user_list.map(decodeUserSummary),
    };
  } catch {
    invalid("user list response");
  }
}

export function decodeUserProfileResponse(value: unknown): UserProfileResponse {
  try {
    const summary = decodeUserSummary(value);
    if (!isRecord(value)) invalid("user profile response");
    return {
      ...summary,
      dialogue_count: requiredNumber(
        value,
        "dialogue_count",
        "user profile response"
      ),
    };
  } catch {
    invalid("user profile response");
  }
}

function decodeInterop(value: unknown): BotInteropPayload | null {
  if (value === null) return null;
  if (!isRecord(value)) invalid("chat response");
  const mode = requiredString(value, "mode", "chat response");
  const status = requiredString(value, "status", "chat response");
  if (!/[a-z_]+/u.test(mode) || !/[a-z_]+/u.test(status))
    invalid("chat response");
  const result: BotInteropPayload = {
    mode: mode as BotInteropPayload["mode"],
    status: status as BotInteropPayload["status"],
  };
  const targetId = optionalStringField(value, "target_id", "chat response");
  if (targetId !== undefined) result.target_id = targetId;
  const kind = optionalStringField(value, "kind", "chat response");
  if (kind !== undefined) result.kind = kind as BotInteropPayload["kind"];
  const code = optionalStringField(value, "code", "chat response");
  if (code !== undefined) result.code = code as BotInteropPayload["code"];
  return result;
}

function nestedFormattedAnswer(
  value: Record<string, unknown>
): string | undefined {
  const nestedResult = value.result;
  if (!isRecord(nestedResult) || !isRecord(nestedResult.formatted)) {
    return undefined;
  }
  const answer = nestedResult.formatted.answer;
  return typeof answer === "string" ? answer : undefined;
}

function nestedA2uiSurface(
  value: Record<string, unknown>
): unknown | undefined {
  const nestedResult = value.result;
  if (!isRecord(nestedResult)) return undefined;
  if (hasOwn(nestedResult, "a2ui")) return nestedResult.a2ui;

  const interrupt = nestedResult.interrupt;
  if (!isRecord(interrupt) || !isRecord(interrupt.draft)) return undefined;
  return hasOwn(interrupt.draft, "a2ui") ? interrupt.draft.a2ui : undefined;
}

export function decodeQueryData(value: unknown): DecodedQueryData {
  if (!isRecord(value)) invalid("chat response");
  const rawId = value.id;
  if (!(
    (typeof rawId === "number" && Number.isFinite(rawId)) ||
    (typeof rawId === "string" && rawId.length > 0)
  )) {
    invalid("chat response");
  }
  const id = String(rawId);
  const result: DecodedQueryData = {
    id,
    answer: "",
    tool_name: "",
  };
  const stringFields: Array<keyof QueryData> = [
    "final_answer",
    "answer",
    "status",
    "tool_name",
    "upload_path",
    "download_path",
    "server_file_path",
    "compute_resource",
    "reaction_type",
    "dialogue_id",
    "task_id",
    "query",
    "route_reason_code",
    "execution_id",
    "user_message_id",
    "assistant_message_id",
  ];
  const decodedFields = result as unknown as Record<string, unknown>;
  stringFields.forEach((key) => {
    const field = optionalStringField(value, key, "chat response");
    if (field !== undefined) decodedFields[key] = field;
  });
  if (
    result.answer.trim() === "" &&
    (result.final_answer === undefined || result.final_answer.trim() === "")
  ) {
    const answer = nestedFormattedAnswer(value);
    if (answer !== undefined && answer.trim() !== "") result.answer = answer;
  }
  const botRunId = optionalNullableStringField(
    value,
    "bot_run_id",
    "chat response"
  );
  if (botRunId !== undefined) result.bot_run_id = botRunId;
  if (hasOwn(value, "follow_up_questions")) {
    const followUps = value.follow_up_questions;
    if (typeof followUps === "string") {
      result.follow_up_questions = followUps;
    } else if (
      Array.isArray(followUps) &&
      followUps.every((item): item is string => typeof item === "string")
    ) {
      result.follow_up_questions = followUps;
    } else {
      invalid("chat response");
    }
  }
  if (hasOwn(value, "image_paths")) {
    const imagePaths = value.image_paths;
    if (typeof imagePaths === "string") {
      result.image_paths = imagePaths;
    } else if (
      Array.isArray(imagePaths) &&
      imagePaths.every((item): item is string => typeof item === "string")
    ) {
      result.image_paths = imagePaths;
    } else {
      invalid("chat response");
    }
  }
  if (hasOwn(value, "steps")) {
    if (!Array.isArray(value.steps)) invalid("chat response");
    result.steps = value.steps;
  }
  if (hasOwn(value, "interop")) result.interop = decodeInterop(value.interop);
  if (hasOwn(value, "a2ui")) {
    result.a2ui = value.a2ui;
  } else {
    const a2ui = nestedA2uiSurface(value);
    if (a2ui !== undefined) result.a2ui = a2ui;
  }
  if (hasOwn(value, "artifacts")) {
    result.artifacts = decodeConversationArtifacts(value.artifacts);
  }
  if (hasOwn(value, "delivery")) {
    result.delivery = decodeAgentResultDelivery(value.delivery);
  }
  const resultArchiveV1 = optionalBooleanField(
    value,
    "result_archive_v1",
    "chat response"
  );
  if (resultArchiveV1 !== undefined) {
    result.result_archive_v1 = resultArchiveV1;
  }
  if (hasOwn(value, "attachments")) {
    result.attachments = decodeAssetAttachments(value.attachments);
  }
  if (hasOwn(value, "claim_evidence")) {
    const claimEvidence = decodeClaimEvidenceStrict(value.claim_evidence);
    if (!claimEvidence.ok) invalid("chat response");
    if (claimEvidence.value !== undefined) {
      result.claim_evidence = claimEvidence.value;
    }
  }
  if (hasOwn(value, "claim_evidence_v2")) {
    const decodedV2 = decodeC3MessageClaimEvidenceRecord(
      value.claim_evidence_v2
    );
    if (!decodedV2.ok) invalid("chat response");
    result.claim_evidence_v2 = decodedV2.value;
  }
  if (hasOwn(value, "claim_evidence_ref")) {
    const decodedRef = decodeEvidenceRef(value.claim_evidence_ref);
    if (!decodedRef.ok) invalid("chat response");
    result.claim_evidence_ref = decodedRef.value;
  }
  const contextNotice = decodeConversationContextNotice(value);
  if (contextNotice) {
    if (contextNotice.context_rebuilt !== undefined) {
      result.context_rebuilt = contextNotice.context_rebuilt;
    }
    if (contextNotice.context_degraded !== undefined) {
      result.context_degraded = contextNotice.context_degraded;
    }
  }
  const booleans: Array<keyof QueryData> = [
    "tracking_degraded",
    "degraded_interop",
  ];
  booleans.forEach((key) => {
    const field = optionalBooleanField(value, key, "chat response");
    if (field !== undefined) decodedFields[key] = field;
  });
  const reportRevision = optionalNumberField(
    value,
    "report_revision",
    "chat response"
  );
  if (reportRevision !== undefined) result.report_revision = reportRevision;
  const schemaVersion = optionalNumberField(
    value,
    "schema_version",
    "chat response"
  );
  if (schemaVersion !== undefined) result.schema_version = schemaVersion;
  const eventCursor = optionalNumberField(
    value,
    "event_cursor",
    "chat response"
  );
  if (eventCursor !== undefined) result.event_cursor = eventCursor;
  if (hasOwn(value, "projection")) {
    if (!isRecord(value.projection)) invalid("chat projection");
    const projectionInput: Record<string, unknown> = {
      tool_name: result.tool_name,
      projection: value.projection,
    };
    for (const key of [
      "bot_run_id",
      "report_revision",
      "result_archive_v1",
      "delivery",
    ] as const) {
      if (result[key] !== undefined) projectionInput[key] = result[key];
    }
    result.projection = parseBotProjection(projectionInput);
  }
  if (hasOwn(value, "request_id")) {
    if (value.request_id !== null && typeof value.request_id !== "string") {
      invalid("chat response");
    }
    result.request_id = value.request_id as string | null;
  }
  const mode = optionalStringField(value, "mode", "chat response");
  if (mode !== undefined) {
    if (mode !== "instant" && mode !== "expert") invalid("chat response");
    result.mode = mode;
  }
  return result;
}

/**
 * Decode only the two public context booleans. A malformed notice is omitted
 * while the surrounding successful answer remains usable.
 */
export function decodeConversationContextNotice(
  value: unknown
): ConversationContextNotice | undefined {
  if (!isRecord(value)) return undefined;
  const keys = ["context_rebuilt", "context_degraded"] as const;
  const present = keys.filter((key) => hasOwn(value, key));
  if (present.length === 0) return undefined;
  if (present.some((key) => typeof value[key] !== "boolean")) return undefined;
  const result: ConversationContextNotice = {};
  for (const key of present) result[key] = value[key] as boolean;
  return result;
}

export function decodeChatHistory(value: unknown): ChatHistoryRecord[] {
  if (!Array.isArray(value)) invalid("chat history response");
  try {
    return value.map((item) => {
      const decoded = decodeQueryData(item);
      if (!isRecord(item)) invalid("chat history response");
      const title = optionalStringField(
        item,
        "title_query",
        "chat history response"
      );
      const created = optionalStringField(
        item,
        "created_at",
        "chat history response"
      );
      const fDialogue = optionalStringField(
        item,
        "f_dialogue_id",
        "chat history response"
      );
      return {
        ...decoded,
        ...(title === undefined ? {} : { title_query: title }),
        ...(created === undefined ? {} : { created_at: created }),
        ...(fDialogue === undefined ? {} : { f_dialogue_id: fDialogue }),
      };
    });
  } catch {
    invalid("chat history response");
  }
}

function decodeConversationTimelineItemV2(
  value: unknown
): ConversationTimelineItemV2 {
  if (!isRecord(value)) invalid("conversation history v2");
  const messageId = requiredString(
    value,
    "message_id",
    "conversation history v2"
  );
  const conversationId = requiredString(
    value,
    "conversation_id",
    "conversation history v2"
  );
  const executionId = requiredString(
    value,
    "execution_id",
    "conversation history v2"
  );
  const sourceMessageId = requiredString(
    value,
    "source_message_id",
    "conversation history v2"
  );
  const messageIndex = requiredNumber(
    value,
    "message_index",
    "conversation history v2"
  );
  const contentRevision = requiredNumber(
    value,
    "content_revision",
    "conversation history v2"
  );
  const contentOffset = requiredNumber(
    value,
    "content_offset",
    "conversation history v2"
  );
  const contentLength = requiredNumber(
    value,
    "content_length",
    "conversation history v2"
  );
  const role = requiredString(value, "role", "conversation history v2");
  const type = requiredString(value, "type", "conversation history v2");
  const visibility = requiredString(
    value,
    "visibility",
    "conversation history v2"
  );
  if (
    !Number.isSafeInteger(messageIndex) ||
    messageIndex < 0 ||
    !Number.isSafeInteger(contentRevision) ||
    contentRevision < 0 ||
    !Number.isSafeInteger(contentOffset) ||
    contentOffset < 0 ||
    !Number.isSafeInteger(contentLength) ||
    contentLength < contentOffset ||
    (visibility !== "user" && visibility !== "collapsed")
  ) {
    invalid("conversation history v2");
  }
  const content = optionalStringField(
    value,
    "content",
    "conversation history v2"
  );
  if (content === undefined) invalid("conversation history v2");
  const item: ConversationTimelineItemV2 = {
    message_id: messageId,
    conversation_id: conversationId,
    message_index: messageIndex,
    execution_id: executionId,
    source_message_id: sourceMessageId,
    type,
    role,
    visibility,
    content_revision: contentRevision,
    content_offset: contentOffset,
    content_length: contentLength,
    content,
    status: requiredString(value, "status", "conversation history v2"),
    occurred_at: requiredString(
      value,
      "occurred_at",
      "conversation history v2"
    ),
  };
  const optionalStrings = [
    "parent_message_id",
    "source_event_id",
    "tool_call_id",
    "content_sha256",
  ] as const;
  for (const key of optionalStrings) {
    const field = optionalStringField(value, key, "conversation history v2");
    if (field !== undefined) item[key] = field;
  }
  if (
    item.content_sha256 !== undefined &&
    !/^[a-f0-9]{64}$/u.test(item.content_sha256)
  ) {
    invalid("conversation history v2");
  }
  const legacyMessageId = optionalNumberField(
    value,
    "legacy_message_id",
    "conversation history v2"
  );
  if (legacyMessageId !== undefined) item.legacy_message_id = legacyMessageId;
  const references = decodeConversationCitationReferences(value.references);
  if (references !== undefined) item.references = references;
  const claimEvidence = decodeConversationClaimEvidence(value.claim_evidence);
  if (claimEvidence !== undefined) item.claim_evidence = claimEvidence;
  return item;
}

function decodeConversationExecutionHistoryV2(
  value: unknown
): ConversationExecutionHistoryV2 {
  if (!isRecord(value)) invalid("conversation history v2");
  const result: ConversationExecutionHistoryV2 = {
    execution_id: requiredString(
      value,
      "execution_id",
      "conversation history v2"
    ),
    status: requiredString(value, "status", "conversation history v2"),
    event_cursor: requiredNumber(
      value,
      "event_cursor",
      "conversation history v2"
    ),
    projection_revision: requiredNumber(
      value,
      "projection_revision",
      "conversation history v2"
    ),
    content_revision: requiredNumber(
      value,
      "content_revision",
      "conversation history v2"
    ),
    content_offset: requiredNumber(
      value,
      "content_offset",
      "conversation history v2"
    ),
    tracking_health: requiredString(
      value,
      "tracking_health",
      "conversation history v2"
    ),
    stale: requiredBoolean(value, "stale", "conversation history v2"),
    projection: null,
    events: [],
  };
  for (const key of ["user_message_id", "assistant_message_id"] as const) {
    const field = optionalStringField(value, key, "conversation history v2");
    if (field !== undefined) result[key] = field;
  }
  if (value.projection !== null) {
    if (!isRecord(value.projection)) invalid("conversation history v2");
    result.projection = { ...value.projection };
  }
  if (
    !Array.isArray(value.events) ||
    value.events.some((event) => !isRecord(event))
  ) {
    invalid("conversation history v2");
  }
  result.events = value.events.map((event) => ({ ...event }));
  for (const field of [
    result.event_cursor,
    result.projection_revision,
    result.content_revision,
    result.content_offset,
  ]) {
    if (!Number.isSafeInteger(field) || field < 0)
      invalid("conversation history v2");
  }
  return result;
}

export function decodeConversationHistoryV2(
  value: unknown
): ConversationHistoryV2 {
  if (!isRecord(value) || value.schema_version !== 2) {
    invalid("conversation history v2");
  }
  const conversationId = requiredString(
    value,
    "conversation_id",
    "conversation history v2"
  );
  if (!Array.isArray(value.messages) || !Array.isArray(value.executions)) {
    invalid("conversation history v2");
  }
  const messages = value.messages.map(decodeConversationTimelineItemV2);
  if (
    messages.some((message, index) => {
      const previous = messages[index - 1];
      return (
        message.conversation_id !== conversationId ||
        (index > 0 &&
          (!previous || message.message_index <= previous.message_index))
      );
    })
  ) {
    invalid("conversation history v2");
  }
  let claimEvidenceV2: Record<string, C3MessageClaimEvidenceRecord> | undefined;
  if (
    hasOwn(value, "claim_evidence_v2") &&
    value.claim_evidence_v2 !== undefined
  ) {
    if (!isRecord(value.claim_evidence_v2)) invalid("conversation history v2");
    claimEvidenceV2 = {};
    for (const [messageId, rawRecord] of Object.entries(
      value.claim_evidence_v2
    )) {
      const decoded = decodeC3MessageClaimEvidenceRecord(rawRecord);
      if (!decoded.ok) invalid("conversation history v2");
      claimEvidenceV2[messageId] = decoded.value;
    }
  }
  return {
    schema_version: 2,
    conversation_id: conversationId,
    messages,
    executions: value.executions.map(decodeConversationExecutionHistoryV2),
    ...(claimEvidenceV2 ? { claim_evidence_v2: claimEvidenceV2 } : {}),
  };
}

function decodeConversationSummary(value: unknown): ConversationSummary {
  if (!isRecord(value)) invalid("conversation list response");
  const id = requiredNumber(value, "id", "conversation list response");
  const dialogueId = requiredString(
    value,
    "dialogue_id",
    "conversation list response"
  );
  const title =
    optionalStringField(value, "title_query", "conversation list response") ||
    optionalStringField(value, "title", "conversation list response") ||
    optionalStringField(value, "query", "conversation list response") ||
    "";
  const createdAt =
    optionalStringField(value, "created_at", "conversation list response") ||
    optionalStringField(value, "date", "conversation list response") ||
    "";
  return {
    id,
    dialogue_id: dialogueId,
    title_query: title,
    created_at: createdAt,
    ...(optionalStringField(value, "title", "conversation list response")
      ? { title: value.title as string }
      : {}),
    ...(optionalStringField(value, "query", "conversation list response")
      ? { query: value.query as string }
      : {}),
    ...(optionalStringField(value, "date", "conversation list response")
      ? { date: value.date as string }
      : {}),
  };
}

export function decodeConversationList(value: unknown): ConversationSummary[] {
  if (!Array.isArray(value)) invalid("conversation list response");
  try {
    return value.map(decodeConversationSummary);
  } catch {
    invalid("conversation list response");
  }
}

export function decodeUserToolResponse(value: unknown): UserToolResponse {
  if (!isRecord(value)) invalid("user tool response");
  const toolList = value.tool_list;
  if (
    !Array.isArray(toolList) ||
    !toolList.every((item): item is string => typeof item === "string")
  ) {
    invalid("user tool response");
  }
  const permission = requiredString(value, "permission", "user tool response");
  const response: UserToolResponse = { permission, tool_list: toolList };
  if (hasOwn(value, "permission_list")) {
    if (
      !Array.isArray(value.permission_list) ||
      !value.permission_list.every(
        (item): item is string => typeof item === "string"
      )
    ) {
      invalid("user tool response");
    }
    response.permission_list = value.permission_list;
  }
  const expertEnabled = optionalBooleanField(
    value,
    "expert_enabled",
    "user tool response"
  );
  if (expertEnabled !== undefined) response.expert_enabled = expertEnabled;
  return response;
}

export function decodeImageData(value: unknown): string | string[] {
  if (typeof value === "string") return value;
  if (
    Array.isArray(value) &&
    value.every((item): item is string => typeof item === "string")
  ) {
    return value;
  }
  invalid("image response");
}

function decodeGeneRecord(value: unknown, label: string): GeneRecord {
  if (!isRecord(value)) invalid(label);
  const result: GeneRecord = {
    id: requiredNumber(value, "id", label),
    species_code: requiredString(value, "species_code", label),
    gene_id: requiredString(value, "gene_id", label),
    file_name: requiredString(value, "file_name", label),
  };
  const content = optionalStringField(value, "content", label);
  if (content !== undefined) result.content = content;
  const created = optionalStringField(value, "created_at", label);
  if (created !== undefined) result.created_at = created;
  const updated = optionalStringField(value, "updated_at", label);
  if (updated !== undefined) result.updated_at = updated;
  return result;
}

export function decodeGeneListResponse(value: unknown): GeneListResponse {
  if (!isRecord(value) || !Array.isArray(value.gene_list)) {
    invalid("gene list response");
  }
  try {
    return {
      total: requiredNumber(value, "total", "gene list response"),
      total_pages: requiredNumber(value, "total_pages", "gene list response"),
      gene_list: value.gene_list.map((item) =>
        decodeGeneRecord(item, "gene list response")
      ),
    };
  } catch {
    invalid("gene list response");
  }
}

export function decodeGeneDetailResponse(value: unknown): GeneDetail {
  const label = "gene detail response";
  const record = decodeGeneRecord(value, label);
  if (!isRecord(value)) invalid(label);
  const content = optionalStringField(value, "content", label);
  if (content === undefined) invalid(label);
  const revision = requiredString(value, "report_revision", label);
  if (
    !/^[a-f0-9]{64}$/.test(revision) ||
    new TextEncoder().encode(content).length > 8 * 1024 * 1024 ||
    !Array.isArray(value.references) ||
    value.references.length > 999 ||
    !Array.isArray(value.resources) ||
    value.resources.length > 999 ||
    !Array.isArray(value.reference_materials) ||
    value.reference_materials.length > value.references.length
  )
    invalid(label);

  const references: CitationDocument[] = value.references.map((row) => {
    if (!isRecord(row)) return { citation: null };
    return {
      ...(typeof row.title === "string" ? { title: row.title } : {}),
      citation: decodeCitationPresentation(row.citation),
    };
  });
  const resources: AuthorizedScientificResource[] = value.resources.map(
    (row) => {
      if (
        !isRecord(row) ||
        hasOwn(row, "renderSource") ||
        typeof row.kind !== "string" ||
        !["image", "cif", "attachment", "markdown"].includes(row.kind)
      )
        invalid(label);
      return {
        id: requiredString(row, "id", label),
        name: requiredString(row, "name", label),
        kind: row.kind as AuthorizedScientificResource["kind"],
        markdownHref: requiredString(row, "markdownHref", label),
        ...(row.displayUrl !== undefined
          ? { displayUrl: requiredString(row, "displayUrl", label) }
          : {}),
      };
    }
  );
  if (indexScientificResources(resources).size !== resources.length)
    invalid(label);
  const ids = new Set(resources.map((resource) => resource.id));
  const indices = new Set<number>();
  let totalExcerptBytes = 0;
  const referenceMaterials: DeepGenomeReferenceMaterial[] =
    value.reference_materials.map((row) => {
      if (
        !isRecord(row) ||
        !Number.isInteger(row.referenceIndex) ||
        typeof row.referenceIndex !== "number" ||
        row.referenceIndex < 1 ||
        row.referenceIndex > references.length ||
        indices.has(row.referenceIndex) ||
        !Array.isArray(row.resourceIds) ||
        row.resourceIds.length > resources.length ||
        row.resourceIds.some((id) => typeof id !== "string" || !ids.has(id)) ||
        new Set(row.resourceIds).size !== row.resourceIds.length
      )
        invalid(label);
      const excerpt = optionalStringField(row, "excerpt", label);
      const bytes = new TextEncoder().encode(excerpt ?? "").length;
      totalExcerptBytes += bytes;
      if (bytes > 64 * 1024 || totalExcerptBytes > 4 * 1024 * 1024)
        invalid(label);
      indices.add(row.referenceIndex);
      return {
        referenceIndex: row.referenceIndex,
        ...(excerpt !== undefined ? { excerpt } : {}),
        resourceIds: [...row.resourceIds] as string[],
      };
    });
  return {
    ...record,
    content,
    references,
    resources,
    reference_materials: referenceMaterials,
    report_revision: revision,
  };
}

export function isTaskExecutionId(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/u.test(value)
  );
}

function decodeAsyncTaskRecord(value: unknown): AsyncTaskRecord {
  if (!isRecord(value)) invalid("task list response");
  const result: AsyncTaskRecord = {};
  const numericId = optionalNumberField(value, "id", "task list response");
  if (numericId !== undefined) result.id = numericId;
  const executionId = optionalStringField(
    value,
    "execution_id",
    "task list response"
  );
  if (isTaskExecutionId(executionId)) {
    result.execution_id = executionId;
  }
  const fields: Array<keyof Omit<AsyncTaskRecord, "id">> = [
    "dialogue_id",
    "f_dialogue_id",
    "query",
    "status",
    "upload_path",
    "updated_at",
    "download_path",
    "task_id",
    "compute_resource",
    "server_file_path",
    "tool_name",
  ];
  fields.forEach((key) => {
    const field = optionalStringField(value, key, "task list response");
    if (field !== undefined) result[key] = field;
  });
  return result;
}

export function decodeAsyncTaskListResponse(
  value: unknown
): AsyncTaskListResponse {
  if (!isRecord(value) || !Array.isArray(value.gene_list)) {
    invalid("task list response");
  }
  try {
    return {
      total: requiredNumber(value, "total", "task list response"),
      total_pages: requiredNumber(value, "total_pages", "task list response"),
      gene_list: value.gene_list.map(decodeAsyncTaskRecord),
    };
  } catch {
    invalid("task list response");
  }
}

export function requestApi<T, D = unknown>(
  config: PhytomniRequestConfig<D>,
  decodeData: Decoder<T>
): Promise<ApiEnvelope<T>> {
  const response = request<ApiEnvelope<T>, D>(config);
  return response.then((value) => decodeApiEnvelope(value, decodeData));
}

export function requestAbortableApi<T, D = unknown>(
  config: PhytomniRequestConfig<D>,
  decodeData: Decoder<T>
): Promise<ApiEnvelope<T>> {
  const response = createAbortableRequest<ApiEnvelope<T>, D>(config);
  return response.then((value) => decodeApiEnvelope(value, decodeData));
}
