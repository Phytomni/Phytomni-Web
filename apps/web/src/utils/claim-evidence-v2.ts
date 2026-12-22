export type C3DecodeResult<T> =
  | { ok: true; value: T }
  | { ok: false; reason: "invalid_format" | "identifier_conflict" };

export interface AnswerIdentityV2 {
  kind: "v2";
  execution_id: string;
  message_id: string;
  output_revision: number;
  answer_sha256: string;
}

export interface AnswerIdentityNonV2 {
  kind: "non_v2";
  answer_id: string;
  answer_sha256: string;
}

export type AnswerIdentity = AnswerIdentityV2 | AnswerIdentityNonV2;

export type VersionSource = "upstream" | "content_hash";
export type InventoryStatus = "complete" | "incomplete" | "not_collected";
export type VerificationStatus =
  "not_requested" | "running" | "complete" | "incomplete";
export type ClaimCheckStatus =
  | "not_requested"
  | "out_of_scope"
  | "running"
  | "complete"
  | "incomplete"
  | "no_checkable_material";
export type ClaimRelationV2 =
  "supports" | "contradicts" | "related_only" | "unsupported";
export type OriginalCitationRelation =
  "supports" | "contradicts" | "related_only";
export type OriginalCitationAccessibility =
  "accessible" | "inaccessible" | "unattempted" | "transient_failure";
export type SourceScope =
  "original_citation" | "same_round_other" | "supplement";
export type MaterialType =
  | "paper"
  | "preprint"
  | "patent"
  | "book"
  | "database_annotation"
  | "uploaded_document";
export type SourceChannel = "retrieval" | "upload" | "database" | "supplement";
export type AcquisitionScope = "full_text" | "excerpt" | "metadata_only";
export type VerificationOrigin = "auto_suggested" | "human_verified";
export type RecordKind = "initial" | "supplement" | "recheck";
export type DeliveryState = "inline" | "reference" | "unavailable";

export interface MaterialSummaryEntry {
  doc_id: string;
  version: string | null;
  version_source: VersionSource | null;
  version_byte_length: number | null;
  material_type: MaterialType;
  source_channels: SourceChannel[];
  acquisition_scope: AcquisitionScope;
}

export interface CandidateLocator {
  doc_id: string;
  version: string | null;
  version_source: VersionSource | null;
  version_byte_length: number | null;
  locator: string;
  status: "candidate" | "unverified";
}

export interface OriginalCitationCheck {
  citation_ref: string;
  doc_id: string;
  version: string | null;
  version_source: VersionSource | null;
  version_byte_length: number | null;
  accessibility: OriginalCitationAccessibility;
  inaccessible_reason: string | null;
  relation: OriginalCitationRelation | null;
}

export interface ClaimOccurrence {
  occurrence_id: string;
  quote: string;
  context: string;
  start: number;
  end: number;
  section_id: string | null;
  candidate_locators: CandidateLocator[];
  original_citations: OriginalCitationCheck[];
}

export interface ParentClaimBinding {
  parent_claim_id: string;
  selected_occurrence_ids: string[];
  answer_sha256: string;
}

export interface ClaimInventoryItem {
  claim_id: string;
  text: string;
  qualifiers: string[];
  in_target_scope: boolean;
  scope_status: "in_scope" | "out_of_scope";
  check_status: ClaimCheckStatus;
  has_conflict: boolean;
  incomplete_reason: string | null;
  parent_binding: ParentClaimBinding | null;
  occurrences: ClaimOccurrence[];
}

export interface EvidenceAssociation {
  occurrence_id: string | null;
  source_scope: SourceScope;
}

export interface ClaimEvidenceRow {
  claim_id: string;
  text: string;
  doc_id: string | null;
  version: string | null;
  version_source: VersionSource | null;
  version_byte_length: number | null;
  locator: string | null;
  relation: ClaimRelationV2;
  snippet: string | null;
  doc_title: string | null;
  verification_origin: VerificationOrigin | null;
  associations: EvidenceAssociation[];
}

export interface EvidenceBundle {
  schema_version: 2;
  answer_identity: AnswerIdentity;
  verification_id: string;
  record_kind: RecordKind;
  parent_verification_id: string | null;
  scope_summary: string;
  inventory_status: InventoryStatus;
  verification_status: VerificationStatus;
  incomplete_reason: string | null;
  claim_count: number;
  row_count: number;
  material_summary: MaterialSummaryEntry[];
  claim_inventory: ClaimInventoryItem[];
  claim_evidence: ClaimEvidenceRow[];
}

export interface EvidenceRef {
  kind: "artifact";
  id: string;
  artifact_type: "claim_evidence";
  schema_version: 2;
  answer_identity: AnswerIdentity;
  verification_id: string;
  view_id: string;
  claim_count: number;
  row_count: number;
  size_bytes: number;
  content_sha256: string;
}

export interface InlineTransportMetadata {
  size_bytes: number;
  content_sha256: string;
  claim_count: number;
  row_count: number;
  view_id: string;
}

export interface ClaimEvidenceDeliveryEnvelope {
  schema_version: 2;
  delivery_state: DeliveryState;
  bundle: EvidenceBundle | null;
  transport_metadata: InlineTransportMetadata | null;
  claim_evidence_ref: EvidenceRef | null;
  unavailable_reason: string | null;
}

export interface LegacyUncollectedEnvelope {
  status: "unverified";
  reason: "legacy_not_collected";
  answer_identity: AnswerIdentity;
  source_schema_version: 1 | null;
}

export interface VerificationTargets {
  section_ids: string[];
  quotes: string[];
  claim_ids: string[];
}

export interface VerificationRequest {
  request_kind: "initial" | "recheck";
  mode?: "auto" | "all" | "selected" | null;
  targets?: VerificationTargets | null;
  supplement?: boolean | null;
  recheck_of?: string | null;
}

export interface EvidencePage<
  T extends ClaimInventoryItem | ClaimEvidenceRow =
    ClaimInventoryItem | ClaimEvidenceRow,
> {
  schema_version: 2;
  view: "inventory" | "detail";
  claim_id: string | null;
  answer_identity: AnswerIdentity;
  verification_id: string;
  content_sha256: string;
  view_id: string;
  offset: number;
  limit: number;
  total: number;
  items: T[];
  next_cursor: string | null;
  page_sha256: string;
}

export interface ViewRenewalResult {
  schema_version: 2;
  verification_id: string;
  claim_evidence_ref: EvidenceRef;
  redacted_material_count: number;
  missing_material_reasons: string[];
}

export interface ReviewVerificationBinding {
  schema_version: 2;
  answer_identity: AnswerIdentity;
  verification_id: string;
  answer_sha256: string;
  delivery_state: DeliveryState;
  claim_evidence_ref: EvidenceRef | null;
  unavailable_reason: string | null;
  verification_status: VerificationStatus;
  incomplete_reason: string | null;
}

export interface C3MessageClaimEvidenceRecord {
  schema_version: 2;
  output_revision: number;
  answer_sha256: string;
  delivery_state: "reference" | "unavailable";
  claim_evidence_ref?: EvidenceRef;
  unavailable_reason?: string;
}

export interface DraftApprovalBinding {
  expected_answer_sha256: string;
  expected_verification_id: string | null;
  expected_draft_revision: number;
  verification_gap: string | null;
  approval_scope: "text_only";
}

export interface DraftVerificationContext {
  draftRevision: number;
  answerSha256: string;
  verificationBinding?: ReviewVerificationBinding | null;
  verificationGap?: string | null;
}

const SAFE_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;
const SHA256_PATTERN = /^[a-f0-9]{64}$/;
const LEGACY_ALIASES = new Set([
  "claim_text",
  "doc_version",
  "claims",
  "evidence_excerpt",
]);
const VERSION_SOURCES = new Set<VersionSource>(["upstream", "content_hash"]);
const INVENTORY_STATUSES = new Set<InventoryStatus>([
  "complete",
  "incomplete",
  "not_collected",
]);
const VERIFICATION_STATUSES = new Set<VerificationStatus>([
  "not_requested",
  "running",
  "complete",
  "incomplete",
]);
const CHECK_STATUSES = new Set<ClaimCheckStatus>([
  "not_requested",
  "out_of_scope",
  "running",
  "complete",
  "incomplete",
  "no_checkable_material",
]);
const CLAIM_RELATIONS_V2 = new Set<ClaimRelationV2>([
  "supports",
  "contradicts",
  "related_only",
  "unsupported",
]);
const ORIGINAL_RELATIONS = new Set<OriginalCitationRelation>([
  "supports",
  "contradicts",
  "related_only",
]);
const ACCESSIBILITIES = new Set<OriginalCitationAccessibility>([
  "accessible",
  "inaccessible",
  "unattempted",
  "transient_failure",
]);
const SOURCE_SCOPES = new Set<SourceScope>([
  "original_citation",
  "same_round_other",
  "supplement",
]);
const MATERIAL_TYPES = new Set<MaterialType>([
  "paper",
  "preprint",
  "patent",
  "book",
  "database_annotation",
  "uploaded_document",
]);
const SOURCE_CHANNELS = new Set<SourceChannel>([
  "retrieval",
  "upload",
  "database",
  "supplement",
]);
const ACQUISITION_SCOPES = new Set<AcquisitionScope>([
  "full_text",
  "excerpt",
  "metadata_only",
]);
const VERIFICATION_ORIGINS = new Set<VerificationOrigin>([
  "auto_suggested",
  "human_verified",
]);
const RECORD_KINDS = new Set<RecordKind>(["initial", "supplement", "recheck"]);
const DELIVERY_STATES = new Set<DeliveryState>([
  "inline",
  "reference",
  "unavailable",
]);
const FORBIDDEN_PUBLIC_PATTERNS = [
  /https?:\/\//i,
  /\bbearer\s+[a-z0-9._~+/=-]+/i,
  /\b(password|passwd|api[_-]?key|secret|token)\s*[:=]/i,
  /\b[a-z]:[\\/]/i,
  /(^|[^a-z0-9._-])\/(?:[a-z0-9._-]+\/)+[a-z0-9._-]+/i,
  /\b(?:javascript|vbscript|data|file):/i,
];

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasOwn(record: Record<string, unknown>, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(record, key);
}

function hasOnlyKeys(
  record: Record<string, unknown>,
  allowed: readonly string[],
  required: readonly string[]
): boolean {
  const keys = Object.keys(record);
  if (keys.some((key) => LEGACY_ALIASES.has(key) || !allowed.includes(key))) {
    return false;
  }
  return required.every((key) => hasOwn(record, key));
}

function isNonEmptyString(
  value: unknown,
  maxCodePoints = Number.POSITIVE_INFINITY
): value is string {
  if (typeof value !== "string" || value.trim().length === 0) return false;
  if (value.includes("\u0000")) return false;
  return [...value].length <= maxCodePoints;
}

function isNullableString(
  value: unknown,
  maxCodePoints = Number.POSITIVE_INFINITY
): value is string | null {
  return value === null || isNonEmptyString(value, maxCodePoints);
}

function isSafeInt(value: unknown, minimum = 0): value is number {
  return (
    typeof value === "number" && Number.isSafeInteger(value) && value >= minimum
  );
}

function isSafeId(value: unknown): value is string {
  return typeof value === "string" && SAFE_ID_PATTERN.test(value);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && SHA256_PATTERN.test(value);
}

export function isSafeClaimEvidencePublicString(value: string): boolean {
  return (
    !value.includes("\u0000") &&
    !FORBIDDEN_PUBLIC_PATTERNS.some((pattern) => pattern.test(value))
  );
}

function fail(
  reason: "invalid_format" | "identifier_conflict" = "invalid_format"
): C3DecodeResult<never> {
  return { ok: false, reason };
}

function compareCodePoints(a: string, b: string): number {
  const left = Array.from(a, (ch) => ch.codePointAt(0) ?? 0);
  const right = Array.from(b, (ch) => ch.codePointAt(0) ?? 0);
  const limit = Math.min(left.length, right.length);
  for (let i = 0; i < limit; i += 1) {
    if (left[i] !== right[i]) return left[i] - right[i];
  }
  return left.length - right.length;
}

function escapeCanonicalString(value: string): string {
  let out = '"';
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = i + 1 < value.length ? value.charCodeAt(i + 1) : 0;
      if (next < 0xdc00 || next > 0xdfff) {
        throw new SyntaxError("Unpaired high surrogate in canonical JSON");
      }
      out += value[i] + value[i + 1];
      i += 1;
      continue;
    }
    if (code >= 0xdc00 && code <= 0xdfff) {
      throw new SyntaxError("Unpaired low surrogate in canonical JSON");
    }
    switch (code) {
      case 0x22:
        out += '\\"';
        break;
      case 0x5c:
        out += "\\\\";
        break;
      case 0x08:
        out += "\\b";
        break;
      case 0x0c:
        out += "\\f";
        break;
      case 0x0a:
        out += "\\n";
        break;
      case 0x0d:
        out += "\\r";
        break;
      case 0x09:
        out += "\\t";
        break;
      default:
        if (code < 0x20) {
          out += `\\u${code.toString(16).padStart(4, "0")}`;
        } else {
          out += value[i];
        }
    }
  }
  return out + '"';
}

const C3_MAX_JSON_DEPTH = 128;

interface C3NumberToken {
  readonly kind: "int" | "float";
  readonly raw: string;
  readonly value: number;
}

const C3_NUMBER_TOKEN = Symbol("C3NumberToken");
type C3AstNumber = { readonly [C3_NUMBER_TOKEN]: true } & C3NumberToken;

function isC3AstNumber(value: unknown): value is C3AstNumber {
  return (
    typeof value === "object" && value !== null && C3_NUMBER_TOKEN in value
  );
}

function formatCanonicalC3Float(f: number): string {
  if (!Number.isFinite(f)) {
    throw new SyntaxError("Non-finite float in canonical JSON");
  }
  if (f === 0) {
    return Object.is(f, -0) ? "-0.0" : "0.0";
  }
  let prefix = "";
  let abs = f;
  if (f < 0) {
    prefix = "-";
    abs = -f;
  }
  const sci = abs.toExponential();
  const eIdx = sci.indexOf("e");
  const mantissa = sci.slice(0, eIdx);
  const exp = Number.parseInt(sci.slice(eIdx + 1), 10);
  if (!Number.isInteger(exp)) {
    throw new SyntaxError(`Unexpected float exponent: ${sci}`);
  }
  if (exp < -4 || exp >= 16) {
    const sign = exp < 0 ? "-" : "+";
    const absExp = String(Math.abs(exp)).padStart(2, "0");
    return `${prefix}${mantissa}e${sign}${absExp}`;
  }
  const digits = mantissa.replace(".", "");
  if (exp < 0) {
    return `${prefix}0.${"0".repeat(-exp - 1)}${digits}`;
  }
  const intLen = exp + 1;
  if (intLen >= digits.length) {
    return `${prefix}${digits}${"0".repeat(intLen - digits.length)}.0`;
  }
  return `${prefix}${digits.slice(0, intLen)}.${digits.slice(intLen)}`;
}

/** Serialize JSON following S21 canonical bytes rules (UTF-8, code-point sorted keys, no HTML escaping). */
export function canonicalizeC3Json(value: unknown): string {
  if (value === null) return "null";
  if (typeof value === "boolean") return value ? "true" : "false";
  if (isC3AstNumber(value)) {
    return value.kind === "float"
      ? formatCanonicalC3Float(value.value)
      : value.raw;
  }
  if (typeof value === "number") {
    if (!Number.isFinite(value)) {
      throw new SyntaxError("Non-finite number in canonical JSON");
    }
    if (Object.is(value, -0)) return "-0.0";
    return Number.isInteger(value)
      ? String(value)
      : formatCanonicalC3Float(value);
  }
  if (typeof value === "string") {
    return escapeCanonicalString(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => canonicalizeC3Json(item)).join(",")}]`;
  }
  if (isPlainRecord(value)) {
    const keys = Object.keys(value).sort(compareCodePoints);
    return `{${keys
      .map(
        (key) =>
          `${escapeCanonicalString(key)}:${canonicalizeC3Json(value[key])}`
      )
      .join(",")}}`;
  }
  throw new SyntaxError("Unsupported value in canonical JSON");
}

function skipWhitespace(raw: string, pos: number): number {
  while (pos < raw.length) {
    const code = raw.charCodeAt(pos);
    if (code === 0x20 || code === 0x09 || code === 0x0a || code === 0x0d) {
      pos += 1;
    } else {
      break;
    }
  }
  return pos;
}

function parseJsonStringToken(
  raw: string,
  start: number
): { value: string; next: number } {
  let pos = start + 1;
  while (pos < raw.length) {
    const ch = raw[pos];
    if (ch === "\\") {
      pos += 2;
      continue;
    }
    if (ch === '"') {
      const slice = raw.slice(start, pos + 1);
      const parsed = JSON.parse(slice) as string;
      for (let i = 0; i < parsed.length; i += 1) {
        const code = parsed.charCodeAt(i);
        if (code >= 0xd800 && code <= 0xdbff) {
          const low = i + 1 < parsed.length ? parsed.charCodeAt(i + 1) : 0;
          if (low < 0xdc00 || low > 0xdfff) {
            throw new SyntaxError("Unpaired surrogate in JSON string");
          }
          i += 1;
        } else if (code >= 0xdc00 && code <= 0xdfff) {
          throw new SyntaxError("Unpaired surrogate in JSON string");
        }
      }
      return { value: parsed, next: pos + 1 };
    }
    if (ch.charCodeAt(0) < 0x20) {
      throw new SyntaxError("Unescaped control character in JSON string");
    }
    pos += 1;
  }
  throw new SyntaxError("Unterminated JSON string");
}

function parseStrictNumberToken(
  raw: string,
  start: number
): { token: C3AstNumber; next: number } {
  let pos = start;
  if (raw[pos] === "-") pos += 1;
  if (pos >= raw.length) throw new SyntaxError("Invalid JSON number");
  if (raw[pos] === "0") {
    pos += 1;
    if (pos < raw.length && raw[pos] >= "0" && raw[pos] <= "9") {
      throw new SyntaxError("Leading zero in JSON number");
    }
  } else if (raw[pos] >= "1" && raw[pos] <= "9") {
    while (pos < raw.length && raw[pos] >= "0" && raw[pos] <= "9") {
      pos += 1;
    }
  } else {
    throw new SyntaxError("Invalid JSON number");
  }
  let isFloat = false;
  if (raw[pos] === ".") {
    isFloat = true;
    pos += 1;
    if (pos >= raw.length || raw[pos] < "0" || raw[pos] > "9") {
      throw new SyntaxError("Invalid fractional part in JSON number");
    }
    while (pos < raw.length && raw[pos] >= "0" && raw[pos] <= "9") {
      pos += 1;
    }
  }
  if (raw[pos] === "e" || raw[pos] === "E") {
    isFloat = true;
    pos += 1;
    if (raw[pos] === "+" || raw[pos] === "-") pos += 1;
    if (pos >= raw.length || raw[pos] < "0" || raw[pos] > "9") {
      throw new SyntaxError("Invalid exponent in JSON number");
    }
    while (pos < raw.length && raw[pos] >= "0" && raw[pos] <= "9") {
      pos += 1;
    }
  }
  const lexeme = raw.slice(start, pos);
  const num = Number(lexeme);
  if (!Number.isFinite(num)) {
    throw new SyntaxError(`Non-finite or overflowing JSON number: ${lexeme}`);
  }
  if (!isFloat && !Number.isSafeInteger(num)) {
    throw new SyntaxError(`Unsafe integer precision loss: ${lexeme}`);
  }
  const normalizedInt = !isFloat && lexeme === "-0" ? "0" : lexeme;
  return {
    token: {
      [C3_NUMBER_TOKEN]: true,
      kind: isFloat ? "float" : "int",
      raw: normalizedInt,
      value: num,
    },
    next: pos,
  };
}

function parseStrictJsonAst(
  raw: string,
  start: number,
  depth: number,
  preserveNumbers: boolean
): { value: unknown; next: number } {
  if (depth > C3_MAX_JSON_DEPTH) {
    throw new SyntaxError("JSON nesting depth exceeds maximum");
  }
  let pos = skipWhitespace(raw, start);
  const ch = raw[pos];
  if (ch === "{") {
    pos = skipWhitespace(raw, pos + 1);
    const out: Record<string, unknown> = {};
    const seen = new Set<string>();
    if (raw[pos] === "}") return { value: out, next: pos + 1 };
    for (;;) {
      if (raw[pos] !== '"') throw new SyntaxError("Expected JSON object key");
      const key = parseJsonStringToken(raw, pos);
      if (seen.has(key.value)) {
        throw new SyntaxError(`Duplicate JSON key: ${key.value}`);
      }
      seen.add(key.value);
      pos = skipWhitespace(raw, key.next);
      if (raw[pos] !== ":") throw new SyntaxError("Expected colon");
      const child = parseStrictJsonAst(
        raw,
        pos + 1,
        depth + 1,
        preserveNumbers
      );
      out[key.value] = child.value;
      pos = skipWhitespace(raw, child.next);
      if (raw[pos] === "}") return { value: out, next: pos + 1 };
      if (raw[pos] !== ",") throw new SyntaxError("Expected comma");
      pos = skipWhitespace(raw, pos + 1);
    }
  }
  if (ch === "[") {
    pos = skipWhitespace(raw, pos + 1);
    const out: unknown[] = [];
    if (raw[pos] === "]") return { value: out, next: pos + 1 };
    for (;;) {
      const child = parseStrictJsonAst(raw, pos, depth + 1, preserveNumbers);
      out.push(child.value);
      pos = skipWhitespace(raw, child.next);
      if (raw[pos] === "]") return { value: out, next: pos + 1 };
      if (raw[pos] !== ",") throw new SyntaxError("Expected comma");
      pos = skipWhitespace(raw, pos + 1);
    }
  }
  if (ch === '"') {
    const str = parseJsonStringToken(raw, pos);
    return { value: str.value, next: str.next };
  }
  if (raw.startsWith("true", pos)) return { value: true, next: pos + 4 };
  if (raw.startsWith("false", pos)) return { value: false, next: pos + 5 };
  if (raw.startsWith("null", pos)) return { value: null, next: pos + 4 };
  const parsedNum = parseStrictNumberToken(raw, pos);
  return {
    value: preserveNumbers ? parsedNum.token : parsedNum.token.value,
    next: parsedNum.next,
  };
}

function parseStrictC3Root(raw: string, preserveNumbers: boolean): unknown {
  if (raw.length === 0 || raw.charCodeAt(0) === 0xfeff) {
    throw new SyntaxError("Empty or BOM-prefixed JSON");
  }
  const parsed = parseStrictJsonAst(raw, 0, 0, preserveNumbers);
  const end = skipWhitespace(raw, parsed.next);
  if (end !== raw.length) {
    throw new SyntaxError("Trailing JSON content");
  }
  return parsed.value;
}

/** Parse UTF-8 JSON strictly rejecting BOM, duplicate keys (incl. escaped), lone surrogates, excessive nesting, unsafe ints, and non-finite numbers. */
export function parseStrictC3Json(raw: string): unknown {
  return parseStrictC3Root(raw, false);
}

/** Parse raw strict JSON preserving int-vs-float lexemes and serialize to S21 canonical JSON. */
export function canonicalizeC3JsonFromRaw(raw: string): string {
  return canonicalizeC3Json(parseStrictC3Root(raw, true));
}

/** Canonicalize a raw strict JSON object omitting one top-level field (used for page_sha256). */
export function canonicalizeC3ObjectWithoutKeyFromRaw(
  raw: string,
  omittedKey: string
): string {
  const ast = parseStrictC3Root(raw, true);
  if (!isPlainRecord(ast)) {
    throw new SyntaxError("Expected JSON object");
  }
  const copy: Record<string, unknown> = { ...ast };
  delete copy[omittedKey];
  return canonicalizeC3Json(copy);
}

export async function sha256Hex(input: string | Uint8Array): Promise<string> {
  const bytes =
    typeof input === "string" ? new TextEncoder().encode(input) : input;
  const copy = new Uint8Array(bytes.byteLength);
  copy.set(bytes);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", copy.buffer);
  return Array.from(new Uint8Array(digest), (byte) =>
    byte.toString(16).padStart(2, "0")
  ).join("");
}

function validateVersionFields(
  version: unknown,
  versionSource: unknown,
  versionByteLength: unknown
):
  | {
      ok: true;
      value: {
        version: string | null;
        version_source: VersionSource | null;
        version_byte_length: number | null;
      };
    }
  | { ok: false } {
  if (version === null && versionSource === null) {
    if (versionByteLength !== null) return { ok: false };
    return {
      ok: true,
      value: {
        version: null,
        version_source: null,
        version_byte_length: null,
      },
    };
  }
  if (
    !isNonEmptyString(version, 256) ||
    typeof versionSource !== "string" ||
    !VERSION_SOURCES.has(versionSource as VersionSource)
  ) {
    return { ok: false };
  }
  if (versionSource === "content_hash") {
    if (!isSha256(version) || !isSafeInt(versionByteLength, 1)) {
      return { ok: false };
    }
    return {
      ok: true,
      value: {
        version,
        version_source: "content_hash",
        version_byte_length: versionByteLength,
      },
    };
  }
  if (versionByteLength !== null) return { ok: false };
  return {
    ok: true,
    value: {
      version,
      version_source: "upstream",
      version_byte_length: null,
    },
  };
}

export function decodeAnswerIdentity(
  value: unknown
): C3DecodeResult<AnswerIdentity> {
  if (!isPlainRecord(value)) return fail();
  if (value.kind === "v2") {
    const keys = [
      "kind",
      "execution_id",
      "message_id",
      "output_revision",
      "answer_sha256",
    ];
    if (
      !hasOnlyKeys(value, keys, keys) ||
      !isSafeId(value.execution_id) ||
      !isSafeId(value.message_id) ||
      !isSafeInt(value.output_revision, 0) ||
      !isSha256(value.answer_sha256)
    ) {
      return fail();
    }
    return {
      ok: true,
      value: {
        kind: "v2",
        execution_id: value.execution_id,
        message_id: value.message_id,
        output_revision: value.output_revision,
        answer_sha256: value.answer_sha256,
      },
    };
  }
  if (value.kind === "non_v2") {
    const keys = ["kind", "answer_id", "answer_sha256"];
    if (
      !hasOnlyKeys(value, keys, keys) ||
      !isSafeId(value.answer_id) ||
      !isSha256(value.answer_sha256)
    ) {
      return fail();
    }
    return {
      ok: true,
      value: {
        kind: "non_v2",
        answer_id: value.answer_id,
        answer_sha256: value.answer_sha256,
      },
    };
  }
  return fail();
}

export function answerIdentityEqual(
  left: AnswerIdentity,
  right: AnswerIdentity
): boolean {
  if (left.kind !== right.kind || left.answer_sha256 !== right.answer_sha256) {
    return false;
  }
  if (left.kind === "v2" && right.kind === "v2") {
    return (
      left.execution_id === right.execution_id &&
      left.message_id === right.message_id &&
      left.output_revision === right.output_revision
    );
  }
  if (left.kind === "non_v2" && right.kind === "non_v2") {
    return left.answer_id === right.answer_id;
  }
  return false;
}

export function decodeEvidenceRef(value: unknown): C3DecodeResult<EvidenceRef> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "kind",
    "id",
    "artifact_type",
    "schema_version",
    "answer_identity",
    "verification_id",
    "view_id",
    "claim_count",
    "row_count",
    "size_bytes",
    "content_sha256",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    value.kind !== "artifact" ||
    !isSafeId(value.id) ||
    value.artifact_type !== "claim_evidence" ||
    value.schema_version !== 2 ||
    !isSafeId(value.verification_id) ||
    !isSafeId(value.view_id) ||
    !isSafeInt(value.claim_count, 0) ||
    !isSafeInt(value.row_count, 0) ||
    !isSafeInt(value.size_bytes, 0) ||
    !isSha256(value.content_sha256)
  ) {
    return fail();
  }
  const identity = decodeAnswerIdentity(value.answer_identity);
  if (!identity.ok) return identity;
  return {
    ok: true,
    value: {
      kind: "artifact",
      id: value.id,
      artifact_type: "claim_evidence",
      schema_version: 2,
      answer_identity: identity.value,
      verification_id: value.verification_id,
      view_id: value.view_id,
      claim_count: value.claim_count,
      row_count: value.row_count,
      size_bytes: value.size_bytes,
      content_sha256: value.content_sha256,
    },
  };
}

function decodeOriginalCitationCheck(
  value: unknown
): C3DecodeResult<OriginalCitationCheck> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "citation_ref",
    "doc_id",
    "version",
    "version_source",
    "version_byte_length",
    "accessibility",
    "inaccessible_reason",
    "relation",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    !isNonEmptyString(value.citation_ref, 128) ||
    !isNonEmptyString(value.doc_id, 256) ||
    typeof value.accessibility !== "string" ||
    !ACCESSIBILITIES.has(
      value.accessibility as OriginalCitationAccessibility
    ) ||
    !isNullableString(value.inaccessible_reason)
  ) {
    return fail();
  }
  const version = validateVersionFields(
    value.version,
    value.version_source,
    value.version_byte_length
  );
  if (!version.ok) return fail();
  const accessibility = value.accessibility as OriginalCitationAccessibility;
  const relation = value.relation;
  if (
    relation !== null &&
    (typeof relation !== "string" ||
      !ORIGINAL_RELATIONS.has(relation as OriginalCitationRelation))
  ) {
    return fail();
  }
  if (accessibility === "inaccessible") {
    if (value.inaccessible_reason === null || relation !== null) return fail();
  } else if (accessibility === "accessible") {
    if (value.inaccessible_reason !== null) return fail();
  } else if (relation !== null) {
    return fail();
  }
  return {
    ok: true,
    value: {
      citation_ref: value.citation_ref,
      doc_id: value.doc_id,
      ...version.value,
      accessibility,
      inaccessible_reason: value.inaccessible_reason,
      relation: relation as OriginalCitationRelation | null,
    },
  };
}

function decodeCandidateLocator(
  value: unknown
): C3DecodeResult<CandidateLocator> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "doc_id",
    "version",
    "version_source",
    "version_byte_length",
    "locator",
  ];
  const allowed = [...required, "status"];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    !isNonEmptyString(value.doc_id, 256) ||
    !isNonEmptyString(value.locator, 512)
  ) {
    return fail();
  }
  const status = value.status ?? "candidate";
  if (status !== "candidate" && status !== "unverified") return fail();
  const version = validateVersionFields(
    value.version,
    value.version_source,
    value.version_byte_length
  );
  if (!version.ok) return fail();
  return {
    ok: true,
    value: {
      doc_id: value.doc_id,
      ...version.value,
      locator: value.locator,
      status,
    },
  };
}

function decodeClaimOccurrence(
  value: unknown
): C3DecodeResult<ClaimOccurrence> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "occurrence_id",
    "quote",
    "context",
    "start",
    "end",
    "section_id",
    "candidate_locators",
    "original_citations",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    !isSafeId(value.occurrence_id) ||
    !isNonEmptyString(value.quote) ||
    typeof value.context !== "string" ||
    !isSafeInt(value.start, 0) ||
    !isSafeInt(value.end, 1) ||
    value.end <= value.start ||
    !(value.section_id === null || isSafeId(value.section_id)) ||
    !Array.isArray(value.candidate_locators) ||
    !Array.isArray(value.original_citations)
  ) {
    return fail();
  }
  const contextChars = [...value.context];
  if (
    value.end > contextChars.length ||
    contextChars.slice(value.start, value.end).join("") !== value.quote
  ) {
    return fail();
  }
  const candidates: CandidateLocator[] = [];
  for (const rawCandidate of value.candidate_locators) {
    const decoded = decodeCandidateLocator(rawCandidate);
    if (!decoded.ok) return decoded;
    candidates.push(decoded.value);
  }
  const originalCitations: OriginalCitationCheck[] = [];
  for (const rawCitation of value.original_citations) {
    const decoded = decodeOriginalCitationCheck(rawCitation);
    if (!decoded.ok) return decoded;
    originalCitations.push(decoded.value);
  }
  return {
    ok: true,
    value: {
      occurrence_id: value.occurrence_id,
      quote: value.quote,
      context: value.context,
      start: value.start,
      end: value.end,
      section_id: value.section_id,
      candidate_locators: candidates,
      original_citations: originalCitations,
    },
  };
}

function decodeParentClaimBinding(
  value: unknown
): C3DecodeResult<ParentClaimBinding | null> {
  if (value === null || value === undefined) return { ok: true, value: null };
  if (!isPlainRecord(value)) return fail();
  const keys = ["parent_claim_id", "selected_occurrence_ids", "answer_sha256"];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    !isSafeId(value.parent_claim_id) ||
    !Array.isArray(value.selected_occurrence_ids) ||
    value.selected_occurrence_ids.length === 0 ||
    !value.selected_occurrence_ids.every(isSafeId) ||
    !isSha256(value.answer_sha256)
  ) {
    return fail();
  }
  const seenOccs = new Set<string>();
  for (const occId of value.selected_occurrence_ids) {
    if (seenOccs.has(occId)) return fail("identifier_conflict");
    seenOccs.add(occId);
  }
  return {
    ok: true,
    value: {
      parent_claim_id: value.parent_claim_id,
      selected_occurrence_ids: [...value.selected_occurrence_ids],
      answer_sha256: value.answer_sha256,
    },
  };
}

export function decodeClaimInventoryItem(
  value: unknown
): C3DecodeResult<ClaimInventoryItem> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "claim_id",
    "text",
    "qualifiers",
    "in_target_scope",
    "scope_status",
    "check_status",
    "has_conflict",
    "incomplete_reason",
    "occurrences",
  ];
  const allowed = [...required, "parent_binding"];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    !isSafeId(value.claim_id) ||
    !isNonEmptyString(value.text) ||
    !Array.isArray(value.qualifiers) ||
    !value.qualifiers.every((item) => isNonEmptyString(item)) ||
    typeof value.in_target_scope !== "boolean" ||
    (value.scope_status !== "in_scope" &&
      value.scope_status !== "out_of_scope") ||
    typeof value.check_status !== "string" ||
    !CHECK_STATUSES.has(value.check_status as ClaimCheckStatus) ||
    typeof value.has_conflict !== "boolean" ||
    !isNullableString(value.incomplete_reason) ||
    !Array.isArray(value.occurrences) ||
    value.occurrences.length === 0
  ) {
    return fail();
  }
  const checkStatus = value.check_status as ClaimCheckStatus;
  if ((value.scope_status === "in_scope") !== value.in_target_scope) {
    return fail();
  }
  if (
    (value.scope_status === "out_of_scope") !==
    (checkStatus === "out_of_scope")
  ) {
    return fail();
  }
  if (
    (checkStatus === "incomplete" || checkStatus === "no_checkable_material") &&
    value.incomplete_reason === null
  ) {
    return fail();
  }
  const parentBinding = decodeParentClaimBinding(value.parent_binding);
  if (!parentBinding.ok) return parentBinding;
  const occurrences: ClaimOccurrence[] = [];
  const occIds = new Set<string>();
  for (const rawOcc of value.occurrences) {
    const decoded = decodeClaimOccurrence(rawOcc);
    if (!decoded.ok) return decoded;
    if (occIds.has(decoded.value.occurrence_id)) {
      return fail("identifier_conflict");
    }
    occIds.add(decoded.value.occurrence_id);
    occurrences.push(decoded.value);
  }
  return {
    ok: true,
    value: {
      claim_id: value.claim_id,
      text: value.text,
      qualifiers: [...value.qualifiers],
      in_target_scope: value.in_target_scope,
      scope_status: value.scope_status,
      check_status: value.check_status as ClaimCheckStatus,
      has_conflict: value.has_conflict,
      incomplete_reason: value.incomplete_reason,
      parent_binding: parentBinding.value,
      occurrences,
    },
  };
}

export function decodeClaimEvidenceRow(
  value: unknown
): C3DecodeResult<ClaimEvidenceRow> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "claim_id",
    "text",
    "doc_id",
    "version",
    "version_source",
    "version_byte_length",
    "locator",
    "relation",
    "associations",
  ];
  const allowed = [...required, "snippet", "doc_title", "verification_origin"];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    !isSafeId(value.claim_id) ||
    !isNonEmptyString(value.text) ||
    !isNullableString(value.doc_id, 256) ||
    !isNullableString(value.locator, 512) ||
    typeof value.relation !== "string" ||
    !CLAIM_RELATIONS_V2.has(value.relation as ClaimRelationV2) ||
    !Array.isArray(value.associations)
  ) {
    return fail();
  }
  const version = validateVersionFields(
    value.version,
    value.version_source,
    value.version_byte_length
  );
  if (!version.ok) return fail();
  const snippet = value.snippet ?? null;
  const docTitle = value.doc_title ?? null;
  const verificationOrigin = value.verification_origin ?? null;
  if (
    !isNullableString(snippet, 280) ||
    !isNullableString(docTitle) ||
    !(
      verificationOrigin === null ||
      (typeof verificationOrigin === "string" &&
        VERIFICATION_ORIGINS.has(verificationOrigin as VerificationOrigin))
    )
  ) {
    return fail();
  }
  const relation = value.relation as ClaimRelationV2;
  if (value.doc_id === null) {
    if (
      relation !== "unsupported" ||
      version.value.version !== null ||
      version.value.version_source !== null ||
      version.value.version_byte_length !== null ||
      value.locator !== null ||
      snippet !== null ||
      docTitle !== null
    ) {
      return fail();
    }
  } else if (relation === "unsupported") {
    return fail();
  }
  const associations: EvidenceAssociation[] = [];
  for (const rawAssoc of value.associations) {
    if (
      !isPlainRecord(rawAssoc) ||
      !hasOnlyKeys(
        rawAssoc,
        ["occurrence_id", "source_scope"],
        ["occurrence_id", "source_scope"]
      ) ||
      !(rawAssoc.occurrence_id === null || isSafeId(rawAssoc.occurrence_id)) ||
      typeof rawAssoc.source_scope !== "string" ||
      !SOURCE_SCOPES.has(rawAssoc.source_scope as SourceScope)
    ) {
      return fail();
    }
    associations.push({
      occurrence_id: rawAssoc.occurrence_id,
      source_scope: rawAssoc.source_scope as SourceScope,
    });
  }
  return {
    ok: true,
    value: {
      claim_id: value.claim_id,
      text: value.text,
      doc_id: value.doc_id,
      ...version.value,
      locator: value.locator,
      relation,
      snippet,
      doc_title: docTitle,
      verification_origin: verificationOrigin as VerificationOrigin | null,
      associations,
    },
  };
}

export function decodeMaterialSummaryEntry(
  value: unknown
): C3DecodeResult<MaterialSummaryEntry> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "doc_id",
    "version",
    "version_source",
    "version_byte_length",
    "material_type",
    "source_channels",
    "acquisition_scope",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    !isNonEmptyString(value.doc_id, 256) ||
    typeof value.material_type !== "string" ||
    !MATERIAL_TYPES.has(value.material_type as MaterialType) ||
    !Array.isArray(value.source_channels) ||
    value.source_channels.length === 0 ||
    !value.source_channels.every(
      (ch) => typeof ch === "string" && SOURCE_CHANNELS.has(ch as SourceChannel)
    ) ||
    typeof value.acquisition_scope !== "string" ||
    !ACQUISITION_SCOPES.has(value.acquisition_scope as AcquisitionScope)
  ) {
    return fail();
  }
  const version = validateVersionFields(
    value.version,
    value.version_source,
    value.version_byte_length
  );
  if (!version.ok) return fail();
  return {
    ok: true,
    value: {
      doc_id: value.doc_id,
      ...version.value,
      material_type: value.material_type as MaterialType,
      source_channels: [...(value.source_channels as SourceChannel[])],
      acquisition_scope: value.acquisition_scope as AcquisitionScope,
    },
  };
}

export function decodeEvidenceBundle(
  value: unknown
): C3DecodeResult<EvidenceBundle> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "schema_version",
    "answer_identity",
    "verification_id",
    "record_kind",
    "parent_verification_id",
    "scope_summary",
    "inventory_status",
    "verification_status",
    "incomplete_reason",
    "claim_count",
    "row_count",
    "material_summary",
    "claim_inventory",
    "claim_evidence",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    value.schema_version !== 2 ||
    !isSafeId(value.verification_id) ||
    typeof value.record_kind !== "string" ||
    !RECORD_KINDS.has(value.record_kind as RecordKind) ||
    !(
      value.parent_verification_id === null ||
      isSafeId(value.parent_verification_id)
    ) ||
    !isNonEmptyString(value.scope_summary) ||
    typeof value.inventory_status !== "string" ||
    !INVENTORY_STATUSES.has(value.inventory_status as InventoryStatus) ||
    typeof value.verification_status !== "string" ||
    !VERIFICATION_STATUSES.has(
      value.verification_status as VerificationStatus
    ) ||
    !isNullableString(value.incomplete_reason) ||
    !isSafeInt(value.claim_count, 0) ||
    !isSafeInt(value.row_count, 0) ||
    !Array.isArray(value.material_summary) ||
    !Array.isArray(value.claim_inventory) ||
    !Array.isArray(value.claim_evidence)
  ) {
    return fail();
  }
  const identity = decodeAnswerIdentity(value.answer_identity);
  if (!identity.ok) return identity;
  if (
    value.record_kind === "initial" &&
    value.parent_verification_id !== null
  ) {
    return fail();
  }
  if (value.record_kind !== "initial") {
    if (value.parent_verification_id === null) return fail();
    if (value.parent_verification_id === value.verification_id) {
      return fail("identifier_conflict");
    }
  }
  if (
    (value.inventory_status === "incomplete" ||
      value.verification_status === "incomplete") &&
    value.incomplete_reason === null
  ) {
    return fail();
  }
  const materials: MaterialSummaryEntry[] = [];
  for (const rawMat of value.material_summary) {
    const decoded = decodeMaterialSummaryEntry(rawMat);
    if (!decoded.ok) return decoded;
    materials.push(decoded.value);
  }
  const inventory: ClaimInventoryItem[] = [];
  const claimMap = new Map<string, ClaimInventoryItem>();
  const globalOccOwner = new Map<string, string>();
  const claimOccSets = new Map<string, Set<string>>();
  for (const rawClaim of value.claim_inventory) {
    const decoded = decodeClaimInventoryItem(rawClaim);
    if (!decoded.ok) return decoded;
    if (claimMap.has(decoded.value.claim_id)) {
      return fail("identifier_conflict");
    }
    if (value.record_kind === "initial" && decoded.value.parent_binding) {
      return fail();
    }
    const occSet = new Set<string>();
    for (const occ of decoded.value.occurrences) {
      if (globalOccOwner.has(occ.occurrence_id)) {
        return fail("identifier_conflict");
      }
      globalOccOwner.set(occ.occurrence_id, decoded.value.claim_id);
      occSet.add(occ.occurrence_id);
    }
    claimMap.set(decoded.value.claim_id, decoded.value);
    claimOccSets.set(decoded.value.claim_id, occSet);
    inventory.push(decoded.value);
  }
  const rows: ClaimEvidenceRow[] = [];
  const rowKeys = new Set<string>();
  const rowCountsByClaim = new Map<string, number>();
  const unsupportedClaims = new Set<string>();
  for (const rawRow of value.claim_evidence) {
    const decoded = decodeClaimEvidenceRow(rawRow);
    if (!decoded.ok) return decoded;
    const owner = claimMap.get(decoded.value.claim_id);
    if (!owner) return fail();
    if (owner.text !== decoded.value.text) return fail("identifier_conflict");
    if (
      owner.check_status === "not_requested" ||
      owner.check_status === "out_of_scope" ||
      owner.check_status === "no_checkable_material"
    ) {
      return fail();
    }
    if (decoded.value.relation === "unsupported") {
      if (owner.check_status !== "complete") return fail();
      unsupportedClaims.add(decoded.value.claim_id);
    }
    if (
      value.record_kind === "initial" &&
      decoded.value.associations.some((a) => a.source_scope === "supplement")
    ) {
      return fail();
    }
    const occSet = claimOccSets.get(decoded.value.claim_id);
    for (const assoc of decoded.value.associations) {
      if (
        assoc.occurrence_id !== null &&
        (!occSet || !occSet.has(assoc.occurrence_id))
      ) {
        return fail();
      }
    }
    const key = `${decoded.value.claim_id}\0${decoded.value.doc_id ?? ""}\0${decoded.value.version ?? ""}\0${decoded.value.locator ?? ""}`;
    if (rowKeys.has(key)) return fail("identifier_conflict");
    rowKeys.add(key);
    rowCountsByClaim.set(
      decoded.value.claim_id,
      (rowCountsByClaim.get(decoded.value.claim_id) ?? 0) + 1
    );
    rows.push(decoded.value);
  }
  for (const claimId of unsupportedClaims) {
    if ((rowCountsByClaim.get(claimId) ?? 0) > 1) return fail();
  }
  if (
    inventory.length !== value.claim_count ||
    rows.length !== value.row_count
  ) {
    return fail();
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      answer_identity: identity.value,
      verification_id: value.verification_id,
      record_kind: value.record_kind as RecordKind,
      parent_verification_id: value.parent_verification_id,
      scope_summary: value.scope_summary,
      inventory_status: value.inventory_status as InventoryStatus,
      verification_status: value.verification_status as VerificationStatus,
      incomplete_reason: value.incomplete_reason,
      claim_count: value.claim_count,
      row_count: value.row_count,
      material_summary: materials,
      claim_inventory: inventory,
      claim_evidence: rows,
    },
  };
}

export function decodeEvidencePage(
  value: unknown
): C3DecodeResult<EvidencePage> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "schema_version",
    "view",
    "answer_identity",
    "verification_id",
    "content_sha256",
    "view_id",
    "offset",
    "limit",
    "total",
    "items",
    "next_cursor",
    "page_sha256",
  ];
  const allowed = [...required, "claim_id"];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    value.schema_version !== 2 ||
    (value.view !== "inventory" && value.view !== "detail") ||
    !isSafeId(value.verification_id) ||
    !isSha256(value.content_sha256) ||
    !isSafeId(value.view_id) ||
    !isSafeInt(value.offset, 0) ||
    !isSafeInt(value.limit, 1) ||
    !isSafeInt(value.total, 0) ||
    !Array.isArray(value.items) ||
    !isNullableString(value.next_cursor) ||
    !isSha256(value.page_sha256)
  ) {
    return fail();
  }
  const claimId = value.claim_id ?? null;
  if (!(claimId === null || isSafeId(claimId))) return fail();
  if (value.view === "inventory" && claimId !== null) return fail();
  if (value.view === "detail" && claimId === null) return fail();
  if (value.offset + value.items.length > value.total) return fail();
  const atEnd = value.offset + value.items.length === value.total;
  if ((value.next_cursor === null) !== atEnd) return fail();
  const identity = decodeAnswerIdentity(value.answer_identity);
  if (!identity.ok) return identity;
  if (value.view === "inventory") {
    const items: ClaimInventoryItem[] = [];
    for (const rawItem of value.items) {
      const decoded = decodeClaimInventoryItem(rawItem);
      if (!decoded.ok) return decoded;
      items.push(decoded.value);
    }
    return {
      ok: true,
      value: {
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: identity.value,
        verification_id: value.verification_id,
        content_sha256: value.content_sha256,
        view_id: value.view_id,
        offset: value.offset,
        limit: value.limit,
        total: value.total,
        items,
        next_cursor: value.next_cursor,
        page_sha256: value.page_sha256,
      },
    };
  }
  const items: ClaimEvidenceRow[] = [];
  for (const rawItem of value.items) {
    const decoded = decodeClaimEvidenceRow(rawItem);
    if (!decoded.ok) return decoded;
    if (decoded.value.claim_id !== claimId) return fail("identifier_conflict");
    items.push(decoded.value);
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      view: "detail",
      claim_id: claimId,
      answer_identity: identity.value,
      verification_id: value.verification_id,
      content_sha256: value.content_sha256,
      view_id: value.view_id,
      offset: value.offset,
      limit: value.limit,
      total: value.total,
      items,
      next_cursor: value.next_cursor,
      page_sha256: value.page_sha256,
    },
  };
}

export function decodeViewRenewalResult(
  value: unknown
): C3DecodeResult<ViewRenewalResult> {
  if (!isPlainRecord(value)) return fail();
  const keys = [
    "schema_version",
    "verification_id",
    "claim_evidence_ref",
    "redacted_material_count",
    "missing_material_reasons",
  ];
  if (
    !hasOnlyKeys(value, keys, keys) ||
    value.schema_version !== 2 ||
    !isSafeId(value.verification_id) ||
    !isSafeInt(value.redacted_material_count, 0) ||
    !Array.isArray(value.missing_material_reasons) ||
    !value.missing_material_reasons.every((reason) => isNonEmptyString(reason))
  ) {
    return fail();
  }
  const ref = decodeEvidenceRef(value.claim_evidence_ref);
  if (!ref.ok) return ref;
  if (ref.value.verification_id !== value.verification_id) {
    return fail("identifier_conflict");
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      verification_id: value.verification_id,
      claim_evidence_ref: ref.value,
      redacted_material_count: value.redacted_material_count,
      missing_material_reasons: [...value.missing_material_reasons],
    },
  };
}

export function decodeVerificationRequest(
  value: unknown
): C3DecodeResult<VerificationRequest> {
  if (!isPlainRecord(value)) return fail();
  const allowed = [
    "request_kind",
    "mode",
    "targets",
    "supplement",
    "recheck_of",
  ];
  if (
    !hasOnlyKeys(value, allowed, ["request_kind"]) ||
    (value.request_kind !== "initial" && value.request_kind !== "recheck")
  ) {
    return fail();
  }
  const mode = value.mode ?? null;
  const supplement = value.supplement ?? null;
  const recheckOf = value.recheck_of ?? null;
  let targets: VerificationTargets | null = null;
  if (value.targets !== undefined && value.targets !== null) {
    if (!isPlainRecord(value.targets)) return fail();
    const targetKeys = ["section_ids", "quotes", "claim_ids"];
    if (!hasOnlyKeys(value.targets, targetKeys, [])) return fail();
    const sectionIds = value.targets.section_ids ?? [];
    const quotes = value.targets.quotes ?? [];
    const claimIds = value.targets.claim_ids ?? [];
    if (
      !Array.isArray(sectionIds) ||
      !sectionIds.every(isSafeId) ||
      !Array.isArray(quotes) ||
      !quotes.every((q) => isNonEmptyString(q)) ||
      !Array.isArray(claimIds) ||
      !claimIds.every(isSafeId)
    ) {
      return fail();
    }
    targets = {
      section_ids: [...sectionIds],
      quotes: [...quotes],
      claim_ids: [...claimIds],
    };
  }
  if (value.request_kind === "initial") {
    if (recheckOf !== null) return fail();
    if (mode !== "auto" && mode !== "all" && mode !== "selected") return fail();
    if (supplement !== null && typeof supplement !== "boolean") return fail();
    if (mode === "selected") {
      if (
        !targets ||
        (targets.section_ids.length === 0 &&
          targets.quotes.length === 0 &&
          targets.claim_ids.length === 0)
      ) {
        return fail();
      }
    } else if (targets !== null) {
      return fail();
    }
    return {
      ok: true,
      value: {
        request_kind: "initial",
        mode,
        ...(targets !== null ? { targets } : { targets: null }),
        supplement,
        recheck_of: null,
      },
    };
  }
  if (
    mode !== null ||
    targets !== null ||
    supplement !== null ||
    !isSafeId(recheckOf)
  ) {
    return fail();
  }
  return {
    ok: true,
    value: {
      request_kind: "recheck",
      mode: null,
      targets: null,
      supplement: null,
      recheck_of: recheckOf,
    },
  };
}

export function decodeReviewVerificationBinding(
  value: unknown
): C3DecodeResult<ReviewVerificationBinding> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "schema_version",
    "answer_identity",
    "verification_id",
    "answer_sha256",
    "delivery_state",
    "verification_status",
  ];
  const allowed = [
    ...required,
    "claim_evidence_ref",
    "unavailable_reason",
    "incomplete_reason",
  ];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    value.schema_version !== 2 ||
    !isSafeId(value.verification_id) ||
    !isSha256(value.answer_sha256) ||
    typeof value.delivery_state !== "string" ||
    !DELIVERY_STATES.has(value.delivery_state as DeliveryState) ||
    typeof value.verification_status !== "string" ||
    !VERIFICATION_STATUSES.has(value.verification_status as VerificationStatus)
  ) {
    return fail();
  }
  const identity = decodeAnswerIdentity(value.answer_identity);
  if (!identity.ok) return identity;
  if (identity.value.answer_sha256 !== value.answer_sha256) {
    return fail("identifier_conflict");
  }
  const deliveryState = value.delivery_state as DeliveryState;
  if (identity.value.kind === "v2" && deliveryState === "inline") {
    return fail();
  }
  const rawRef = value.claim_evidence_ref ?? null;
  const unavailableReason = value.unavailable_reason ?? null;
  const incompleteReason = value.incomplete_reason ?? null;
  if (
    !isNullableString(unavailableReason) ||
    !isNullableString(incompleteReason)
  ) {
    return fail();
  }
  if (value.verification_status === "incomplete" && incompleteReason === null) {
    return fail();
  }
  let ref: EvidenceRef | null = null;
  if (deliveryState === "reference") {
    if (rawRef === null || unavailableReason !== null) return fail();
    const decodedRef = decodeEvidenceRef(rawRef);
    if (!decodedRef.ok) return decodedRef;
    if (
      decodedRef.value.verification_id !== value.verification_id ||
      !answerIdentityEqual(decodedRef.value.answer_identity, identity.value)
    ) {
      return fail("identifier_conflict");
    }
    ref = decodedRef.value;
  } else if (deliveryState === "unavailable") {
    if (rawRef !== null || unavailableReason === null) return fail();
  } else if (rawRef !== null || unavailableReason !== null) {
    return fail();
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      answer_identity: identity.value,
      verification_id: value.verification_id,
      answer_sha256: value.answer_sha256,
      delivery_state: deliveryState,
      claim_evidence_ref: ref,
      unavailable_reason: unavailableReason,
      verification_status: value.verification_status as VerificationStatus,
      incomplete_reason: incompleteReason,
    },
  };
}

export function decodeClaimEvidenceDeliveryEnvelope(
  value: unknown
): C3DecodeResult<ClaimEvidenceDeliveryEnvelope> {
  if (!isPlainRecord(value)) return fail();
  const required = ["schema_version", "delivery_state"];
  const allowed = [
    ...required,
    "bundle",
    "transport_metadata",
    "claim_evidence_ref",
    "unavailable_reason",
  ];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    value.schema_version !== 2 ||
    typeof value.delivery_state !== "string" ||
    !DELIVERY_STATES.has(value.delivery_state as DeliveryState)
  ) {
    return fail();
  }
  const deliveryState = value.delivery_state as DeliveryState;
  const rawBundle = value.bundle ?? null;
  const rawMeta = value.transport_metadata ?? null;
  const rawRef = value.claim_evidence_ref ?? null;
  const unavailableReason = value.unavailable_reason ?? null;
  if (!isNullableString(unavailableReason)) return fail();
  if (deliveryState === "inline") {
    if (
      rawBundle === null ||
      rawMeta === null ||
      rawRef !== null ||
      unavailableReason !== null
    ) {
      return fail();
    }
    const bundle = decodeEvidenceBundle(rawBundle);
    if (!bundle.ok) return bundle;
    if (bundle.value.answer_identity.kind !== "non_v2") return fail();
    if (
      !isPlainRecord(rawMeta) ||
      !hasOnlyKeys(
        rawMeta,
        ["size_bytes", "content_sha256", "claim_count", "row_count", "view_id"],
        ["size_bytes", "content_sha256", "claim_count", "row_count", "view_id"]
      ) ||
      !isSafeInt(rawMeta.size_bytes, 0) ||
      !isSha256(rawMeta.content_sha256) ||
      !isSafeInt(rawMeta.claim_count, 0) ||
      !isSafeInt(rawMeta.row_count, 0) ||
      !isSafeId(rawMeta.view_id)
    ) {
      return fail();
    }
    if (
      rawMeta.claim_count !== bundle.value.claim_count ||
      rawMeta.row_count !== bundle.value.row_count
    ) {
      return fail("identifier_conflict");
    }
    return {
      ok: true,
      value: {
        schema_version: 2,
        delivery_state: "inline",
        bundle: bundle.value,
        transport_metadata: {
          size_bytes: rawMeta.size_bytes,
          content_sha256: rawMeta.content_sha256,
          claim_count: rawMeta.claim_count,
          row_count: rawMeta.row_count,
          view_id: rawMeta.view_id,
        },
        claim_evidence_ref: null,
        unavailable_reason: null,
      },
    };
  }
  if (deliveryState === "reference") {
    if (
      rawBundle !== null ||
      rawMeta !== null ||
      rawRef === null ||
      unavailableReason !== null
    ) {
      return fail();
    }
    const ref = decodeEvidenceRef(rawRef);
    if (!ref.ok) return ref;
    return {
      ok: true,
      value: {
        schema_version: 2,
        delivery_state: "reference",
        bundle: null,
        transport_metadata: null,
        claim_evidence_ref: ref.value,
        unavailable_reason: null,
      },
    };
  }
  if (
    rawBundle !== null ||
    rawMeta !== null ||
    rawRef !== null ||
    unavailableReason === null
  ) {
    return fail();
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      delivery_state: "unavailable",
      bundle: null,
      transport_metadata: null,
      claim_evidence_ref: null,
      unavailable_reason: unavailableReason,
    },
  };
}

export function decodeC3MessageClaimEvidenceRecord(
  value: unknown
): C3DecodeResult<C3MessageClaimEvidenceRecord> {
  if (!isPlainRecord(value)) return fail();
  const required = [
    "schema_version",
    "output_revision",
    "answer_sha256",
    "delivery_state",
  ];
  const allowed = [...required, "claim_evidence_ref", "unavailable_reason"];
  if (
    !hasOnlyKeys(value, allowed, required) ||
    value.schema_version !== 2 ||
    !isSafeInt(value.output_revision, 0) ||
    !isSha256(value.answer_sha256) ||
    (value.delivery_state !== "reference" &&
      value.delivery_state !== "unavailable")
  ) {
    return fail();
  }
  const rawRef = value.claim_evidence_ref ?? null;
  const unavailableReason = value.unavailable_reason ?? null;
  if (value.delivery_state === "reference") {
    if (rawRef === null || unavailableReason !== null) return fail();
    const ref = decodeEvidenceRef(rawRef);
    if (!ref.ok) return ref;
    if (
      ref.value.answer_identity.kind !== "v2" ||
      ref.value.answer_identity.output_revision !== value.output_revision ||
      ref.value.answer_identity.answer_sha256 !== value.answer_sha256
    ) {
      return fail("identifier_conflict");
    }
    return {
      ok: true,
      value: {
        schema_version: 2,
        output_revision: value.output_revision,
        answer_sha256: value.answer_sha256,
        delivery_state: "reference",
        claim_evidence_ref: ref.value,
      },
    };
  }
  if (
    rawRef !== null ||
    !isNonEmptyString(unavailableReason, 256) ||
    !isSafeClaimEvidencePublicString(unavailableReason)
  ) {
    return fail();
  }
  return {
    ok: true,
    value: {
      schema_version: 2,
      output_revision: value.output_revision,
      answer_sha256: value.answer_sha256,
      delivery_state: "unavailable",
      unavailable_reason: unavailableReason,
    },
  };
}

export function c3MessageRecordEqual(
  left: C3MessageClaimEvidenceRecord,
  right: C3MessageClaimEvidenceRecord
): boolean {
  if (
    left.schema_version !== right.schema_version ||
    left.output_revision !== right.output_revision ||
    left.answer_sha256 !== right.answer_sha256 ||
    left.delivery_state !== right.delivery_state ||
    left.unavailable_reason !== right.unavailable_reason
  ) {
    return false;
  }
  if (!left.claim_evidence_ref && !right.claim_evidence_ref) return true;
  if (!left.claim_evidence_ref || !right.claim_evidence_ref) return false;
  return (
    canonicalizeC3Json(left.claim_evidence_ref) ===
    canonicalizeC3Json(right.claim_evidence_ref)
  );
}

/** Verify an inline ClaimEvidenceDeliveryEnvelope's canonical byte length and SHA-256 against transport_metadata. */
export async function verifyInlineClaimEvidenceEnvelope(
  value: unknown
): Promise<C3DecodeResult<ClaimEvidenceDeliveryEnvelope>> {
  const decoded = decodeClaimEvidenceDeliveryEnvelope(value);
  if (!decoded.ok) return decoded;
  if (decoded.value.delivery_state !== "inline") return decoded;
  const bundle = decoded.value.bundle;
  const meta = decoded.value.transport_metadata;
  if (!bundle || !meta) return fail();
  const canonical = canonicalizeC3Json(bundle);
  const bytes = new TextEncoder().encode(canonical);
  if (bytes.byteLength !== meta.size_bytes) return fail();
  const digest = await sha256Hex(bytes);
  if (digest !== meta.content_sha256) return fail();
  return decoded;
}
