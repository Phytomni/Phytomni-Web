# Genome Delivery Contract Pack (`v1`)

Versioned, manifest-locked consumer contract pack for `genome-delivery`
(`1.0.0`, generation `1`).

## Source of Truth

- `delivery.json` mirrors `docs/contracts/genome-execution/delivery.json` byte
  for byte and defines negotiation headers, required consumer capabilities,
  six independent verdict axes, independent control actions, forbidden private
  fields, and the seven canonical acceptance cases.
- `fixtures/*.json` are generated directly from
  `mcp_server_phytomni.contracts.genome_delivery.project(view, actor)` wire
  outputs (`to_wire_dict()`), including the seven canonical case fixtures,
  a dual-cutoff replay fixture (`fixtures/dual_cutoff_replay.json`), and all
  eleven R5 x R6 cross-scenario fixtures (`fixtures/r5_r6_cross_cases.json`).
- `MANIFEST.sha256` locks every file in this pack for offline verification and
  downstream vendoring (for example in `Phytomni-Manuscript`).

## R5 x R6 Cross-Scenario Fixtures (`fixtures/r5_r6_cross_cases.json`)

The `r5_r6_cross_cases.json` suite locks eleven deterministic wire scenarios
spanning bounded late delivery (`R5`) and separated formal/supplemental
publication (`R6`):

1. `r5_r6_01_late_receipt_and_first_late_delivery` (`A07`)
1. `r5_r6_02_budget_and_stop_races` (`A07`, `A09`)
1. `r5_r6_03_parent_terminal_and_third_block_boundary` (`A04`, `A05`)
1. `r5_r6_04_late_evidence_selection_lock` (`A07`, `A11`)
1. `r5_r6_05_same_source_late_evidence_and_transfer_atomicity` (`A11`)
1. `r5_r6_06_multi_failure_formal_vs_supplemental_invariance` (`A11`, `A12`)
1. `r5_r6_07_equal_coverage_tie_and_report_conflict_isolation` (`A11`, `A15`)
1. `r5_r6_08_entry_close_order_and_in_progress_stats` (`A12`)
1. `r5_r6_09_expired_confirmation_and_supplemental_reuse` (`A10`, `A14`)
1. `r5_r6_10_supplemental_explicit_reference_and_exact_correction`
   (`A13`, `A16`)
1. `r5_r6_11_post_close_late_delivery_identity_and_frozen_batch` (`A12`)

## Wire Negotiation

- `X-Phyto-Delivery-Contract`: `"1.0.0"` for v2 or `"0"` for legacy read-only.
  Unsupported values fail closed with HTTP `406`
  (`unsupported_delivery_contract`) before admission, execution, action,
  cancellation, or retry.
- `X-Phyto-Delivery-Confirmed`: `"true"` when the consumer has confirmed
  compatibility.
- `X-Phyto-Delivery-Capabilities`: comma-separated capability tokens requiring
  all four of `supports_separated_groups`, `supports_independent_axes`,
  `supports_late_delivery_link`, and `supports_correction_invalidation`.
- On `/v2/executions/*`, omitting `X-Phyto-Delivery-Contract` preserves the
  strict legacy projection envelope without emitting `delivery_view`.

## Non-Conflation Invariants

1. `formal_groups` and `formal_files` stay strictly separate from
   `supplements`.
1. `bot_ready=true` without `web_owner_readable=true` never maps to Web
   success or `complete=true`.
1. Post-delivery key-evidence correction preserves `historical_service` while
   setting `current_goal_met=false`, `reusable=false`, `axes.goal="unmet"`,
   and `axes.reuse="invalidated"`.
1. Pre-isolation `legacy_record=true` entries remain readable with
   `reusable=false` and `axes.reuse="historical_only"`.
1. None of the 25 `forbidden_public_schema_fields` may appear anywhere in a
   public payload.
1. Late supplements linked after an evaluation cutoff never mutate frozen
   pre-cutoff primary statistics.
1. `delivery.json` includes a non-breaking `deployment_profiles` section
   separating `full_hard_isolated` (strictly `unverified` and disallowed until
   platform hard isolation is proven) from `three_repo_enforced` (pinning the
   empirical probe SHA-256
   `06930f267f56d5afd1717dae5a22ea0eae246f71ad56414cd00a9a60036c5c06`, the live
   representative acceptance SHA-256
   `5bff8556640ce7a4ae9e134c7dd57114c1cb6fcd46e4c98da575c99152512cef`,
   acknowledged residual risks, and signed `web_consumer`,
   `manuscript_consumer`, and `release_owner` approvals). Under
   `three_repo_enforced`, `a20_hard_isolation_status` must always remain
   `unverified` and `full_hard_isolated_release_allowed` must remain `false`.
