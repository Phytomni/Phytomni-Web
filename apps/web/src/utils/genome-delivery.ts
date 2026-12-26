export const GENOME_DELIVERY_CONTRACT_NAME = "genome-delivery";
export const GENOME_DELIVERY_CONTRACT_GENERATION = 1;
export const GENOME_DELIVERY_CONTRACT_VERSION = "1.0.0";
export const GENOME_DELIVERY_LEGACY_VERSION = "0";

export const GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS = [
  "__parent_id",
  "agent_thread_id",
  "attempts_claimed",
  "auth_generation",
  "capability_token",
  "claim_generation",
  "claim_worker_id",
  "conversation_messages",
  "delivery_internal",
  "internal_db_key",
  "inventory_ref",
  "last_error_code",
  "lease_token",
  "maintenance_generation",
  "owner_secret",
  "owner_subject",
  "prebind_proof",
  "prebind_token",
  "private_agent_state",
  "raw_dispatch_key",
  "service_token",
  "staging_path",
  "storage_credential",
  "workspace_path",
  "x_phyto_owner",
] as const;

const FORBIDDEN_PRIVATE_KEY_SET = new Set<string>(
  GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS
);

export const GENOME_DELIVERY_DEPLOYMENT_PROFILES = [
  "three_repo_enforced",
  "full_hard_isolated",
] as const;

const DEPLOYMENT_PROFILES = new Set<string>(
  GENOME_DELIVERY_DEPLOYMENT_PROFILES
);
const MAX_RESIDUAL_RISKS = 32;
const MAX_RESIDUAL_RISK_LEN = 256;

const ACCESS_SCOPES = new Set(["owner", "delegated_file", "denied"]);
const SURFACES = new Set(["polling", "stream", "reconnect", "download"]);
const TARGETS = new Set(["bot", "web"]);
const CONTROL_ACTIONS = new Set([
  "recompute",
  "reference",
  "confirm",
  "stop_pending_late_delivery",
]);
const CONTROL_SOURCES = new Set(["parameter", "natural_language"]);

const LEGACY_READONLY_KEYS = new Set([
  "contract_version",
  "contract_mode",
  "authorized",
  "run_id",
  "status",
  "service",
  "complete",
  "formal_missing",
  "reusable",
  "rejection_reasons",
]);

const V2_KEYS = new Set([
  "contract_name",
  "contract_generation",
  "contract_version",
  "contract_mode",
  "authorized",
  "access_scope",
  "surface",
  "run_id",
  "original_run_status",
  "files",
  "formal_files",
  "formal_groups",
  "supplements",
  "formal_missing",
  "optional_missing",
  "candidates",
  "late",
  "complete",
  "actual_delivery_times",
  "parent_deadline_utc",
  "bot_ready",
  "web_owner_readable",
  "historical_service",
  "service",
  "current_goal_met",
  "reusable",
  "reusable_reason",
  "axes",
  "historical_basis",
  "reproduction_diff",
  "current_work_report_version",
  "single_run_report_revision",
  "pending_late_delivery_stopped",
  "late_delivery_eligible",
  "legacy_record",
  "retracted",
  "can_control",
  "can_download",
  "control_intents",
  "rejection_reasons",
  "deployment_profile",
  "residual_risks",
]);

const FILE_ENTRY_KEYS = new Set([
  "file_id",
  "name",
  "item",
  "category",
  "group_id",
  "source_execution_id",
  "source_attempt_seq",
  "content_digest",
  "logical_version",
  "file_version",
  "effective_at",
  "delivered_late",
  "target",
  "owner_readable",
  "visible",
  "downloadable",
  "invalidated",
  "historical_basis",
  "legacy_record",
  "compatibility_note",
]);

const GROUP_KEYS = new Set([
  "group_id",
  "category",
  "source_execution_id",
  "source_attempt_seq",
  "group_revision",
  "target",
  "effective_at",
  "delivered_late",
  "linked_late",
  "files",
  "compatibility_note",
  "scope_note",
]);

const CANDIDATE_KEYS = new Set([
  "candidate_id",
  "item",
  "source_execution_id",
  "status",
  "reason",
]);

const AXES_KEYS = new Set([
  "execution",
  "delivery",
  "service",
  "goal",
  "reproduction",
  "reuse",
]);

const REPRODUCTION_DIFF_KEYS = new Set([
  "promised_items",
  "provided_items",
  "missing_items",
  "substitutions",
  "incomplete",
]);

const CONTROL_INTENT_KEYS = new Set([
  "action",
  "source",
  "force_recompute",
  "reference_ids",
  "confirmation_id",
  "stop_late_delivery",
  "ambiguous",
  "clarification_required",
  "raw_conflicts",
]);

export type GenomeDeliveryAccessScope = "owner" | "delegated_file" | "denied";
export type GenomeDeliverySurface =
  "polling" | "stream" | "reconnect" | "download";
export type GenomeDeliveryCategory = "formal" | "supplemental";
export type GenomeDeliveryTarget = "bot" | "web";
export type GenomeDeliveryControlAction =
  "recompute" | "reference" | "confirm" | "stop_pending_late_delivery";
export type GenomeDeliveryControlSource = "parameter" | "natural_language";
export type GenomeDeliveryDeploymentProfile =
  (typeof GENOME_DELIVERY_DEPLOYMENT_PROFILES)[number];

export interface GenomeDeliveryAxes {
  execution: string;
  delivery: string;
  service: string;
  goal: string;
  reproduction: string;
  reuse: string;
}

export interface GenomeDeliveryFile {
  file_id: string;
  name: string;
  item: string;
  category: GenomeDeliveryCategory;
  group_id: string;
  source_execution_id: string;
  source_attempt_seq: number;
  content_digest: string;
  logical_version: number;
  file_version: number;
  effective_at: number | null;
  delivered_late: boolean;
  target: GenomeDeliveryTarget;
  owner_readable: boolean;
  visible: boolean;
  downloadable: boolean;
  invalidated: boolean;
  historical_basis: boolean;
  legacy_record: boolean;
  compatibility_note: string | null;
}

export interface GenomeDeliveryGroup {
  group_id: string;
  category: GenomeDeliveryCategory;
  source_execution_id: string;
  source_attempt_seq: number;
  group_revision: number;
  target: GenomeDeliveryTarget;
  effective_at: number | null;
  delivered_late: boolean;
  linked_late: boolean;
  files: GenomeDeliveryFile[];
  compatibility_note: string;
  scope_note: string;
}

export interface GenomeDeliveryCandidate {
  candidate_id: string;
  item: string;
  source_execution_id: string;
  status: string;
  reason: string;
}

export interface GenomeDeliveryReproductionDiff {
  promised_items: string[];
  provided_items: string[];
  missing_items: string[];
  substitutions: string[];
  incomplete: boolean;
}

export interface GenomeDeliveryControlIntent {
  action: GenomeDeliveryControlAction;
  source: GenomeDeliveryControlSource;
  force_recompute: boolean;
  reference_ids: string[];
  confirmation_id: string | null;
  stop_late_delivery: boolean;
  ambiguous: boolean;
  clarification_required: boolean;
  raw_conflicts: string[];
}

export interface GenomeDeliveryViewV2 {
  contract_name: typeof GENOME_DELIVERY_CONTRACT_NAME;
  contract_generation: typeof GENOME_DELIVERY_CONTRACT_GENERATION;
  contract_version: typeof GENOME_DELIVERY_CONTRACT_VERSION;
  contract_mode: "v2";
  authorized: boolean;
  access_scope: GenomeDeliveryAccessScope;
  surface: GenomeDeliverySurface;
  run_id: string;
  original_run_status: string;
  files: GenomeDeliveryFile[];
  formal_files: GenomeDeliveryFile[];
  formal_groups: GenomeDeliveryGroup[];
  supplements: GenomeDeliveryGroup[];
  formal_missing: string[];
  optional_missing: string[];
  candidates: GenomeDeliveryCandidate[];
  late: boolean;
  complete: boolean;
  actual_delivery_times: Record<string, number | null>;
  parent_deadline_utc: number | null;
  bot_ready: boolean;
  web_owner_readable: boolean;
  historical_service: string;
  service: string;
  current_goal_met: boolean;
  reusable: boolean;
  reusable_reason: string;
  axes: GenomeDeliveryAxes;
  historical_basis: string[];
  reproduction_diff: GenomeDeliveryReproductionDiff;
  current_work_report_version: number | null;
  single_run_report_revision: number;
  pending_late_delivery_stopped: boolean;
  late_delivery_eligible: boolean;
  legacy_record: boolean;
  retracted: boolean;
  can_control: boolean;
  can_download: boolean;
  control_intents: GenomeDeliveryControlIntent[];
  rejection_reasons: string[];
  deployment_profile?: GenomeDeliveryDeploymentProfile;
  residual_risks?: string[];
}

export interface GenomeDeliveryViewLegacyReadonly {
  contract_version: string;
  contract_mode: "legacy_readonly";
  authorized: boolean;
  run_id: string;
  status: string;
  service: string;
  complete: boolean;
  formal_missing: string[];
  reusable: false;
  rejection_reasons: string[];
}

export type GenomeDeliveryView =
  GenomeDeliveryViewV2 | GenomeDeliveryViewLegacyReadonly;

export type GenomeDeliveryDecodeResult<T> =
  { ok: true; value: T } | { ok: false; reason: string };

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return (
    typeof value === "object" &&
    value !== null &&
    !Array.isArray(value) &&
    Object.prototype.toString.call(value) === "[object Object]"
  );
}

function hasForbiddenPrivateKey(value: unknown, depth = 0): boolean {
  if (depth > 32) return true;
  if (Array.isArray(value)) {
    return value.some((item) => hasForbiddenPrivateKey(item, depth + 1));
  }
  if (!isPlainRecord(value)) return false;
  for (const [key, child] of Object.entries(value)) {
    if (FORBIDDEN_PRIVATE_KEY_SET.has(key.trim().toLowerCase())) {
      return true;
    }
    if (hasForbiddenPrivateKey(child, depth + 1)) {
      return true;
    }
  }
  return false;
}

export function mentionsForbiddenGenomeDeliveryKey(text: string): boolean {
  const lower = text.toLowerCase();
  for (const key of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
    if (lower.includes(key)) {
      return true;
    }
  }
  return false;
}

function hasDisallowedControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code === 0 || code === 9 || code === 10 || code === 13) {
      return true;
    }
  }
  return false;
}

function decodeResidualRisks(
  raw: unknown
): GenomeDeliveryDecodeResult<string[]> {
  if (!Array.isArray(raw) || raw.length > MAX_RESIDUAL_RISKS) {
    return { ok: false, reason: "invalid_residual_risks" };
  }
  const out: string[] = [];
  for (const item of raw) {
    if (typeof item !== "string") {
      return { ok: false, reason: "invalid_residual_risks" };
    }
    const trimmed = item.trim();
    if (
      trimmed.length === 0 ||
      [...trimmed].length > MAX_RESIDUAL_RISK_LEN ||
      hasDisallowedControlChar(item)
    ) {
      return { ok: false, reason: "invalid_residual_risks" };
    }
    if (mentionsForbiddenGenomeDeliveryKey(item)) {
      return { ok: false, reason: "forbidden_private_field" };
    }
    out.push(item);
  }
  return { ok: true, value: out };
}

function nonEmptyString(value: unknown): string | null {
  return typeof value === "string" && value.trim().length > 0 ? value : null;
}

function stringOrEmpty(value: unknown): string | null {
  return typeof value === "string" ? value : null;
}

function nullableString(value: unknown): string | null | undefined {
  if (value === null) return null;
  return typeof value === "string" ? value : undefined;
}

function safeInt(value: unknown, minimum = 0): number | null {
  return typeof value === "number" &&
    Number.isSafeInteger(value) &&
    value >= minimum
    ? value
    : null;
}

function nullableInt(value: unknown, minimum = 0): number | null | undefined {
  if (value === null) return null;
  const parsed = safeInt(value, minimum);
  return parsed === null ? undefined : parsed;
}

function stringArray(value: unknown): string[] | null {
  if (!Array.isArray(value)) return null;
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== "string") return null;
    out.push(item);
  }
  return out;
}

function hasOnlyAllowedKeys(
  record: Record<string, unknown>,
  allowed: ReadonlySet<string>
): boolean {
  return Object.keys(record).every((key) => allowed.has(key));
}

function decodeFileEntry(
  raw: unknown,
  expectedCategory: GenomeDeliveryCategory
): GenomeDeliveryDecodeResult<GenomeDeliveryFile> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, FILE_ENTRY_KEYS)) {
    return { ok: false, reason: "invalid_file_entry" };
  }
  const fileId = nonEmptyString(raw.file_id);
  const name = nonEmptyString(raw.name);
  const item = nonEmptyString(raw.item);
  const category = nonEmptyString(raw.category);
  const groupId = nonEmptyString(raw.group_id);
  const sourceExecutionId = nonEmptyString(raw.source_execution_id);
  const sourceAttemptSeq = safeInt(raw.source_attempt_seq, 0);
  const contentDigest = stringOrEmpty(raw.content_digest);
  const logicalVersion = safeInt(raw.logical_version, 1);
  const fileVersion = safeInt(raw.file_version, 1);
  const effectiveAt = nullableInt(raw.effective_at, 0);
  const target = nonEmptyString(raw.target);
  const compatibilityNote = nullableString(raw.compatibility_note);

  if (category !== expectedCategory) {
    return {
      ok: false,
      reason:
        expectedCategory === "formal"
          ? "merged_formal_and_supplemental"
          : "formal_in_supplements",
    };
  }
  if (
    !fileId ||
    !name ||
    !item ||
    !groupId ||
    !sourceExecutionId ||
    sourceAttemptSeq === null ||
    contentDigest === null ||
    logicalVersion === null ||
    fileVersion === null ||
    effectiveAt === undefined ||
    !target ||
    !TARGETS.has(target) ||
    compatibilityNote === undefined ||
    typeof raw.delivered_late !== "boolean" ||
    typeof raw.owner_readable !== "boolean" ||
    typeof raw.visible !== "boolean" ||
    typeof raw.downloadable !== "boolean" ||
    typeof raw.invalidated !== "boolean" ||
    typeof raw.historical_basis !== "boolean" ||
    typeof raw.legacy_record !== "boolean"
  ) {
    return { ok: false, reason: "invalid_file_entry" };
  }
  return {
    ok: true,
    value: {
      file_id: fileId,
      name,
      item,
      category: expectedCategory,
      group_id: groupId,
      source_execution_id: sourceExecutionId,
      source_attempt_seq: sourceAttemptSeq,
      content_digest: contentDigest,
      logical_version: logicalVersion,
      file_version: fileVersion,
      effective_at: effectiveAt,
      delivered_late: raw.delivered_late,
      target: target as GenomeDeliveryTarget,
      owner_readable: raw.owner_readable,
      visible: raw.visible,
      downloadable: raw.downloadable,
      invalidated: raw.invalidated,
      historical_basis: raw.historical_basis,
      legacy_record: raw.legacy_record,
      compatibility_note: compatibilityNote,
    },
  };
}

function decodeGroup(
  raw: unknown,
  expectedCategory: GenomeDeliveryCategory
): GenomeDeliveryDecodeResult<GenomeDeliveryGroup> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, GROUP_KEYS)) {
    return { ok: false, reason: "invalid_group" };
  }
  const groupId = nonEmptyString(raw.group_id);
  const category = nonEmptyString(raw.category);
  const sourceExecutionId = nonEmptyString(raw.source_execution_id);
  const sourceAttemptSeq = safeInt(raw.source_attempt_seq, 0);
  const groupRevision = safeInt(raw.group_revision, 1);
  const target = nonEmptyString(raw.target);
  const effectiveAt = nullableInt(raw.effective_at, 0);
  const compatibilityNote = stringOrEmpty(raw.compatibility_note);
  const scopeNote = stringOrEmpty(raw.scope_note);

  if (category !== expectedCategory) {
    return {
      ok: false,
      reason:
        expectedCategory === "formal"
          ? "supplemental_in_formal_groups"
          : "formal_in_supplements",
    };
  }
  if (
    !groupId ||
    !sourceExecutionId ||
    sourceAttemptSeq === null ||
    groupRevision === null ||
    !target ||
    !TARGETS.has(target) ||
    effectiveAt === undefined ||
    compatibilityNote === null ||
    scopeNote === null ||
    typeof raw.delivered_late !== "boolean" ||
    typeof raw.linked_late !== "boolean" ||
    !Array.isArray(raw.files)
  ) {
    return { ok: false, reason: "invalid_group" };
  }
  const files: GenomeDeliveryFile[] = [];
  for (const item of raw.files) {
    const decoded = decodeFileEntry(item, expectedCategory);
    if (!decoded.ok) return decoded;
    files.push(decoded.value);
  }
  return {
    ok: true,
    value: {
      group_id: groupId,
      category: expectedCategory,
      source_execution_id: sourceExecutionId,
      source_attempt_seq: sourceAttemptSeq,
      group_revision: groupRevision,
      target: target as GenomeDeliveryTarget,
      effective_at: effectiveAt,
      delivered_late: raw.delivered_late,
      linked_late: raw.linked_late,
      files,
      compatibility_note: compatibilityNote,
      scope_note: scopeNote,
    },
  };
}

function decodeCandidate(
  raw: unknown
): GenomeDeliveryDecodeResult<GenomeDeliveryCandidate> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, CANDIDATE_KEYS)) {
    return { ok: false, reason: "invalid_candidate" };
  }
  const candidateId = nonEmptyString(raw.candidate_id);
  const item = nonEmptyString(raw.item);
  const sourceExecutionId = nonEmptyString(raw.source_execution_id);
  const status = nonEmptyString(raw.status);
  const reason = stringOrEmpty(raw.reason);
  if (
    !candidateId ||
    !item ||
    !sourceExecutionId ||
    !status ||
    reason === null
  ) {
    return { ok: false, reason: "invalid_candidate" };
  }
  return {
    ok: true,
    value: {
      candidate_id: candidateId,
      item,
      source_execution_id: sourceExecutionId,
      status,
      reason,
    },
  };
}

function decodeAxes(
  raw: unknown
): GenomeDeliveryDecodeResult<GenomeDeliveryAxes> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, AXES_KEYS)) {
    return { ok: false, reason: "invalid_axes" };
  }
  const execution = nonEmptyString(raw.execution);
  const delivery = nonEmptyString(raw.delivery);
  const service = nonEmptyString(raw.service);
  const goal = nonEmptyString(raw.goal);
  const reproduction = nonEmptyString(raw.reproduction);
  const reuse = nonEmptyString(raw.reuse);
  if (!execution || !delivery || !service || !goal || !reproduction || !reuse) {
    return { ok: false, reason: "invalid_axes" };
  }
  return {
    ok: true,
    value: { execution, delivery, service, goal, reproduction, reuse },
  };
}

function decodeReproductionDiff(
  raw: unknown
): GenomeDeliveryDecodeResult<GenomeDeliveryReproductionDiff> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, REPRODUCTION_DIFF_KEYS)) {
    return { ok: false, reason: "invalid_reproduction_diff" };
  }
  const promised = stringArray(raw.promised_items);
  const provided = stringArray(raw.provided_items);
  const missing = stringArray(raw.missing_items);
  const substitutions = stringArray(raw.substitutions);
  if (
    !promised ||
    !provided ||
    !missing ||
    !substitutions ||
    typeof raw.incomplete !== "boolean"
  ) {
    return { ok: false, reason: "invalid_reproduction_diff" };
  }
  return {
    ok: true,
    value: {
      promised_items: promised,
      provided_items: provided,
      missing_items: missing,
      substitutions,
      incomplete: raw.incomplete,
    },
  };
}

function decodeControlIntent(
  raw: unknown
): GenomeDeliveryDecodeResult<GenomeDeliveryControlIntent> {
  if (!isPlainRecord(raw) || !hasOnlyAllowedKeys(raw, CONTROL_INTENT_KEYS)) {
    return { ok: false, reason: "invalid_control_intent" };
  }
  const action = nonEmptyString(raw.action);
  const source = nonEmptyString(raw.source);
  const referenceIds = stringArray(raw.reference_ids);
  const confirmationId = nullableString(raw.confirmation_id);
  const rawConflicts = stringArray(raw.raw_conflicts);
  if (
    !action ||
    !CONTROL_ACTIONS.has(action) ||
    !source ||
    !CONTROL_SOURCES.has(source) ||
    typeof raw.force_recompute !== "boolean" ||
    !referenceIds ||
    confirmationId === undefined ||
    typeof raw.stop_late_delivery !== "boolean" ||
    typeof raw.ambiguous !== "boolean" ||
    typeof raw.clarification_required !== "boolean" ||
    !rawConflicts
  ) {
    return { ok: false, reason: "invalid_control_intent" };
  }
  return {
    ok: true,
    value: {
      action: action as GenomeDeliveryControlAction,
      source: source as GenomeDeliveryControlSource,
      force_recompute: raw.force_recompute,
      reference_ids: referenceIds,
      confirmation_id: confirmationId,
      stop_late_delivery: raw.stop_late_delivery,
      ambiguous: raw.ambiguous,
      clarification_required: raw.clarification_required,
      raw_conflicts: rawConflicts,
    },
  };
}

function decodeLegacyReadonly(
  record: Record<string, unknown>
): GenomeDeliveryDecodeResult<GenomeDeliveryViewLegacyReadonly> {
  if (
    !hasOnlyAllowedKeys(record, LEGACY_READONLY_KEYS) ||
    Object.keys(record).length !== LEGACY_READONLY_KEYS.size
  ) {
    return { ok: false, reason: "invalid_legacy_readonly_shape" };
  }
  const contractVersion = nonEmptyString(record.contract_version);
  const runId = stringOrEmpty(record.run_id);
  const status = nonEmptyString(record.status);
  const service = nonEmptyString(record.service);
  const formalMissing = stringArray(record.formal_missing);
  const rejectionReasons = stringArray(record.rejection_reasons);
  if (
    !contractVersion ||
    typeof record.authorized !== "boolean" ||
    runId === null ||
    !status ||
    !service ||
    typeof record.complete !== "boolean" ||
    !formalMissing ||
    typeof record.reusable !== "boolean" ||
    !rejectionReasons
  ) {
    return { ok: false, reason: "invalid_legacy_readonly_fields" };
  }
  if (record.reusable !== false) {
    return { ok: false, reason: "legacy_readonly_reusable_forbidden" };
  }
  if (formalMissing.length > 0 && record.complete) {
    return { ok: false, reason: "formal_missing_marked_complete" };
  }
  return {
    ok: true,
    value: {
      contract_version: contractVersion,
      contract_mode: "legacy_readonly",
      authorized: record.authorized,
      run_id: runId,
      status,
      service,
      complete: record.complete,
      formal_missing: formalMissing,
      reusable: false,
      rejection_reasons: rejectionReasons,
    },
  };
}

function decodeV2(
  record: Record<string, unknown>
): GenomeDeliveryDecodeResult<GenomeDeliveryViewV2> {
  if (!hasOnlyAllowedKeys(record, V2_KEYS)) {
    return { ok: false, reason: "unknown_v2_delivery_field" };
  }
  if (
    record.contract_name !== GENOME_DELIVERY_CONTRACT_NAME ||
    record.contract_generation !== GENOME_DELIVERY_CONTRACT_GENERATION ||
    record.contract_version !== GENOME_DELIVERY_CONTRACT_VERSION
  ) {
    return { ok: false, reason: "invalid_v2_contract_header" };
  }
  const accessScope = nonEmptyString(record.access_scope);
  const surface = nonEmptyString(record.surface);
  const runId = stringOrEmpty(record.run_id);
  const originalRunStatus = nonEmptyString(record.original_run_status);
  const historicalService = nonEmptyString(record.historical_service);
  const service = nonEmptyString(record.service);
  const reusableReason = stringOrEmpty(record.reusable_reason);
  const formalMissing = stringArray(record.formal_missing);
  const optionalMissing = stringArray(record.optional_missing);
  const historicalBasis = stringArray(record.historical_basis);
  const rejectionReasons = stringArray(record.rejection_reasons);
  const parentDeadlineUtc = nullableInt(record.parent_deadline_utc, 0);
  const currentWorkReportVersion = nullableInt(
    record.current_work_report_version,
    0
  );
  const singleRunReportRevision = safeInt(record.single_run_report_revision, 0);

  if (
    typeof record.authorized !== "boolean" ||
    !accessScope ||
    !ACCESS_SCOPES.has(accessScope) ||
    !surface ||
    !SURFACES.has(surface) ||
    runId === null ||
    !originalRunStatus ||
    !historicalService ||
    !service ||
    reusableReason === null ||
    !formalMissing ||
    !optionalMissing ||
    !historicalBasis ||
    !rejectionReasons ||
    parentDeadlineUtc === undefined ||
    currentWorkReportVersion === undefined ||
    singleRunReportRevision === null ||
    typeof record.late !== "boolean" ||
    typeof record.complete !== "boolean" ||
    typeof record.bot_ready !== "boolean" ||
    typeof record.web_owner_readable !== "boolean" ||
    typeof record.current_goal_met !== "boolean" ||
    typeof record.reusable !== "boolean" ||
    typeof record.pending_late_delivery_stopped !== "boolean" ||
    typeof record.late_delivery_eligible !== "boolean" ||
    typeof record.legacy_record !== "boolean" ||
    typeof record.retracted !== "boolean" ||
    typeof record.can_control !== "boolean" ||
    typeof record.can_download !== "boolean" ||
    !Array.isArray(record.files) ||
    !Array.isArray(record.formal_files) ||
    !Array.isArray(record.formal_groups) ||
    !Array.isArray(record.supplements) ||
    !Array.isArray(record.candidates) ||
    !Array.isArray(record.control_intents) ||
    !isPlainRecord(record.actual_delivery_times)
  ) {
    return { ok: false, reason: "invalid_v2_delivery_fields" };
  }

  const axes = decodeAxes(record.axes);
  if (!axes.ok) return axes;
  const reproductionDiff = decodeReproductionDiff(record.reproduction_diff);
  if (!reproductionDiff.ok) return reproductionDiff;

  const actualDeliveryTimes: Record<string, number | null> = {};
  for (const [groupKey, ts] of Object.entries(record.actual_delivery_times)) {
    const parsed = nullableInt(ts, 0);
    if (parsed === undefined) {
      return { ok: false, reason: "invalid_actual_delivery_times" };
    }
    actualDeliveryTimes[groupKey] = parsed;
  }

  const files: GenomeDeliveryFile[] = [];
  for (const raw of record.files) {
    const decoded = decodeFileEntry(raw, "formal");
    if (!decoded.ok) return decoded;
    files.push(decoded.value);
  }
  const formalFiles: GenomeDeliveryFile[] = [];
  for (const raw of record.formal_files) {
    const decoded = decodeFileEntry(raw, "formal");
    if (!decoded.ok) return decoded;
    formalFiles.push(decoded.value);
  }
  const formalGroups: GenomeDeliveryGroup[] = [];
  for (const raw of record.formal_groups) {
    const decoded = decodeGroup(raw, "formal");
    if (!decoded.ok) return decoded;
    formalGroups.push(decoded.value);
  }
  const supplements: GenomeDeliveryGroup[] = [];
  for (const raw of record.supplements) {
    const decoded = decodeGroup(raw, "supplemental");
    if (!decoded.ok) return decoded;
    supplements.push(decoded.value);
  }
  const candidates: GenomeDeliveryCandidate[] = [];
  for (const raw of record.candidates) {
    const decoded = decodeCandidate(raw);
    if (!decoded.ok) return decoded;
    candidates.push(decoded.value);
  }
  const controlIntents: GenomeDeliveryControlIntent[] = [];
  for (const raw of record.control_intents) {
    const decoded = decodeControlIntent(raw);
    if (!decoded.ok) return decoded;
    controlIntents.push(decoded.value);
  }

  let deploymentProfile: GenomeDeliveryDeploymentProfile | undefined;
  if (record.deployment_profile !== undefined) {
    if (
      typeof record.deployment_profile !== "string" ||
      !DEPLOYMENT_PROFILES.has(record.deployment_profile)
    ) {
      return { ok: false, reason: "invalid_deployment_profile" };
    }
    deploymentProfile =
      record.deployment_profile as GenomeDeliveryDeploymentProfile;
  }

  let residualRisks: string[] | undefined;
  if (record.residual_risks !== undefined) {
    const decodedRisks = decodeResidualRisks(record.residual_risks);
    if (!decodedRisks.ok) return decodedRisks;
    residualRisks = decodedRisks.value;
  }

  // Anti-conflation: Bot readiness without Web owner readback never maps to Web success or complete.
  if (record.bot_ready && !record.web_owner_readable) {
    if (service === "success" || axes.value.service === "success") {
      return { ok: false, reason: "bot_completion_mapped_to_web_success" };
    }
    if (record.complete) {
      return { ok: false, reason: "bot_completion_marked_complete" };
    }
  }

  // Anti-conflation: Missing formal deliverables can never be complete (even with supplements).
  if (formalMissing.length > 0 && record.complete) {
    return {
      ok: false,
      reason:
        supplements.length > 0
          ? "supplemental_filled_formal_gap"
          : "formal_missing_marked_complete",
    };
  }

  // Anti-conflation: Pre-isolation legacy records are never reusable.
  if (record.legacy_record && record.reusable) {
    return { ok: false, reason: "legacy_record_marked_reusable" };
  }

  // Surface/actor isolation invariants.
  if (!record.authorized || accessScope === "denied") {
    if (
      record.authorized ||
      accessScope !== "denied" ||
      files.length > 0 ||
      formalFiles.length > 0 ||
      formalGroups.length > 0 ||
      supplements.length > 0 ||
      candidates.length > 0 ||
      record.can_control ||
      record.can_download ||
      deploymentProfile !== undefined ||
      residualRisks !== undefined
    ) {
      return { ok: false, reason: "denied_scope_leaked_data" };
    }
  }
  if (
    accessScope === "delegated_file" &&
    (candidates.length > 0 || record.can_control)
  ) {
    return { ok: false, reason: "delegated_scope_leaked_privileges" };
  }

  return {
    ok: true,
    value: {
      contract_name: GENOME_DELIVERY_CONTRACT_NAME,
      contract_generation: GENOME_DELIVERY_CONTRACT_GENERATION,
      contract_version: GENOME_DELIVERY_CONTRACT_VERSION,
      contract_mode: "v2",
      authorized: record.authorized,
      access_scope: accessScope as GenomeDeliveryAccessScope,
      surface: surface as GenomeDeliverySurface,
      run_id: runId,
      original_run_status: originalRunStatus,
      files,
      formal_files: formalFiles,
      formal_groups: formalGroups,
      supplements,
      formal_missing: formalMissing,
      optional_missing: optionalMissing,
      candidates,
      late: record.late,
      complete: record.complete,
      actual_delivery_times: actualDeliveryTimes,
      parent_deadline_utc: parentDeadlineUtc,
      bot_ready: record.bot_ready,
      web_owner_readable: record.web_owner_readable,
      historical_service: historicalService,
      service,
      current_goal_met: record.current_goal_met,
      reusable: record.reusable,
      reusable_reason: reusableReason,
      axes: axes.value,
      historical_basis: historicalBasis,
      reproduction_diff: reproductionDiff.value,
      current_work_report_version: currentWorkReportVersion,
      single_run_report_revision: singleRunReportRevision,
      pending_late_delivery_stopped: record.pending_late_delivery_stopped,
      late_delivery_eligible: record.late_delivery_eligible,
      legacy_record: record.legacy_record,
      retracted: record.retracted,
      can_control: record.can_control,
      can_download: record.can_download,
      control_intents: controlIntents,
      rejection_reasons: rejectionReasons,
      ...(deploymentProfile === undefined
        ? {}
        : { deployment_profile: deploymentProfile }),
      ...(residualRisks === undefined ? {} : { residual_risks: residualRisks }),
    },
  };
}

/**
 * Strictly decode one genome-delivery wire payload (`v2` or `legacy_readonly`),
 * failing closed on any of the 25 forbidden private keys or anti-conflation
 * invariant violations.
 */
export function decodeGenomeDeliveryView(
  value: unknown
): GenomeDeliveryDecodeResult<GenomeDeliveryView> {
  if (!isPlainRecord(value)) {
    return { ok: false, reason: "invalid_delivery_view" };
  }
  if (hasForbiddenPrivateKey(value)) {
    return { ok: false, reason: "forbidden_private_field" };
  }
  if (value.contract_mode === "legacy_readonly") {
    return decodeLegacyReadonly(value);
  }
  if (value.contract_mode === "v2") {
    return decodeV2(value);
  }
  return { ok: false, reason: "invalid_contract_mode" };
}
