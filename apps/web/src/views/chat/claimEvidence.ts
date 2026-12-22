import { saveAs } from "file-saver";
import i18n from "@/locales";
import { getToken } from "@/utils/auth";
import {
  answerIdentityEqual,
  canonicalizeC3ObjectWithoutKeyFromRaw,
  decodeEvidencePage,
  decodeEvidenceRef,
  decodeViewRenewalResult,
  parseStrictC3Json,
  sha256Hex,
  type ClaimEvidenceRow,
  type ClaimInventoryItem,
  type EvidencePage,
  type EvidenceRef,
  type OriginalCitationCheck,
  type ViewRenewalResult,
} from "@/utils/claim-evidence-v2";

export type {
  ClaimEvidenceRow,
  ClaimInventoryItem,
  EvidencePage,
  EvidenceRef,
  ViewRenewalResult,
};

export class ClaimEvidenceAccessError extends Error {
  readonly status: number;
  readonly code:
    | "authorization_changed"
    | "stale_cursor"
    | "forbidden"
    | "not_found"
    | "bad_request";
  readonly needsRenewal: boolean;

  constructor(
    status: number,
    code: ClaimEvidenceAccessError["code"],
    message: string,
    needsRenewal: boolean
  ) {
    super(message);
    this.name = "ClaimEvidenceAccessError";
    this.status = status;
    this.code = code;
    this.needsRenewal = needsRenewal;
  }
}

export class ClaimEvidenceIntegrityError extends Error {
  readonly code:
    | "invalid_ref"
    | "unsupported_identity"
    | "invalid_page"
    | "page_digest_mismatch"
    | "identity_mismatch"
    | "non_contiguous_page"
    | "size_mismatch"
    | "digest_mismatch"
    | "header_mismatch";

  constructor(code: ClaimEvidenceIntegrityError["code"], message: string) {
    super(message);
    this.name = "ClaimEvidenceIntegrityError";
    this.code = code;
  }
}

export interface ClaimEvidenceCacheFilter {
  accountScope?: string;
  chatId?: string;
  executionId?: string;
  messageId?: string;
  outputRevision?: number;
  artifactId?: string;
  viewId?: string;
  verificationId?: string;
}

export type ClaimEvidenceFetcher = (
  url: string,
  init: RequestInit
) => Promise<Response>;

export interface LoadClaimPageOptions {
  accountScope?: string;
  chatId?: string;
  pageSize?: number;
  signal?: AbortSignal;
  expectedOffset?: number;
  fetcher?: ClaimEvidenceFetcher;
}

export interface RenewClaimViewOptions {
  accountScope?: string;
  chatId?: string;
  signal?: AbortSignal;
  fetcher?: ClaimEvidenceFetcher;
}

export interface DownloadClaimEvidenceOptions {
  accountScope?: string;
  chatId?: string;
  fileName?: string;
  signal?: AbortSignal;
  fetcher?: ClaimEvidenceFetcher;
}

export interface VerifiedClaimEvidenceDownload {
  verified: true;
  sizeBytes: number;
  contentSha256: string;
  viewId: string;
  fileName: string;
}

interface CacheEntryMeta {
  accountScope: string;
  chatId: string;
  executionId: string;
  messageId: string;
  outputRevision: number;
  artifactId: string;
  viewId: string;
  verificationId: string;
  contentSha256: string;
  view: "inventory" | "detail";
  claimId: string;
  cursor: string;
}

interface CacheEntry {
  meta: CacheEntryMeta;
  page: EvidencePage;
}

const pageCache = new Map<string, CacheEntry>();
let cacheEpoch = 0;

function buildScopeKey(meta: {
  accountScope: string;
  chatId: string;
  executionId: string;
  messageId: string;
  outputRevision: number;
  artifactId: string;
  viewId: string;
  contentSha256: string;
}): string {
  return [
    meta.accountScope,
    meta.chatId,
    meta.executionId,
    meta.messageId,
    String(meta.outputRevision),
    meta.artifactId,
    meta.viewId,
    meta.contentSha256,
  ].join("\u0000");
}

function buildPageKey(meta: CacheEntryMeta): string {
  return [buildScopeKey(meta), meta.view, meta.claimId, meta.cursor].join(
    "\u0000"
  );
}

function refScopeMeta(
  ref: EvidenceRef,
  options?: { accountScope?: string; chatId?: string }
): Omit<CacheEntryMeta, "view" | "claimId" | "cursor"> {
  if (ref.answer_identity.kind !== "v2") {
    throw new ClaimEvidenceIntegrityError(
      "unsupported_identity",
      "Only Execution V2 artifact references use the authorized paging proxy"
    );
  }
  return {
    accountScope: options?.accountScope ?? "",
    chatId: options?.chatId ?? "",
    executionId: ref.answer_identity.execution_id,
    messageId: ref.answer_identity.message_id,
    outputRevision: ref.answer_identity.output_revision,
    artifactId: ref.id,
    viewId: ref.view_id,
    verificationId: ref.verification_id,
    contentSha256: ref.content_sha256,
  };
}

/** Clear cached claim-evidence pages globally or for a matching authorization/revision scope. */
export function clearClaimEvidenceCache(
  filter?: ClaimEvidenceCacheFilter
): void {
  cacheEpoch += 1;
  if (!filter || Object.keys(filter).length === 0) {
    pageCache.clear();
    return;
  }
  for (const [key, entry] of pageCache.entries()) {
    const { meta } = entry;
    const matches =
      (filter.accountScope === undefined ||
        meta.accountScope === filter.accountScope) &&
      (filter.chatId === undefined || meta.chatId === filter.chatId) &&
      (filter.executionId === undefined ||
        meta.executionId === filter.executionId) &&
      (filter.messageId === undefined || meta.messageId === filter.messageId) &&
      (filter.outputRevision === undefined ||
        meta.outputRevision === filter.outputRevision) &&
      (filter.artifactId === undefined ||
        meta.artifactId === filter.artifactId) &&
      (filter.viewId === undefined || meta.viewId === filter.viewId) &&
      (filter.verificationId === undefined ||
        meta.verificationId === filter.verificationId);
    if (matches) {
      pageCache.delete(key);
    }
  }
}

export function getClaimEvidenceCacheSize(): number {
  return pageCache.size;
}

function defaultAuthHeaders(): Record<string, string> {
  const token = getToken();
  const locale = i18n.global?.locale?.value ?? "en-US";
  return {
    Accept: "application/json",
    "Accept-Language": locale,
    platform: "bcemis",
    ...(token ? { Authorization: `Bearer ${token}`, satoken: token } : {}),
  };
}

function buildArtifactContentURL(
  ref: EvidenceRef,
  params: {
    view?: "inventory" | "detail" | "renew";
    claim_id?: string | null;
    cursor?: string | null;
    page_size?: number;
  }
): string {
  if (ref.answer_identity.kind !== "v2") {
    throw new ClaimEvidenceIntegrityError(
      "unsupported_identity",
      "Only Execution V2 artifact references use the authorized paging proxy"
    );
  }
  const base =
    `/api/v1/executions/${encodeURIComponent(ref.answer_identity.execution_id)}` +
    `/targets/artifact/${encodeURIComponent(ref.id)}/content`;
  const search = new URLSearchParams();
  if (params.view) search.set("view", params.view);
  if (params.claim_id) search.set("claim_id", params.claim_id);
  if (params.cursor) search.set("cursor", params.cursor);
  if (params.page_size !== undefined) {
    search.set("page_size", String(params.page_size));
  }
  const query = search.toString();
  return query ? `${base}?${query}` : base;
}

function validateResponseHeaders(
  response: Response,
  expectedSha: string,
  expectedViewId: string
): void {
  const headerSha = response.headers.get("X-Claim-Evidence-Sha256");
  if (!headerSha || headerSha !== expectedSha) {
    throw new ClaimEvidenceIntegrityError(
      "header_mismatch",
      "Response digest header is missing or does not match expected reference"
    );
  }
  const headerView = response.headers.get("X-Claim-Evidence-View-Id");
  if (!headerView || headerView !== expectedViewId) {
    throw new ClaimEvidenceIntegrityError(
      "header_mismatch",
      "Response view header is missing or does not match expected reference"
    );
  }
}

function accessErrorFromStatus(status: number): ClaimEvidenceAccessError {
  if (status === 403) {
    return new ClaimEvidenceAccessError(
      status,
      "authorization_changed",
      "Claim-evidence view authorization changed",
      true
    );
  }
  if (status === 409 || status === 410) {
    return new ClaimEvidenceAccessError(
      status,
      "stale_cursor",
      "Claim-evidence cursor or reference is no longer valid",
      true
    );
  }
  if (status === 404) {
    return new ClaimEvidenceAccessError(
      status,
      "not_found",
      "Claim-evidence view was not found",
      false
    );
  }
  return new ClaimEvidenceAccessError(
    status,
    status === 400 ? "stale_cursor" : "bad_request",
    `Claim-evidence request rejected (${status})`,
    status === 400
  );
}

async function readResponseBytes(
  response: Response,
  maxBytes: number
): Promise<Uint8Array> {
  const contentLength = response.headers.get("Content-Length");
  if (contentLength !== null && /^\d+$/.test(contentLength.trim())) {
    const declared = Number(contentLength.trim());
    if (Number.isSafeInteger(declared) && declared > maxBytes) {
      throw new ClaimEvidenceIntegrityError(
        "size_mismatch",
        `Declared Content-Length ${declared} exceeds expected ${maxBytes} bytes`
      );
    }
  }
  if (response.body && typeof response.body.getReader === "function") {
    const reader = response.body.getReader();
    const chunks: Uint8Array[] = [];
    let total = 0;
    for (;;) {
      const part = await reader.read();
      if (part.done) break;
      total += part.value.byteLength;
      if (total > maxBytes) {
        await reader.cancel().catch(() => undefined);
        throw new ClaimEvidenceIntegrityError(
          "size_mismatch",
          `Stream exceeded expected ${maxBytes} bytes`
        );
      }
      chunks.push(part.value);
    }
    const merged = new Uint8Array(total);
    let offset = 0;
    for (const chunk of chunks) {
      merged.set(chunk, offset);
      offset += chunk.byteLength;
    }
    return merged;
  }
  const bytes = new Uint8Array(await response.arrayBuffer());
  if (bytes.byteLength > maxBytes) {
    throw new ClaimEvidenceIntegrityError(
      "size_mismatch",
      `Response exceeded expected ${maxBytes} bytes`
    );
  }
  return bytes;
}

/** Lazily load and verify one authorized inventory or per-claim detail page. */
export async function loadClaimPage(
  ref: EvidenceRef,
  claim_id: string | null,
  cursor: string | null,
  options?: LoadClaimPageOptions
): Promise<EvidencePage> {
  const decodedRef = decodeEvidenceRef(ref);
  if (!decodedRef.ok) {
    throw new ClaimEvidenceIntegrityError(
      "invalid_ref",
      "Invalid claim-evidence reference"
    );
  }
  const validRef = decodedRef.value;
  const scope = refScopeMeta(validRef, options);
  const view = claim_id === null ? "inventory" : "detail";
  const cacheMeta: CacheEntryMeta = {
    ...scope,
    view,
    claimId: claim_id ?? "",
    cursor: cursor ?? "",
  };
  const cacheKey = buildPageKey(cacheMeta);
  const cached = pageCache.get(cacheKey);
  if (cached) {
    if (
      options?.expectedOffset !== undefined &&
      cached.page.offset !== options.expectedOffset
    ) {
      throw new ClaimEvidenceIntegrityError(
        "non_contiguous_page",
        "Cached page offset does not match expected contiguous range"
      );
    }
    return cached.page;
  }

  const url = buildArtifactContentURL(validRef, {
    view,
    claim_id,
    cursor,
    page_size: options?.pageSize,
  });
  const epochAtStart = cacheEpoch;
  const fetcher = options?.fetcher ?? globalThis.fetch.bind(globalThis);
  const response = await fetcher(url, {
    method: "GET",
    cache: "no-store",
    signal: options?.signal,
    headers: defaultAuthHeaders(),
  });
  if (!response.ok) {
    if (
      !options?.signal?.aborted &&
      (response.status === 400 ||
        response.status === 403 ||
        response.status === 409 ||
        response.status === 410)
    ) {
      clearClaimEvidenceCache({
        accountScope: scope.accountScope,
        chatId: scope.chatId,
        executionId: scope.executionId,
        artifactId: scope.artifactId,
        viewId: scope.viewId,
      });
    }
    throw accessErrorFromStatus(response.status);
  }
  validateResponseHeaders(response, validRef.content_sha256, validRef.view_id);
  const rawText = await response.text();
  let parsed: unknown;
  try {
    parsed = parseStrictC3Json(rawText);
  } catch {
    throw new ClaimEvidenceIntegrityError(
      "invalid_page",
      "Claim-evidence page is not valid strict JSON"
    );
  }
  const decodedPage = decodeEvidencePage(parsed);
  if (!decodedPage.ok) {
    throw new ClaimEvidenceIntegrityError(
      "invalid_page",
      "Claim-evidence page failed contract validation"
    );
  }
  const page = decodedPage.value;
  if (
    page.view !== view ||
    page.claim_id !== claim_id ||
    page.verification_id !== validRef.verification_id ||
    page.view_id !== validRef.view_id ||
    page.content_sha256 !== validRef.content_sha256 ||
    !answerIdentityEqual(page.answer_identity, validRef.answer_identity)
  ) {
    throw new ClaimEvidenceIntegrityError(
      "identity_mismatch",
      "Claim-evidence page identity does not match requested reference"
    );
  }
  if (
    options?.expectedOffset !== undefined &&
    page.offset !== options.expectedOffset
  ) {
    throw new ClaimEvidenceIntegrityError(
      "non_contiguous_page",
      "Claim-evidence page offset is not contiguous"
    );
  }
  let canonicalWithoutDigest: string;
  try {
    canonicalWithoutDigest = canonicalizeC3ObjectWithoutKeyFromRaw(
      rawText,
      "page_sha256"
    );
  } catch {
    throw new ClaimEvidenceIntegrityError(
      "invalid_page",
      "Claim-evidence page cannot be canonicalized"
    );
  }
  const computedSha = await sha256Hex(canonicalWithoutDigest);
  if (computedSha !== page.page_sha256) {
    throw new ClaimEvidenceIntegrityError(
      "page_digest_mismatch",
      "Claim-evidence page digest verification failed"
    );
  }

  if (cacheEpoch === epochAtStart && !options?.signal?.aborted) {
    pageCache.set(cacheKey, { meta: cacheMeta, page });
  }
  return page;
}

/** Clear stale cached pages and re-authorize an EvidenceRef via ?view=renew. */
export async function renewClaimView(
  ref: EvidenceRef,
  options?: RenewClaimViewOptions
): Promise<ViewRenewalResult> {
  const decodedRef = decodeEvidenceRef(ref);
  if (!decodedRef.ok) {
    throw new ClaimEvidenceIntegrityError(
      "invalid_ref",
      "Invalid claim-evidence reference"
    );
  }
  const validRef = decodedRef.value;
  const scope = refScopeMeta(validRef, options);
  clearClaimEvidenceCache({
    executionId: scope.executionId,
    verificationId: scope.verificationId,
  });
  const url = buildArtifactContentURL(validRef, { view: "renew" });
  const fetcher = options?.fetcher ?? globalThis.fetch.bind(globalThis);
  const response = await fetcher(url, {
    method: "GET",
    cache: "no-store",
    signal: options?.signal,
    headers: defaultAuthHeaders(),
  });
  if (!response.ok) {
    throw accessErrorFromStatus(response.status);
  }
  const rawText = await response.text();
  let parsed: unknown;
  try {
    parsed = parseStrictC3Json(rawText);
  } catch {
    throw new ClaimEvidenceIntegrityError(
      "invalid_page",
      "View renewal response is not valid strict JSON"
    );
  }
  const decoded = decodeViewRenewalResult(parsed);
  if (!decoded.ok) {
    throw new ClaimEvidenceIntegrityError(
      "invalid_page",
      "View renewal response failed contract validation"
    );
  }
  if (
    decoded.value.verification_id !== validRef.verification_id ||
    !answerIdentityEqual(
      decoded.value.claim_evidence_ref.answer_identity,
      validRef.answer_identity
    )
  ) {
    throw new ClaimEvidenceIntegrityError(
      "identity_mismatch",
      "Renewed view does not match original verification identity"
    );
  }
  validateResponseHeaders(
    response,
    decoded.value.claim_evidence_ref.content_sha256,
    decoded.value.claim_evidence_ref.view_id
  );
  return decoded.value;
}

/** Stream, verify exact size and SHA-256, and only then save the full C3 v2 bundle. */
export async function downloadVerifiedClaimEvidenceBundle(
  ref: EvidenceRef,
  options?: DownloadClaimEvidenceOptions
): Promise<VerifiedClaimEvidenceDownload> {
  const decodedRef = decodeEvidenceRef(ref);
  if (!decodedRef.ok) {
    throw new ClaimEvidenceIntegrityError(
      "invalid_ref",
      "Invalid claim-evidence reference"
    );
  }
  const validRef = decodedRef.value;
  const scope = refScopeMeta(validRef, options);
  const url = buildArtifactContentURL(validRef, {});
  const fetcher = options?.fetcher ?? globalThis.fetch.bind(globalThis);
  const response = await fetcher(url, {
    method: "GET",
    cache: "no-store",
    signal: options?.signal,
    headers: defaultAuthHeaders(),
  });
  if (!response.ok) {
    if (
      !options?.signal?.aborted &&
      (response.status === 400 ||
        response.status === 403 ||
        response.status === 409 ||
        response.status === 410)
    ) {
      clearClaimEvidenceCache({
        accountScope: scope.accountScope,
        chatId: scope.chatId,
        executionId: scope.executionId,
        artifactId: scope.artifactId,
        viewId: scope.viewId,
      });
    }
    throw accessErrorFromStatus(response.status);
  }
  validateResponseHeaders(response, validRef.content_sha256, validRef.view_id);
  const bytes = await readResponseBytes(response, validRef.size_bytes);
  if (bytes.byteLength !== validRef.size_bytes) {
    throw new ClaimEvidenceIntegrityError(
      "size_mismatch",
      `Expected ${validRef.size_bytes} bytes, received ${bytes.byteLength}`
    );
  }
  const digest = await sha256Hex(bytes);
  if (digest !== validRef.content_sha256) {
    throw new ClaimEvidenceIntegrityError(
      "digest_mismatch",
      "Downloaded bundle SHA-256 does not match reference digest"
    );
  }
  const safeName =
    (options?.fileName ?? `claim-evidence-${validRef.verification_id}.json`)
      .replace(/\\/g, "/")
      .split("/")
      .at(-1)
      ?.trim()
      .slice(0, 255) || "claim-evidence.json";
  const copy = new Uint8Array(bytes.byteLength);
  copy.set(bytes);
  const blob = new Blob([copy.buffer], {
    type: "application/json;charset=utf-8",
  });
  saveAs(blob, safeName);
  return {
    verified: true,
    sizeBytes: bytes.byteLength,
    contentSha256: digest,
    viewId: validRef.view_id,
    fileName: safeName,
  };
}

export interface OriginalCitationSummary {
  total: number;
  supported: number;
  contradicted: number;
  relatedOnly: number;
  inaccessible: number;
  unattempted: number;
  transientFailure: number;
  items: Array<
    OriginalCitationCheck & {
      claim_id: string;
      occurrence_id: string;
      section_id: string | null;
    }
  >;
}

/** Compute exact original-citation counts without mixing same-round or supplement rows. */
export function summarizeOriginalCitations(
  inventory: readonly ClaimInventoryItem[]
): OriginalCitationSummary {
  const summary: OriginalCitationSummary = {
    total: 0,
    supported: 0,
    contradicted: 0,
    relatedOnly: 0,
    inaccessible: 0,
    unattempted: 0,
    transientFailure: 0,
    items: [],
  };
  for (const claim of inventory) {
    for (const occ of claim.occurrences) {
      for (const cite of occ.original_citations) {
        summary.total += 1;
        if (cite.accessibility === "inaccessible") {
          summary.inaccessible += 1;
        } else if (cite.accessibility === "unattempted") {
          summary.unattempted += 1;
        } else if (cite.accessibility === "transient_failure") {
          summary.transientFailure += 1;
        } else if (cite.relation === "supports") {
          summary.supported += 1;
        } else if (cite.relation === "contradicts") {
          summary.contradicted += 1;
        } else if (cite.relation === "related_only") {
          summary.relatedOnly += 1;
        }
        summary.items.push({
          ...cite,
          claim_id: claim.claim_id,
          occurrence_id: occ.occurrence_id,
          section_id: occ.section_id,
        });
      }
    }
  }
  return summary;
}

export function isRowTraceable(row: ClaimEvidenceRow): boolean {
  return (
    row.doc_id !== null &&
    row.version !== null &&
    row.version_source !== null &&
    row.locator !== null &&
    row.locator.trim() !== "" &&
    row.locator !== "unlocated"
  );
}
