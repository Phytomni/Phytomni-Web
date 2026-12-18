import type { ChatContent, CitationDocument } from "../messageTypes";
import { decodeCitationPresentation } from "@/utils/citation-presentation";

// Check whether a string is valid JSON
export const isValidJSON = (str: string): boolean => {
  try {
    JSON.parse(str);
    return true;
  } catch {
    return false;
  }
};

/** Parse an agent answer into a record without exposing JSON.parse's any type. */
export function parseAgentAnswer(value: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(value);
    return isRecord(parsed) ? parsed : {};
  } catch {
    return {};
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function optionalStringValue(
  value: Record<string, unknown>,
  key: string
): string | undefined {
  const candidate = value[key];
  return typeof candidate === "string" ? candidate : undefined;
}

const CITATION_SCALAR_FIELDS = [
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
  "dl",
  "pm",
] as const;

function citationScalar(value: unknown): string | number | null | undefined {
  if (value === null) return null;
  if (
    typeof value === "string" &&
    [...value].length <= 512 &&
    !value.includes("\u0000")
  ) {
    return value;
  }
  if (
    typeof value === "number" &&
    Number.isFinite(value) &&
    (!Number.isInteger(value) || Number.isSafeInteger(value))
  ) {
    return value;
  }
  return undefined;
}

function decodeCitationDocument(value: unknown): CitationDocument {
  if (!isRecord(value)) return { citation: null };
  const row: CitationDocument = { citation: null };
  for (const key of CITATION_SCALAR_FIELDS) {
    const field = citationScalar(value[key]);
    if (field !== undefined) row[key] = field;
  }
  if (
    typeof value.formatted_citation === "string" &&
    [...value.formatted_citation].length <= 4096 &&
    !value.formatted_citation.includes("\u0000")
  ) {
    row.formatted_citation = value.formatted_citation;
  }
  if (typeof value.doi_missing === "boolean") {
    row.doi_missing = value.doi_missing;
  }

  // Presentation is server-derived. Metadata and formatted text are never
  // reinterpreted as bibliography markup on the client.
  row.citation = decodeCitationPresentation(value.citation);
  return row;
}

/** Preserve source-array positions and expose only citation allowlist fields. */
export function decodeCitationDocuments(
  value: unknown
): CitationDocument[] | undefined {
  if (!Array.isArray(value)) return undefined;
  return Array.from(value, decodeCitationDocument);
}

// Convert data into Element Plus Table format
export interface TableDataInput {
  title?: string;
  headers: readonly string[];
  rows: readonly unknown[][];
}

export interface TableHeader {
  prop: string;
  label: string;
}

export interface TableMessagePresentation {
  content: Array<Record<string, unknown>>;
  tableHeaders: TableHeader[];
  tableCaption?: string;
  original: string;
}

const MAX_VISIBLE_TABLE_JSON_CHARS = 16 * 1024 * 1024;
const MAX_VISIBLE_TABLE_HEADERS = 256;
const MAX_VISIBLE_TABLE_ROWS = 100_000;
const MAX_VISIBLE_TABLE_HEADER_CHARS = 512;
const MAX_VISIBLE_TABLE_CELL_CHARS = 8192;
const UNSAFE_TABLE_PROP_NAMES = new Set([
  "__proto__",
  "constructor",
  "prototype",
]);

function isVisibleTableCell(value: unknown): boolean {
  return (
    value === null ||
    typeof value === "boolean" ||
    (typeof value === "number" &&
      Number.isFinite(value) &&
      (!Number.isInteger(value) || Number.isSafeInteger(value))) ||
    (typeof value === "string" &&
      [...value].length <= MAX_VISIBLE_TABLE_CELL_CHARS)
  );
}

/** Build deterministic, collision-free column props while keeping display labels intact. */
export function buildTableHeaders(headers: readonly string[]): TableHeader[] {
  const seen = new Set<string>();
  return headers.map((header, index) => {
    const rawBase = header
      .trim()
      .replace(/[\s.[\]]+/g, "_")
      .toLowerCase();
    const base =
      rawBase === "" || UNSAFE_TABLE_PROP_NAMES.has(rawBase)
        ? `col_${index}`
        : rawBase;
    let prop = base;
    if (seen.has(prop)) {
      let suffix = index;
      prop = `${base}__${suffix}`;
      while (seen.has(prop)) {
        suffix += 1;
        prop = `${base}__${suffix}`;
      }
    }
    seen.add(prop);
    return { prop, label: header };
  });
}

function normalizeTableCell(value: unknown): string | number | boolean {
  if (value === null || value === undefined) return "";
  if (typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : "";
  if (typeof value === "string") return value;
  return "";
}

/** Build normalized table rows and collision-free headers from a decoded table input. */
export function tablePresentationFromInput(
  data: TableDataInput,
  original: string
): TableMessagePresentation {
  const tableHeaders = buildTableHeaders(data.headers);
  const content = data.rows.map((row) => {
    const obj: Record<string, unknown> = {};
    tableHeaders.forEach((header, index) => {
      obj[header.prop] = normalizeTableCell(row[index]);
    });
    return obj;
  });
  const title = data.title?.trim();
  return {
    content,
    tableHeaders,
    ...(title ? { tableCaption: title } : {}),
    original,
  };
}

/** Decode the complete DataAgent display document from V2 message content. */
export function decodeTableMessagePresentation(
  value: unknown
): TableMessagePresentation | undefined {
  if (
    typeof value !== "string" ||
    value.length === 0 ||
    value.length > MAX_VISIBLE_TABLE_JSON_CHARS
  ) {
    return undefined;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(value) as unknown;
  } catch {
    return undefined;
  }
  if (!isRecord(parsed)) return undefined;
  const headers = parsed.headers;
  const rows = parsed.rows;
  if (
    !Array.isArray(headers) ||
    headers.length === 0 ||
    headers.length > MAX_VISIBLE_TABLE_HEADERS ||
    !headers.every(
      (header): header is string =>
        typeof header === "string" &&
        header.length > 0 &&
        [...header].length <= MAX_VISIBLE_TABLE_HEADER_CHARS
    ) ||
    !Array.isArray(rows) ||
    rows.length > MAX_VISIBLE_TABLE_ROWS ||
    !rows.every(
      (row): row is unknown[] =>
        Array.isArray(row) &&
        row.length === headers.length &&
        row.every(isVisibleTableCell)
    )
  ) {
    return undefined;
  }
  const title = optionalStringValue(parsed, "title")?.trim();
  return tablePresentationFromInput(
    {
      ...(title ? { title } : {}),
      headers,
      rows,
    },
    value
  );
}

/** Decode the table shape before it reaches Element Plus table rendering. */
export function decodeTableDataInput(value: unknown): TableDataInput {
  if (!isRecord(value)) return { headers: [], rows: [] };
  const headers = value.headers;
  const rows = value.rows;
  if (
    !Array.isArray(headers) ||
    !headers.every((item): item is string => typeof item === "string") ||
    !Array.isArray(rows)
  ) {
    return { headers: [], rows: [] };
  }
  const title = optionalStringValue(value, "title")?.trim();
  return {
    ...(title ? { title } : {}),
    headers,
    rows: rows.filter((item): item is unknown[] => Array.isArray(item)),
  };
}

export const convertToTableData = (
  data: TableDataInput
): Array<Record<string, unknown>> => {
  return tablePresentationFromInput(data, "").content;
};

function escapeTSVCell(value: unknown): string {
  const raw =
    value === null || value === undefined
      ? ""
      : typeof value === "string"
        ? value
        : typeof value === "number" || typeof value === "boolean"
          ? String(value)
          : "";
  const normalized = raw.replace(/\r\n|\r/g, "\n");
  if (/[\t\n"]/.test(normalized)) {
    return `"${normalized.replace(/"/g, '""')}"`;
  }
  return normalized;
}

/** Format a DataAgent table as RFC-4180 escaped TSV in displayed column order. */
export function formatTableAsTSV(
  headers: readonly TableHeader[] | undefined,
  rows: ChatContent | readonly Record<string, unknown>[] | undefined,
  fallbackOriginal?: string
): string {
  let effectiveHeaders = headers && headers.length > 0 ? headers : undefined;
  let effectiveRows = Array.isArray(rows) ? rows.filter(isRecord) : undefined;

  const trimmedFallback =
    typeof fallbackOriginal === "string" ? fallbackOriginal.trim() : "";
  const parsedFallback =
    trimmedFallback !== "" ? parseAgentAnswer(trimmedFallback) : undefined;
  const hasJsonHeadersField =
    parsedFallback !== undefined &&
    Object.prototype.hasOwnProperty.call(parsedFallback, "headers") &&
    Array.isArray(parsedFallback.headers);

  if (
    hasJsonHeadersField &&
    (parsedFallback.headers as unknown[]).length === 0
  ) {
    return "";
  }

  if (
    (!effectiveHeaders || effectiveRows === undefined) &&
    parsedFallback !== undefined
  ) {
    const fallbackInput = decodeTableDataInput(parsedFallback);
    if (fallbackInput.headers.length > 0) {
      const presentation = tablePresentationFromInput(
        fallbackInput,
        fallbackOriginal ?? ""
      );
      effectiveHeaders = effectiveHeaders ?? presentation.tableHeaders;
      effectiveRows = effectiveRows ?? presentation.content;
    }
  }

  if (effectiveRows === undefined) {
    if (
      !hasJsonHeadersField &&
      typeof fallbackOriginal === "string" &&
      trimmedFallback !== ""
    ) {
      return fallbackOriginal;
    }
  }

  if (!effectiveHeaders || effectiveHeaders.length === 0) {
    return hasJsonHeadersField ? "" : (fallbackOriginal ?? "");
  }

  const rowRecords = effectiveRows ?? [];
  const headerLine = effectiveHeaders
    .map((header) => escapeTSVCell(header.label))
    .join("\t");
  const dataLines = rowRecords.map((row) =>
    effectiveHeaders
      .map((header) =>
        escapeTSVCell(
          Object.prototype.hasOwnProperty.call(row, header.prop)
            ? row[header.prop]
            : ""
        )
      )
      .join("\t")
  );
  return [headerLine, ...dataLines].join("\n");
}

const TABLE_HEADER_ACRONYMS = new Set([
  "aa",
  "bp",
  "cds",
  "dna",
  "fpkm",
  "go",
  "gwas",
  "id",
  "ids",
  "kb",
  "kegg",
  "lncrna",
  "mb",
  "mirna",
  "mrna",
  "ncbi",
  "ncrna",
  "orf",
  "pdb",
  "qtl",
  "rna",
  "snp",
  "tpm",
]);

function formatTableHeaderToken(token: string, isFirst: boolean): string {
  const lower = token.toLowerCase();
  if (TABLE_HEADER_ACRONYMS.has(lower)) {
    if (lower === "id") return "ID";
    if (lower === "ids") return "IDs";
    return lower.toUpperCase();
  }
  if (isFirst) {
    return token.charAt(0).toUpperCase() + token.slice(1).toLowerCase();
  }
  return lower;
}

/** Turn machine column names into scanable labels. Leaves phrases with spaces. */
export function humanizeTableHeaderLabel(label: string): string {
  const trimmed = label.trim().replace(/\s+/g, " ");
  if (!trimmed) return trimmed;
  if (/\s/u.test(trimmed)) return trimmed;

  const stripped = trimmed.replace(/_t\d+$/iu, "");
  const tokens = stripped.split(/_+/u).filter(Boolean);
  if (tokens.length === 0) return trimmed;

  return tokens
    .map((token, index) => formatTableHeaderToken(token, index === 0))
    .join(" ");
}

export const formatFileSize = (size: number) => {
  if (size < 1024) {
    return size + " B";
  } else if (size < 1024 * 1024) {
    return (size / 1024).toFixed(2) + " KB";
  } else {
    return (size / (1024 * 1024)).toFixed(2) + " MB";
  }
};
