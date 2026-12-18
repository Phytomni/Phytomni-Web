import i18n from "@/locales";
import { safeHrefValue } from "@/utils/sanitize-markup";
import type { DisplayReference } from "@/utils/reference-renderer";

export interface CitationRun {
  text: string;
  bold?: boolean;
  italic?: boolean;
  vertical?: "superscript" | "subscript";
}

export interface CitationLink {
  label: string;
  href: string;
}

export interface CitationPresentation {
  runs: CitationRun[];
  links: CitationLink[];
}

export type ClaimRelation = "supports" | "conflicts" | "related" | "unlocated";

export interface ClaimEvidenceItem {
  claim_id: string;
  text: string;
  doc_id: string;
  version?: string;
  locator: string;
  relation: ClaimRelation;
  evidence_excerpt?: string;
  excerpt_redacted?: boolean;
  ref_index?: number;
}

export type ClaimEvidenceDecodeResult =
  { ok: true; value: ClaimEvidenceItem[] | undefined } | { ok: false };

export type CitationReferenceDecodeResult =
  | {
      ok: true;
      value: ReadonlyArray<Readonly<Record<string, unknown>>> | undefined;
    }
  | { ok: false };

const LINK_LABELS = new Set([
  "Article",
  "PubMed",
  "PubMed Central",
  "CAS",
  "ADS",
  "Google Scholar",
]);

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isCitationHref(href: string): boolean {
  if (
    !safeHrefValue(href) ||
    !/^https?:\/\//i.test(href) ||
    href.includes("\\") ||
    /\p{Cc}/u.test(href)
  )
    return false;
  try {
    const url = new URL(href);
    return (
      Boolean(url.hostname) &&
      !url.username &&
      !url.password &&
      !href.split("/")[2].includes("@") &&
      !/\p{Cc}/u.test(decodeURIComponent(href))
    );
  } catch {
    return false;
  }
}

/** Accept only canonical semantic data; never recover bibliography from metadata. */
export function decodeCitationPresentation(
  value: unknown
): CitationPresentation | null {
  if (
    !isRecord(value) ||
    Object.keys(value).some((key) => key !== "runs" && key !== "links") ||
    !Array.isArray(value.runs) ||
    value.runs.length > 256 ||
    !Array.isArray(value.links) ||
    value.links.length > 16
  )
    return null;
  const runs: CitationRun[] = [];
  let textLength = 0;
  for (const run of value.runs) {
    if (
      !isRecord(run) ||
      Object.keys(run).some(
        (key) =>
          key !== "text" &&
          key !== "bold" &&
          key !== "italic" &&
          key !== "vertical"
      ) ||
      typeof run.text !== "string" ||
      [...run.text].length > 4096 ||
      run.text.includes("\u0000") ||
      (run.bold !== undefined && typeof run.bold !== "boolean") ||
      (run.italic !== undefined && typeof run.italic !== "boolean") ||
      (run.vertical !== undefined &&
        run.vertical !== "superscript" &&
        run.vertical !== "subscript")
    )
      return null;
    textLength += [...run.text].length;
    if (textLength > 16_384) return null;
    runs.push({
      text: run.text,
      ...(run.bold !== undefined ? { bold: run.bold } : {}),
      ...(run.italic !== undefined ? { italic: run.italic } : {}),
      ...(run.vertical !== undefined ? { vertical: run.vertical } : {}),
    });
  }
  if (!runs.some((run) => run.text.trim())) return null;
  const links: CitationLink[] = [];
  for (const link of value.links) {
    if (
      !isRecord(link) ||
      Object.keys(link).some((key) => key !== "label" && key !== "href") ||
      typeof link.label !== "string" ||
      !LINK_LABELS.has(link.label) ||
      typeof link.href !== "string" ||
      [...link.href].length > 2048 ||
      !isCitationHref(link.href)
    )
      return null;
    links.push({ label: link.label, href: link.href });
  }
  return { runs, links };
}

const JOURNAL_CITATION_FIELDS = new Set([
  "title",
  "au",
  "ti",
  "so",
  "vl",
  "bp",
  "ep",
  "ar",
  "py",
  "di",
  "pm",
  "formatted_citation",
  "doi_missing",
  "citation",
]);

/**
 * Decode the finite citation row shared by execution events and ordered
 * history. Unknown/provider-only fields never enter reactive state.
 *
 * `citation` is optional only for rows persisted before the canonical
 * presentation contract was introduced. When present it must be valid; an
 * invalid canonical value fails the containing event/history response.
 */
export function decodeJournalCitationReferences(
  value: unknown
): CitationReferenceDecodeResult {
  if (value === undefined) {
    return { ok: true, value: undefined };
  }
  if (!Array.isArray(value) || value.length > 64) return { ok: false };

  const references: Array<Readonly<Record<string, unknown>>> = [];
  for (const reference of value) {
    if (
      !isRecord(reference) ||
      Object.keys(reference).some((key) => !JOURNAL_CITATION_FIELDS.has(key))
    ) {
      return { ok: false };
    }

    const decoded: Record<string, unknown> = {};
    for (const [key, field] of Object.entries(reference)) {
      if (key === "citation") {
        const citation = decodeCitationPresentation(field);
        if (!citation) return { ok: false };
        decoded.citation = citation;
        continue;
      }
      if (key === "doi_missing") {
        if (typeof field !== "boolean") return { ok: false };
        decoded.doi_missing = field;
        continue;
      }
      const limit = key === "formatted_citation" ? 4096 : 512;
      if (
        typeof field !== "string" ||
        [...field].length > limit ||
        field.includes("\u0000") ||
        (key !== "title" && field.length === 0)
      ) {
        return { ok: false };
      }
      decoded[key] = field;
    }
    references.push(decoded);
  }
  return { ok: true, value: references };
}

const MAX_CLAIM_EVIDENCE_ITEMS = 64;
const MAX_CLAIM_EVIDENCE_SHORT_CHARS = 512;
const MAX_CLAIM_EVIDENCE_LONG_CHARS = 4096;

const CLAIM_EVIDENCE_FIELDS = new Set([
  "claim_id",
  "text",
  "claim_text",
  "doc_id",
  "version",
  "locator",
  "relation",
  "evidence_excerpt",
  "excerpt_redacted",
  "ref_index",
]);

const CLAIM_RELATIONS = new Set<ClaimRelation>([
  "supports",
  "conflicts",
  "related",
  "unlocated",
]);

const FORBIDDEN_CLAIM_VALUE_PATTERNS = [
  /https?:\/\//i,
  /\bbearer\s+[a-z0-9._~+/=-]+/i,
  /\b(password|passwd|api[_-]?key|secret|token)\s*[:=]/i,
  /\b[a-z]:[\\/]/i,
  /(^|[^a-z0-9._-])\/(?:[a-z0-9._-]+\/)+[a-z0-9._-]+/i,
  /\b(?:javascript|vbscript|data|file):/i,
];

function hasForbiddenClaimValue(value: string): boolean {
  return (
    value.includes("\u0000") ||
    FORBIDDEN_CLAIM_VALUE_PATTERNS.some((pattern) => pattern.test(value))
  );
}

export function isUnknownClaimDocId(docId: string): boolean {
  const trimmed = docId.trim();
  return trimmed === "" || trimmed.toLowerCase() === "unknown";
}

/** Normalize claim-evidence relation; empty locators and unknown tokens become "unlocated". */
export function normalizeClaimRelation(
  relation: unknown,
  locator: string
): ClaimRelation {
  if (locator.trim() === "") {
    return "unlocated";
  }
  if (typeof relation !== "string") {
    return "unlocated";
  }
  const normalized = relation.trim().toLowerCase() as ClaimRelation;
  return CLAIM_RELATIONS.has(normalized) ? normalized : "unlocated";
}

function normalizeSingleClaimEvidence(
  item: ClaimEvidenceItem
): ClaimEvidenceItem {
  const claim_id = item.claim_id.trim();
  const text = item.text.trim();
  const doc_id = item.doc_id.trim();
  const version = item.version?.trim();
  const locator = item.locator.trim();
  const relation = normalizeClaimRelation(item.relation, locator);
  const excerptRedacted = item.excerpt_redacted;
  const rawExcerpt = item.evidence_excerpt?.trim();
  const evidence_excerpt =
    excerptRedacted === true || !rawExcerpt ? undefined : rawExcerpt;
  const ref_index =
    !isUnknownClaimDocId(doc_id) &&
    typeof item.ref_index === "number" &&
    Number.isSafeInteger(item.ref_index) &&
    item.ref_index >= 1
      ? item.ref_index
      : undefined;

  return {
    claim_id,
    text,
    doc_id,
    ...(version ? { version } : {}),
    locator,
    relation,
    ...(evidence_excerpt !== undefined ? { evidence_excerpt } : {}),
    ...(excerptRedacted !== undefined
      ? { excerpt_redacted: excerptRedacted }
      : {}),
    ...(ref_index !== undefined ? { ref_index } : {}),
  };
}

/** Deduplicate claim evidence by composite key (claim_id, doc_id, version, locator). */
export function deduplicateClaimEvidence(
  items: readonly ClaimEvidenceItem[]
): ClaimEvidenceItem[] {
  const out: ClaimEvidenceItem[] = [];
  const indexByKey = new Map<string, number>();

  for (const rawItem of items) {
    const normalized = normalizeSingleClaimEvidence(rawItem);
    const key = `${normalized.claim_id}\0${normalized.doc_id}\0${normalized.version ?? ""}\0${normalized.locator}`;
    const existingIdx = indexByKey.get(key);
    if (existingIdx !== undefined) {
      const existing = out[existingIdx];
      if (normalized.excerpt_redacted === true) {
        existing.excerpt_redacted = true;
        delete existing.evidence_excerpt;
      } else if (
        existing.excerpt_redacted !== true &&
        !existing.evidence_excerpt &&
        normalized.evidence_excerpt
      ) {
        existing.evidence_excerpt = normalized.evidence_excerpt;
      }
      if (
        existing.ref_index === undefined &&
        normalized.ref_index !== undefined
      ) {
        existing.ref_index = normalized.ref_index;
      }
      if (
        existing.relation === "unlocated" &&
        normalized.relation !== "unlocated"
      ) {
        existing.relation = normalized.relation;
      }
      continue;
    }
    indexByKey.set(key, out.length);
    out.push(normalized);
  }

  return out;
}

function readOptionalClaimString(
  record: Record<string, unknown>,
  key: string,
  maxLength: number
): { ok: true; value: string } | { ok: false } {
  if (!Object.prototype.hasOwnProperty.call(record, key)) {
    return { ok: true, value: "" };
  }
  const raw = record[key];
  if (raw === undefined || raw === null) {
    return { ok: true, value: "" };
  }
  if (
    typeof raw !== "string" ||
    [...raw].length > maxLength ||
    hasForbiddenClaimValue(raw)
  ) {
    return { ok: false };
  }
  return { ok: true, value: raw.trim() };
}

function decodeSingleClaimEvidence(
  raw: unknown,
  strictKeys: boolean
): { ok: true; value: ClaimEvidenceItem } | { ok: false } {
  if (!isRecord(raw)) return { ok: false };
  if (
    strictKeys &&
    Object.keys(raw).some((key) => !CLAIM_EVIDENCE_FIELDS.has(key))
  ) {
    return { ok: false };
  }

  const claimId = readOptionalClaimString(
    raw,
    "claim_id",
    MAX_CLAIM_EVIDENCE_SHORT_CHARS
  );
  const textField = readOptionalClaimString(
    raw,
    "text",
    MAX_CLAIM_EVIDENCE_LONG_CHARS
  );
  const claimTextField = readOptionalClaimString(
    raw,
    "claim_text",
    MAX_CLAIM_EVIDENCE_LONG_CHARS
  );
  const docId = readOptionalClaimString(
    raw,
    "doc_id",
    MAX_CLAIM_EVIDENCE_SHORT_CHARS
  );
  const version = readOptionalClaimString(
    raw,
    "version",
    MAX_CLAIM_EVIDENCE_SHORT_CHARS
  );
  const locator = readOptionalClaimString(
    raw,
    "locator",
    MAX_CLAIM_EVIDENCE_SHORT_CHARS
  );
  const relation = readOptionalClaimString(
    raw,
    "relation",
    MAX_CLAIM_EVIDENCE_SHORT_CHARS
  );
  const excerpt = readOptionalClaimString(
    raw,
    "evidence_excerpt",
    MAX_CLAIM_EVIDENCE_LONG_CHARS
  );

  if (
    !claimId.ok ||
    !textField.ok ||
    !claimTextField.ok ||
    !docId.ok ||
    !version.ok ||
    !locator.ok ||
    !relation.ok ||
    !excerpt.ok
  ) {
    return { ok: false };
  }

  const text = textField.value || claimTextField.value;
  if (!claimId.value || !text) {
    return { ok: false };
  }

  let excerptRedacted: boolean | undefined;
  if (
    Object.prototype.hasOwnProperty.call(raw, "excerpt_redacted") &&
    raw.excerpt_redacted !== undefined &&
    raw.excerpt_redacted !== null
  ) {
    if (typeof raw.excerpt_redacted !== "boolean") {
      return { ok: false };
    }
    excerptRedacted = raw.excerpt_redacted;
  }

  let refIndex: number | undefined;
  if (
    Object.prototype.hasOwnProperty.call(raw, "ref_index") &&
    raw.ref_index !== undefined &&
    raw.ref_index !== null
  ) {
    if (
      typeof raw.ref_index !== "number" ||
      !Number.isSafeInteger(raw.ref_index) ||
      raw.ref_index < 1
    ) {
      return { ok: false };
    }
    refIndex = raw.ref_index;
  }

  return {
    ok: true,
    value: normalizeSingleClaimEvidence({
      claim_id: claimId.value,
      text,
      doc_id: docId.value,
      ...(version.value ? { version: version.value } : {}),
      locator: locator.value,
      relation: normalizeClaimRelation(relation.value, locator.value),
      ...(excerptRedacted === true || !excerpt.value
        ? {}
        : { evidence_excerpt: excerpt.value }),
      ...(excerptRedacted !== undefined
        ? { excerpt_redacted: excerptRedacted }
        : {}),
      ...(refIndex !== undefined ? { ref_index: refIndex } : {}),
    }),
  };
}

/**
 * Strict trust-boundary decoder for V2 execution events and ordered history.
 * Unknown keys, unsafe URLs/schemes, and malformed fields fail closed.
 */
export function decodeClaimEvidenceStrict(
  raw: unknown
): ClaimEvidenceDecodeResult {
  if (raw === undefined || raw === null) {
    return { ok: true, value: undefined };
  }
  if (!Array.isArray(raw) || raw.length > MAX_CLAIM_EVIDENCE_ITEMS) {
    return { ok: false };
  }
  const items: ClaimEvidenceItem[] = [];
  for (const entry of raw) {
    const decoded = decodeSingleClaimEvidence(entry, true);
    if (!decoded.ok) return { ok: false };
    items.push(decoded.value);
  }
  return { ok: true, value: deduplicateClaimEvidence(items) };
}

/**
 * Decode claim_evidence arrays across blocking, AG-UI, and history boundaries.
 * Strips unknown keys, normalizes relations, blanks redacted excerpts, and
 * deduplicates by (claim_id, doc_id, version, locator).
 */
export function decodeClaimEvidenceList(
  raw: unknown
): ClaimEvidenceItem[] | undefined {
  if (!Array.isArray(raw)) {
    return undefined;
  }
  const items: ClaimEvidenceItem[] = [];
  for (const entry of raw.slice(0, MAX_CLAIM_EVIDENCE_ITEMS)) {
    const decoded = decodeSingleClaimEvidence(entry, false);
    if (decoded.ok) {
      items.push(decoded.value);
    }
  }
  return deduplicateClaimEvidence(items);
}

/**
 * Resolve a safe 1-based reference index only when doc_id is known and the
 * target doc_list contains that position.
 */
export function resolveClaimEvidenceRefIndex(
  item: Pick<ClaimEvidenceItem, "doc_id" | "ref_index">,
  docListLength: number
): number | undefined {
  if (
    isUnknownClaimDocId(item.doc_id) ||
    typeof item.ref_index !== "number" ||
    !Number.isSafeInteger(item.ref_index) ||
    item.ref_index < 1 ||
    !Number.isSafeInteger(docListLength) ||
    item.ref_index > docListLength
  ) {
    return undefined;
  }
  return item.ref_index;
}

/** The canonical sentence excludes numbering and the separate link line. */
export function citationPlainText(presentation: CitationPresentation): string {
  return presentation.runs.map((run) => run.text).join("");
}

/** Serialize semantic emphasis, not bibliographic rules. */
export function citationMarkdown(presentation: CitationPresentation): string {
  const runs: CitationRun[] = [];
  for (const run of presentation.runs) {
    const previous = runs[runs.length - 1];
    if (
      previous &&
      Boolean(previous.bold) === Boolean(run.bold) &&
      Boolean(previous.italic) === Boolean(run.italic) &&
      previous.vertical === run.vertical
    )
      previous.text += run.text;
    else runs.push({ ...run });
  }
  let lineStart = true;
  const inline = (text: string) =>
    text.replace(/[\\`*_\[\]()<> &|~$]/g, (char) =>
      char === " " ? char : "\\" + char
    );
  const escape = (text: string): string =>
    text
      .split("\n")
      .map((line, index) => {
        if (index > 0) lineStart = true;
        let escaped = inline(line);
        if (lineStart && line) {
          if (line.startsWith(" ")) escaped = "&#32;" + inline(line.slice(1));
          else if (line.startsWith("\t"))
            escaped = "&#9;" + inline(line.slice(1));
          else if (/^\d{1,9}[.)](?:[ \t]|$)/.test(line))
            escaped = inline(line).replace(/^(\d+)(\\?)([.)])/, "$1\\$3");
          else if (/^[#\-+=]/.test(line)) escaped = "\\" + escaped;
        }
        if (line) lineStart = false;
        return escaped;
      })
      .join("\n");
  const fragments: {
    text: string;
    marker: string;
    vertical?: CitationRun["vertical"];
  }[] = [];
  const append = (
    text: string,
    strength = 0,
    vertical?: CitationRun["vertical"]
  ) => {
    if (!text) return;
    const previous = fragments[fragments.length - 1];
    // Different adjacent styles must not merge into one delimiter run.
    const delimiter = previous?.marker.startsWith("*") ? "_" : "*";
    let escaped = escape(text);
    if (vertical) {
      escaped = escaped.replace(/\r/g, "&#13;").replace(/\n/g, "&#10;");
      if (strength)
        escaped = escaped.replace(/^\s+|\s+$/g, (space) =>
          Array.from(
            space,
            (character) => `&#${character.codePointAt(0)};`
          ).join("")
        );
      lineStart = false;
    }
    fragments.push({
      text: escaped,
      marker: delimiter.repeat(strength),
      ...(vertical ? { vertical } : {}),
    });
  };
  for (const run of runs) {
    if (run.vertical) {
      append(
        run.text,
        run.bold && run.italic ? 3 : run.bold ? 2 : run.italic ? 1 : 0,
        run.vertical
      );
      continue;
    }
    if (!run.bold && !run.italic) {
      append(run.text);
      continue;
    }
    // Emphasis is inline: close and reopen it across line/paragraph breaks.
    for (const line of run.text.split(/(\n)/)) {
      const core = line.trim();
      if (!core) append(line);
      else {
        const start = line.indexOf(core);
        append(line.slice(0, start));
        append(core, run.bold && run.italic ? 3 : run.bold ? 2 : 1);
        append(line.slice(start + core.length));
      }
    }
  }
  const ordinary = (char: string) => char && !/[\s\p{P}\p{S}]/u.test(char);
  for (let index = 0; index < fragments.length; index++) {
    const fragment = fragments[index];
    if (!fragment.marker || fragment.vertical) continue;
    // CommonMark flanking uses source characters, before entity decoding.
    // Encode the outside letter when a punctuation edge would stop emphasis.
    for (const side of [-1, 1]) {
      const neighbor = fragments[index + side];
      if (!neighbor || neighbor.marker || neighbor.vertical) continue;
      const chars = Array.from(neighbor.text);
      const offset = side < 0 ? chars.length - 1 : 0;
      const content = Array.from(fragment.text);
      const inside = side < 0 ? 0 : content.length - 1;
      const edge = content[inside];
      if (
        ordinary(chars[offset]) &&
        (!ordinary(edge) || fragment.marker[0] === "_")
      ) {
        chars[offset] = `&#${chars[offset].codePointAt(0)};`;
        neighbor.text = chars.join("");
        // Underscores additionally forbid letter-to-letter intraword edges.
        if (fragment.marker[0] === "_" && ordinary(edge)) {
          content[inside] = `&#${edge.codePointAt(0)};`;
          fragment.text = content.join("");
        }
      }
    }
  }
  const sentence = fragments
    .map(({ text, marker, vertical }) => {
      const content = marker + text + marker;
      if (!vertical) return content;
      const tag = vertical === "superscript" ? "sup" : "sub";
      return `<${tag}>${content}</${tag}>`;
    })
    .join("");
  const links = presentation.links
    .map((link) => {
      const href = link.href
        .replace(/[<>"\s]/g, (char) => encodeURIComponent(char))
        .replace(/&/g, "&amp;");
      const destination = /[()]/.test(href) ? `<${href}>` : href;
      return `[${link.label}](${destination})`;
    })
    .join(" · ");
  return sentence + (links ? "\n\n" + links : "");
}

export function referenceListPlainText(
  rows: readonly DisplayReference[]
): string {
  return rows
    .map((row) => {
      if (!row.citation)
        return `${row.index}. ${i18n.global.t("chat.referenceUnavailable")}`;
      const links = row.citation.links
        .map((link) => `${link.label}: ${link.href}`)
        .join("\n");
      return (
        `${row.index}. ${citationPlainText(row.citation)}` +
        (links ? "\n" + links : "")
      );
    })
    .join("\n\n");
}

export function referenceListMarkdown(
  rows: readonly DisplayReference[]
): string {
  return rows
    .map((row) => {
      const text = row.citation
        ? citationMarkdown(row.citation)
        : i18n.global.t("chat.referenceUnavailable");
      const indent = " ".repeat(String(row.index).length + 2);
      return `${row.index}. ` + text.replace(/\n([^\n])/g, `\n${indent}$1`);
    })
    .join("\n\n");
}
