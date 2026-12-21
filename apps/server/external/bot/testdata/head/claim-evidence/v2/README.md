# Claim-evidence contract (v2, Draft)

Status: **Draft** (`schema_version = 2`, pre-freeze definition candidate — not
yet frozen or published). This directory defines synthetic offline test vectors
and schemas, not a live runtime delivery bundle.

Producer: Phytomni-Bot (`contracts/claim_evidence.py`,
`_claim_evidence_core.py`, `_claim_evidence_envelopes.py`). Downstream
consumers are Phytomni-Web (authorized forwarding, paginated UI reading, draft
review binding, and JSONL export) and Phytomni-Manuscript (independent
collection, lineage checks, and blinded adjudication). Consumers vendor this
pack read-only by full commit SHA and verify `MANIFEST.sha256`.

## Change rationale vs frozen v1

The frozen v1 pack (`docs/contracts/claim-evidence/v1/`, left untouched) only
documented a flat list sample using legacy keys (`claim_text`, `doc_version`,
`claims`). Version 2 introduces:

- A closed two-table bundle (`claim_inventory` and `claim_evidence`) with
  explicit `answer_identity` (`v2` vs `non_v2`) and Unicode code-point spans.
- Strict version triplets (`version`, `version_source`, `version_byte_length`),
  per-occurrence original citation checks, and controlled reason codes
  (`invalid_format`, `identifier_conflict`).
- Tri-state outer delivery (`inline`, `reference`, `unavailable`) prohibiting
  `inline` for Execution V2, `reference` plus truncated arrays, and
  `unavailable` plus empty tables.
- Dedicated models for legacy uncollected messages (`LegacyUncollectedEnvelope`
  outside `EvidenceBundle`), verification requests (`initial` vs `recheck_of`),
  paginated reads (`EvidencePage`), view renewal (`ViewRenewalResult`), draft
  approval bindings (`ReviewVerificationBinding`), and Web JSONL exports.

## Pack layout

- `schema.json` — generated from `ClaimEvidenceContractV2Schema`; do not
  hand-edit. The root wrapper indexes all v2 wire models in `$defs` and is not
  itself a single wire payload.
- `semantics.md` — normative rules, fixture kind classification, canonical JSON
  encoding, JSONL sequence invariants, and boundary definitions (D32, E1–E3).
- `fixtures/valid/` — compact synthetic valid samples and offline S19/S21
  inputs.
- `fixtures/invalid/` — targeted invalid samples (`.txt` holds raw payloads
  that violate RFC 8259 syntax so repository JSON hooks stay clean).
- `expected/vectors.json` — independently reviewed expected verdicts, digests,
  counts, `reason_code`, `field_path`, S19/S20 expectations, and S21 vectors.
- `MANIFEST.sha256` — SHA-256 inventory covering every file except itself.

Regenerate schema and field tables with
`PYTHONPATH=src uv run --no-sync python scripts/export_contract_schemas.py`,
then refresh the manifest with
`PYTHONPATH=src uv run --no-sync python scripts/contract_manifest.py write`
`docs/contracts/claim-evidence/v2`.

## Fields

<!-- fields:start -->

### AnswerIdentityNonV2

| Field           | Type         |
| --------------- | ------------ |
| `kind`          | const non_v2 |
| `answer_id`     | string       |
| `answer_sha256` | string       |

### AnswerIdentityV2

| Field             | Type     |
| ----------------- | -------- |
| `kind`            | const v2 |
| `execution_id`    | string   |
| `message_id`      | string   |
| `output_revision` | integer  |
| `answer_sha256`   | string   |

### CandidateLocator

| Field                 | Type                                |
| --------------------- | ----------------------------------- |
| `version`             | string \| null                      |
| `version_source`      | enum upstream, content_hash \| null |
| `version_byte_length` | integer \| null                     |
| `doc_id`              | string                              |
| `locator`             | string                              |
| `status`              | enum candidate, unverified          |

### ClaimEvidenceContractV2Schema

| Field                  | Type                          |
| ---------------------- | ----------------------------- |
| `bundle`               | EvidenceBundle                |
| `evidence_ref`         | EvidenceRef                   |
| `delivery_envelope`    | ClaimEvidenceDeliveryEnvelope |
| `legacy_uncollected`   | LegacyUncollectedEnvelope     |
| `verification_request` | VerificationRequest           |
| `evidence_page`        | EvidencePage                  |
| `view_renewal`         | ViewRenewalResult             |
| `review_binding`       | ReviewVerificationBinding     |
| `export_lines`         | array of union (4 variants)   |

- `export_lines` values: `ClaimExportHeaderLine`, `ClaimExportClaimLine`,
  `ClaimExportEvidenceLine`, `ClaimExportEndLine`.

### ClaimEvidenceDeliveryEnvelope

| Field                | Type                                |
| -------------------- | ----------------------------------- |
| `schema_version`     | const 2                             |
| `delivery_state`     | enum inline, reference, unavailable |
| `bundle`             | EvidenceBundle \| null              |
| `transport_metadata` | InlineTransportMetadata \| null     |
| `claim_evidence_ref` | EvidenceRef \| null                 |
| `unavailable_reason` | string \| null                      |

### ClaimEvidenceRow

| Field                 | Type                                        |
| --------------------- | ------------------------------------------- |
| `claim_id`            | string                                      |
| `text`                | string                                      |
| `doc_id`              | string \| null                              |
| `version`             | string \| null                              |
| `version_source`      | enum upstream, content_hash \| null         |
| `version_byte_length` | integer \| null                             |
| `locator`             | string \| null                              |
| `relation`            | enum (4 values)                             |
| `snippet`             | string \| null                              |
| `doc_title`           | string \| null                              |
| `verification_origin` | enum auto_suggested, human_verified \| null |
| `associations`        | array of EvidenceAssociation                |

- `relation` values: `supports`, `contradicts`, `related_only`, `unsupported`.

### ClaimExportClaimLine

| Field              | Type                            |
| ------------------ | ------------------------------- |
| `schema_version`   | const 2                         |
| `batch_id`         | string                          |
| `record_seq`       | integer                         |
| `line_seq`         | integer                         |
| `provenance_scope` | enum stream, history            |
| `bundle_state`     | enum present, empty, unverified |
| `line_type`        | const claim                     |
| `verification_id`  | string                          |
| `claim`            | ClaimInventoryItem              |

### ClaimExportEndLine

| Field              | Type                            |
| ------------------ | ------------------------------- |
| `schema_version`   | const 2                         |
| `batch_id`         | string                          |
| `record_seq`       | integer                         |
| `line_seq`         | integer                         |
| `provenance_scope` | enum stream, history            |
| `bundle_state`     | enum present, empty, unverified |
| `line_type`        | const end                       |
| `verification_id`  | string \| null                  |
| `claim_count`      | integer                         |
| `row_count`        | integer                         |
| `line_count`       | integer                         |
| `content_sha256`   | string \| null                  |

### ClaimExportEvidenceLine

| Field              | Type                            |
| ------------------ | ------------------------------- |
| `schema_version`   | const 2                         |
| `batch_id`         | string                          |
| `record_seq`       | integer                         |
| `line_seq`         | integer                         |
| `provenance_scope` | enum stream, history            |
| `bundle_state`     | enum present, empty, unverified |
| `line_type`        | const evidence                  |
| `verification_id`  | string                          |
| `evidence`         | ClaimEvidenceRow                |

### ClaimExportHeaderLine

| Field                    | Type                                              |
| ------------------------ | ------------------------------------------------- |
| `inventory_status`       | enum complete, incomplete, not_collected          |
| `verification_status`    | enum not_requested, running, complete, incomplete |
| `incomplete_reason`      | string \| null                                    |
| `claim_count`            | integer                                           |
| `row_count`              | integer                                           |
| `schema_version`         | const 2                                           |
| `batch_id`               | string                                            |
| `record_seq`             | integer                                           |
| `line_seq`               | integer                                           |
| `provenance_scope`       | enum stream, history                              |
| `bundle_state`           | enum present, empty, unverified                   |
| `line_type`              | const header                                      |
| `answer_identity`        | AnswerIdentityV2 \| AnswerIdentityNonV2           |
| `verification_id`        | string \| null                                    |
| `record_kind`            | enum initial, supplement, recheck \| null         |
| `parent_verification_id` | string \| null                                    |
| `content_sha256`         | string \| null                                    |

### ClaimInventoryItem

| Field               | Type                        |
| ------------------- | --------------------------- |
| `claim_id`          | string                      |
| `text`              | string                      |
| `qualifiers`        | array of string             |
| `in_target_scope`   | boolean                     |
| `scope_status`      | enum in_scope, out_of_scope |
| `check_status`      | enum (6 values)             |
| `has_conflict`      | boolean                     |
| `incomplete_reason` | string \| null              |
| `parent_binding`    | ParentClaimBinding \| null  |
| `occurrences`       | array of ClaimOccurrence    |

- `check_status` values: `not_requested`, `out_of_scope`, `running`, `complete`,
  `incomplete`, `no_checkable_material`.

### ClaimOccurrence

| Field                | Type                           |
| -------------------- | ------------------------------ |
| `occurrence_id`      | string                         |
| `quote`              | string                         |
| `context`            | string                         |
| `start`              | integer                        |
| `end`                | integer                        |
| `section_id`         | string \| null                 |
| `candidate_locators` | array of CandidateLocator      |
| `original_citations` | array of OriginalCitationCheck |

### EvidenceAssociation

| Field           | Type                                                 |
| --------------- | ---------------------------------------------------- |
| `occurrence_id` | string \| null                                       |
| `source_scope`  | enum original_citation, same_round_other, supplement |

### EvidenceBundle

| Field                    | Type                                              |
| ------------------------ | ------------------------------------------------- |
| `inventory_status`       | enum complete, incomplete, not_collected          |
| `verification_status`    | enum not_requested, running, complete, incomplete |
| `incomplete_reason`      | string \| null                                    |
| `claim_count`            | integer                                           |
| `row_count`              | integer                                           |
| `schema_version`         | const 2                                           |
| `answer_identity`        | AnswerIdentityV2 \| AnswerIdentityNonV2           |
| `verification_id`        | string                                            |
| `record_kind`            | enum initial, supplement, recheck                 |
| `parent_verification_id` | string \| null                                    |
| `scope_summary`          | string                                            |
| `material_summary`       | array of MaterialSummaryEntry                     |
| `claim_inventory`        | array of ClaimInventoryItem                       |
| `claim_evidence`         | array of ClaimEvidenceRow                         |

### EvidencePage

| Field             | Type                                            |
| ----------------- | ----------------------------------------------- |
| `schema_version`  | const 2                                         |
| `view`            | enum inventory, detail                          |
| `claim_id`        | string \| null                                  |
| `answer_identity` | AnswerIdentityV2 \| AnswerIdentityNonV2         |
| `verification_id` | string                                          |
| `content_sha256`  | string                                          |
| `view_id`         | string                                          |
| `offset`          | integer                                         |
| `limit`           | integer                                         |
| `total`           | integer                                         |
| `items`           | array of ClaimInventoryItem \| ClaimEvidenceRow |
| `next_cursor`     | string \| null                                  |
| `page_sha256`     | string                                          |

### EvidenceRef

| Field             | Type                                    |
| ----------------- | --------------------------------------- |
| `kind`            | const artifact                          |
| `id`              | string                                  |
| `artifact_type`   | const claim_evidence                    |
| `schema_version`  | const 2                                 |
| `answer_identity` | AnswerIdentityV2 \| AnswerIdentityNonV2 |
| `verification_id` | string                                  |
| `view_id`         | string                                  |
| `claim_count`     | integer                                 |
| `row_count`       | integer                                 |
| `size_bytes`      | integer                                 |
| `content_sha256`  | string                                  |

### InlineTransportMetadata

| Field            | Type    |
| ---------------- | ------- |
| `size_bytes`     | integer |
| `content_sha256` | string  |
| `claim_count`    | integer |
| `row_count`      | integer |
| `view_id`        | string  |

### LegacyUncollectedEnvelope

| Field                   | Type                                    |
| ----------------------- | --------------------------------------- |
| `status`                | const unverified                        |
| `reason`                | const legacy_not_collected              |
| `answer_identity`       | AnswerIdentityV2 \| AnswerIdentityNonV2 |
| `source_schema_version` | const 1 \| null                         |

### MaterialSummaryEntry

| Field                 | Type                                   |
| --------------------- | -------------------------------------- |
| `version`             | string \| null                         |
| `version_source`      | enum upstream, content_hash \| null    |
| `version_byte_length` | integer \| null                        |
| `doc_id`              | string                                 |
| `material_type`       | enum (6 values)                        |
| `source_channels`     | array of enum (4 values)               |
| `acquisition_scope`   | enum full_text, excerpt, metadata_only |

- `material_type` values: `paper`, `preprint`, `patent`, `book`,
  `database_annotation`, `uploaded_document`.
- `source_channels` values: `retrieval`, `upload`, `database`, `supplement`.

### OriginalCitationCheck

| Field                 | Type                                             |
| --------------------- | ------------------------------------------------ |
| `version`             | string \| null                                   |
| `version_source`      | enum upstream, content_hash \| null              |
| `version_byte_length` | integer \| null                                  |
| `citation_ref`        | string                                           |
| `doc_id`              | string                                           |
| `accessibility`       | enum (4 values)                                  |
| `inaccessible_reason` | string \| null                                   |
| `relation`            | enum supports, contradicts, related_only \| null |

- `accessibility` values: `accessible`, `inaccessible`, `unattempted`,
  `transient_failure`.

### ParentClaimBinding

| Field                     | Type            |
| ------------------------- | --------------- |
| `parent_claim_id`         | string          |
| `selected_occurrence_ids` | array of string |
| `answer_sha256`           | string          |

### ReviewVerificationBinding

| Field                 | Type                                              |
| --------------------- | ------------------------------------------------- |
| `schema_version`      | const 2                                           |
| `answer_identity`     | AnswerIdentityV2 \| AnswerIdentityNonV2           |
| `verification_id`     | string                                            |
| `answer_sha256`       | string                                            |
| `delivery_state`      | enum inline, reference, unavailable               |
| `claim_evidence_ref`  | EvidenceRef \| null                               |
| `unavailable_reason`  | string \| null                                    |
| `verification_status` | enum not_requested, running, complete, incomplete |
| `incomplete_reason`   | string \| null                                    |

### VerificationRequest

| Field          | Type                             |
| -------------- | -------------------------------- |
| `request_kind` | enum initial, recheck            |
| `mode`         | enum auto, all, selected \| null |
| `targets`      | VerificationTargets \| null      |
| `supplement`   | boolean \| null                  |
| `recheck_of`   | string \| null                   |

### VerificationTargets

| Field         | Type            |
| ------------- | --------------- |
| `section_ids` | array of string |
| `quotes`      | array of string |
| `claim_ids`   | array of string |

### ViewRenewalResult

| Field                      | Type            |
| -------------------------- | --------------- |
| `schema_version`           | const 2         |
| `verification_id`          | string          |
| `claim_evidence_ref`       | EvidenceRef     |
| `redacted_material_count`  | integer         |
| `missing_material_reasons` | array of string |

<!-- fields:end -->
