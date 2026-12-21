# Claim-evidence semantics (v2, Draft)

This document defines the cross-repository contract rules for
`claim-evidence/v2` (`schema_version = 2`, status **Draft**). Version 2 is
independent of Execution V2 and of the cross-repo registry document revision.
Frozen `docs/contracts/claim-evidence/v1/` remains archived and unchanged.

## 1. Identity and two-table structure

- `AnswerIdentityV2` binds an answer to `execution_id`, `message_id`,
  `output_revision`, and `answer_sha256` within an owner scope.
- `AnswerIdentityNonV2` binds an answer to `(answer_id, answer_sha256)`.
- `answer_sha256` is the bare 64-char lowercase SHA-256 of the raw answer
  UTF-8 bytes before citation stripping, whitespace folding, or Unicode
  normalization. Occurrence `[start, end)` spans use Unicode code points.
- Within one record (`verification_id`), `claim_id` maps uniquely to one `text`
  and each `claim_evidence` row is uniquely keyed by `claim_id`, `doc_id`,
  `version`, and `locator`. Contradictory keys emit `identifier_conflict`.
- `record_kind = "initial"` forbids `parent_verification_id`,
  `parent_binding`, and `source_scope = "supplement"`. `supplement` and
  `recheck` require a distinct `parent_verification_id`.
- `doc_id = null` is valid only when `relation = "unsupported"` and the claim
  has `check_status = "complete"`. All document fields (`version`,
  `version_source`, `version_byte_length`, `locator`, `snippet`, `doc_title`)
  must be `null`, and no other evidence row may coexist for that claim.
- Claims with `check_status` in `not_requested`, `out_of_scope`, or
  `no_checkable_material` reject all literature evidence rows.
- `version` and `version_source` are either both set or both `null`.
  `version_source = "content_hash"` requires a 64-char lowercase SHA-256 in
  `version` and positive `version_byte_length`; otherwise
  `version_byte_length` must be `null`.
- `snippet` holds at most 280 Unicode code points and may be omitted for
  visibility without altering `relation`. Legacy aliases (`claim_text`,
  `doc_version`, `claims`, `evidence_excerpt`) are rejected everywhere.

## 2. Tri-state outer delivery override

`ClaimEvidenceDeliveryEnvelope` uses three mutually exclusive states:

- `inline`: allowed **only** for `AnswerIdentityNonV2` when the full encoded
  bundle fits channel limits. Requires `bundle` and `transport_metadata`
  matching canonical byte length, SHA-256, `claim_count`, and `row_count`.
  Forbids `claim_evidence_ref` and `unavailable_reason`.
- `reference`: required for oversized non-V2 payloads and all available
  Execution V2 results. Requires `claim_evidence_ref` (`EvidenceRef`). Forbids
  `bundle` (including truncated arrays), `transport_metadata`, and
  `unavailable_reason`.
- `unavailable`: requires non-blank `unavailable_reason`. Forbids `bundle`
  (including empty tables), `transport_metadata`, and `claim_evidence_ref`.

Execution V2 forbids `inline` in both `ClaimEvidenceDeliveryEnvelope` and
`ReviewVerificationBinding`. Legacy uncollected messages sit outside
`EvidenceBundle` as `LegacyUncollectedEnvelope` (`status = "unverified"`,
`reason = "legacy_not_collected"`) and never imply `unsupported`.

## 3. Workflow boundaries (D32 and E1-E3)

- **D32 (inaccessible original citation):** When every original citation is
  attempted and confirmed inaccessible with a non-blank `inaccessible_reason`,
  `relation` stays `null` (never `supports`/`contradicts`). The claim workflow
  may reach `complete` while the citation remains unverified in the original
  citation denominator.
- **E1 (no checkable material):** A claim backed only by database annotations
  with no valid literature and no supplement authorization uses
  `check_status = "no_checkable_material"` and zero evidence rows. It does not
  emit `unsupported`.
- **E2 (human review vs verification):** Human draft approval binds the exact
  `answer_identity`, `answer_sha256`, `verification_id`, and `delivery_state`
  via `ReviewVerificationBinding`. Approving text with `unavailable` or
  `incomplete` verification preserves the gap and never waives required checks.
- **E3 (scoping):** `VerificationRequest` splits `request_kind = "initial"`
  (`mode` in `auto`/`all`/`selected`, optional `supplement`) from
  `request_kind = "recheck"` (`recheck_of` only). `mode = "selected"` requires
  non-empty `targets`; section selection scopes occurrences before dedup.

## 4. Pagination, view renewal, and cross-revision rules

- `EvidencePage` separates `view = "inventory"` (`claim_id = null`, items are
  `ClaimInventoryItem`) from `view = "detail"` (`claim_id` set, items are
  `ClaimEvidenceRow` matching `claim_id`). `offset + len(items) <= total`;
  `next_cursor` is `null` iff `offset + len(items) == total`. `page_sha256` is
  the canonical SHA-256 of the page object excluding `page_sha256` itself.
- `ViewRenewalResult` re-issues an authorized `EvidenceRef` for the same
  `verification_id` and discloses `redacted_material_count` plus
  `missing_material_reasons` when materials are revoked or redacted.
- **S20 (cross-revision order):** Older `output_revision` frames arriving after
  a newer revision are archived and must not overwrite the active revision.
- **S19 (size boundary):** Bundles exceeding the 16,384-byte V2 event limit
  must travel as `EvidenceRef` without dropping `contradicts` rows.
  `s19_size_boundary_recipe.json` is self-contained inside this pack: it carries
  all bundle, `claim_defaults`, `occurrence_defaults`, and `row_defaults`
  fields, `pad_char`, `snippet_pad_length`, and `row_groups` using literal
  `{index}` (zero-padded to `index_width`), `{locator_index}`, and `{pad}`
  placeholders. Reconstructing it puts `contradicts` rows past byte 16,384 so
  prefix truncation is caught without committing large files.

## 5. Canonical JSON (S21) and Web JSONL export

- Canonical bytes are UTF-8, no BOM, no trailing newline, compact separators
  `(",", ":")`, `ensure_ascii = false`, keys sorted by Unicode code point, no
  HTML escaping, and no Unicode normalization. Strings use RFC 8259 shorthand
  escapes (`\"`, `\\`, `\b`, `\f`, `\n`, `\r`, `\t`) and lowercase `\u00xx` for
  other `0x00..0x1f` controls, with no escaping of `<`, `>`, `&`, or `/`.
- Strict decoding rejects duplicate keys, BOM, `NaN`, `Infinity`, `-Infinity`,
  overflowing floats, malformed UTF-8, and unpaired surrogates.
- Float-typed values retain float spelling (e.g. `1.0`, `600.0`, `-0.0`) while
  integer-typed values emit integer spelling (`1`).
- Web JSONL exports group lines by contiguous `record_seq` (`1..R`). Each
  record contains contiguous `line_seq` (`1..line_count`): one `header`, zero
  or more `claim` lines, zero or more `evidence` lines (all `claim` before
  `evidence`), and one `end` line.
- `header` and `end` must agree on `batch_id`, `verification_id`,
  `provenance_scope`, `bundle_state`, `claim_count`, `row_count`, and
  `content_sha256`, with `line_count = 2 + claim_count + row_count`.
- `bundle_state = "present"` requires `claim_count + row_count > 0`; `"empty"`
  requires both counts zero and forbids `claim`/`evidence` lines; `"unverified"`
  requires `inventory_status = "not_collected"`, `verification_status` not in
  `("complete", "running")`, null record metadata, and zero counts.

## 6. Error codes and fixture classification

Only two controlled reason codes are emitted:

- `invalid_format`: schema, type, enum, required-key, legacy-alias, strict
  JSON, span, digest, count, state-matrix, or orphan foreign-key violation.
- `identifier_conflict`: duplicate or contradictory identity (`claim_id`,
  `occurrence_id`, `(claim_id, doc_id, version, locator)`, `parent_verification`
  self-link, mismatched `row.text`, or mismatched `answer_sha256`/ref identity).

Each entry in `expected/vectors.json` declares its exact `kind`:

| Kind                   | Meaning                                            |
| ---------------------- | -------------------------------------------------- |
| `bundle`               | Standalone `EvidenceBundle` JSON payload           |
| `ref`                  | Standalone `EvidenceRef` artifact reference        |
| `delivery_envelope`    | Outer `ClaimEvidenceDeliveryEnvelope`              |
| `legacy_uncollected`   | Outer `LegacyUncollectedEnvelope` (S6)             |
| `verification_request` | `VerificationRequest` (initial or recheck)         |
| `evidence_page`        | Paginated `EvidencePage` (inventory or detail)     |
| `view_renewal`         | `ViewRenewalResult` after re-authorization         |
| `review_binding`       | `ReviewVerificationBinding` for draft approval     |
| `jsonl_export`         | Multi-line Web export of `ClaimExportLine` records |
| `s19_recipe`           | Deterministic offline S19 reconstruction input     |
| `s21_vectors`          | Canonical JSON strings and expected SHA-256 values |
| `s21_invalid_json`     | Raw `.txt` bytes violating strict JSON syntax      |

Cross-language consumers must match `expected_reason_code` verbatim; field path
comparisons use the Bot validator's dotted/bracket path convention.
