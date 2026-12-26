import { describe, expect, it } from "vitest";
import {
  GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS,
  decodeGenomeDeliveryView,
  type GenomeDeliveryFile,
  type GenomeDeliveryGroup,
  type GenomeDeliveryViewLegacyReadonly,
  type GenomeDeliveryViewV2,
} from "@/utils/genome-delivery";
import {
  createExecutionRunState,
  decodeExecutionProjection,
  hydrateExecutionProjection,
} from "@/views/chat/streaming/executionEvents";

function makeFile(
  overrides: Partial<GenomeDeliveryFile> = {}
): GenomeDeliveryFile {
  return {
    file_id: "file-table-1",
    name: "table.tsv",
    item: "table",
    category: "formal",
    group_id: "grp-formal-1",
    source_execution_id: "exec-1",
    source_attempt_seq: 1,
    content_digest: "sha256:abc123",
    logical_version: 1,
    file_version: 1,
    effective_at: 1700000100,
    delivered_late: false,
    target: "web",
    owner_readable: true,
    visible: true,
    downloadable: true,
    invalidated: false,
    historical_basis: false,
    legacy_record: false,
    compatibility_note: null,
    ...overrides,
  };
}

function makeGroup(
  overrides: Partial<GenomeDeliveryGroup> = {}
): GenomeDeliveryGroup {
  return {
    group_id: "grp-formal-1",
    category: "formal",
    source_execution_id: "exec-1",
    source_attempt_seq: 1,
    group_revision: 1,
    target: "web",
    effective_at: 1700000100,
    delivered_late: false,
    linked_late: false,
    files: [makeFile()],
    compatibility_note: "",
    scope_note: "",
    ...overrides,
  };
}

function makeBaseV2(
  overrides: Partial<GenomeDeliveryViewV2> = {}
): GenomeDeliveryViewV2 {
  const formalFile = makeFile();
  const formalGroup = makeGroup({ files: [formalFile] });
  return {
    contract_name: "genome-delivery",
    contract_generation: 1,
    contract_version: "1.0.0",
    contract_mode: "v2",
    authorized: true,
    access_scope: "owner",
    surface: "polling",
    run_id: "run-1",
    original_run_status: "succeeded",
    files: [formalFile],
    formal_files: [formalFile],
    formal_groups: [formalGroup],
    supplements: [],
    formal_missing: [],
    optional_missing: [],
    candidates: [],
    late: false,
    complete: true,
    actual_delivery_times: { table: 1700000100 },
    parent_deadline_utc: 1700000500,
    bot_ready: true,
    web_owner_readable: true,
    historical_service: "success",
    service: "success",
    current_goal_met: true,
    reusable: true,
    reusable_reason: "verified_complete",
    axes: {
      execution: "succeeded",
      delivery: "complete",
      service: "success",
      goal: "met",
      reproduction: "exact",
      reuse: "reusable",
    },
    historical_basis: [],
    reproduction_diff: {
      promised_items: ["table"],
      provided_items: ["table"],
      missing_items: [],
      substitutions: [],
      incomplete: false,
    },
    current_work_report_version: 1,
    single_run_report_revision: 1,
    pending_late_delivery_stopped: false,
    late_delivery_eligible: false,
    legacy_record: false,
    retracted: false,
    can_control: true,
    can_download: true,
    control_intents: [],
    rejection_reasons: [],
    ...overrides,
  };
}

function makeLegacyReadonly(
  overrides: Partial<GenomeDeliveryViewLegacyReadonly> = {}
): GenomeDeliveryViewLegacyReadonly {
  return {
    contract_version: "0",
    contract_mode: "legacy_readonly",
    authorized: true,
    run_id: "run-legacy-1",
    status: "failed",
    service: "failed",
    complete: false,
    formal_missing: ["report"],
    reusable: false,
    rejection_reasons: ["unconfirmed_consumer"],
    ...overrides,
  };
}

describe("genome-delivery 1.0.0 contract decoder", () => {
  it("accepts all 7 authoritative delivery.json contract cases", () => {
    const outsiderDenied = makeBaseV2({
      authorized: false,
      access_scope: "denied",
      files: [],
      formal_files: [],
      formal_groups: [],
      supplements: [],
      formal_missing: [],
      candidates: [],
      complete: false,
      bot_ready: false,
      web_owner_readable: false,
      historical_service: "denied",
      service: "denied",
      current_goal_met: false,
      reusable: false,
      reusable_reason: "unauthorized",
      axes: {
        execution: "denied",
        delivery: "denied",
        service: "denied",
        goal: "denied",
        reproduction: "denied",
        reuse: "denied",
      },
      can_control: false,
      can_download: false,
      rejection_reasons: ["unauthorized"],
    });
    expect(decodeGenomeDeliveryView(outsiderDenied).ok).toBe(true);

    const lateSupplementFile = makeFile({
      file_id: "file-supp-1",
      name: "late_report.md",
      item: "report",
      category: "supplemental",
      group_id: "grp-supp-1",
      delivered_late: true,
    });
    const partialWithLateSupplement = makeBaseV2({
      original_run_status: "failed",
      formal_missing: ["report"],
      supplements: [
        makeGroup({
          group_id: "grp-supp-1",
          category: "supplemental",
          delivered_late: true,
          linked_late: true,
          files: [lateSupplementFile],
        }),
      ],
      late: true,
      complete: false,
      historical_service: "failed",
      service: "failed",
      current_goal_met: false,
      reusable: false,
      reusable_reason: "formal_incomplete",
      axes: {
        execution: "failed",
        delivery: "late_supplemented",
        service: "failed",
        goal: "unmet",
        reproduction: "incomplete",
        reuse: "not_reusable",
      },
    });
    expect(decodeGenomeDeliveryView(partialWithLateSupplement).ok).toBe(true);

    const keyEvidenceCorrection = makeBaseV2({
      historical_service: "success",
      service: "success",
      current_goal_met: false,
      reusable: false,
      reusable_reason: "key_evidence_corrected",
      axes: {
        execution: "succeeded",
        delivery: "complete",
        service: "success",
        goal: "unmet",
        reproduction: "exact",
        reuse: "invalidated",
      },
      rejection_reasons: ["key_evidence_corrected"],
    });
    expect(decodeGenomeDeliveryView(keyEvidenceCorrection).ok).toBe(true);

    const delegatedFileOnly = makeBaseV2({
      access_scope: "delegated_file",
      candidates: [],
      can_control: false,
      can_download: true,
    });
    expect(decodeGenomeDeliveryView(delegatedFileOnly).ok).toBe(true);

    const botReadyNotWebSuccess = makeBaseV2({
      bot_ready: true,
      web_owner_readable: false,
      complete: false,
      historical_service: "pending",
      service: "pending",
      current_goal_met: false,
      reusable: false,
      axes: {
        execution: "succeeded",
        delivery: "bot_ready_unconfirmed",
        service: "pending",
        goal: "pending",
        reproduction: "pending",
        reuse: "not_reusable",
      },
    });
    expect(decodeGenomeDeliveryView(botReadyNotWebSuccess).ok).toBe(true);

    const unconfirmedDowngraded = makeLegacyReadonly();
    const downgradedResult = decodeGenomeDeliveryView(unconfirmedDowngraded);
    expect(downgradedResult.ok).toBe(true);
    if (downgradedResult.ok) {
      expect(downgradedResult.value.contract_mode).toBe("legacy_readonly");
      expect(downgradedResult.value.reusable).toBe(false);
    }

    const legacyPreIsolation = makeBaseV2({
      legacy_record: true,
      reusable: false,
      reusable_reason: "legacy_record_readonly",
      axes: {
        execution: "succeeded",
        delivery: "complete",
        service: "success",
        goal: "met",
        reproduction: "exact",
        reuse: "historical_only",
      },
    });
    expect(decodeGenomeDeliveryView(legacyPreIsolation).ok).toBe(true);
  });

  it("rejects every one of the 25 forbidden private keys recursively", () => {
    expect(GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS).toHaveLength(25);
    for (const key of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
      const topLevel: Record<string, unknown> = { ...makeBaseV2(), [key]: "x" };
      expect(decodeGenomeDeliveryView(topLevel).ok).toBe(false);

      const inDeliveryTimes = makeBaseV2({
        actual_delivery_times: { table: 1700000100, [key]: 1700000200 },
      });
      expect(decodeGenomeDeliveryView(inDeliveryTimes).ok).toBe(false);

      const nestedFile: Record<string, unknown> = {
        ...makeFile(),
        [key]: "leak",
      };
      const inNestedFile = {
        ...makeBaseV2(),
        files: [nestedFile],
      };
      expect(decodeGenomeDeliveryView(inNestedFile).ok).toBe(false);
    }
  });

  it("enforces all anti-conflation and scope invariants", () => {
    const suppFile = makeFile({ category: "supplemental" });
    expect(decodeGenomeDeliveryView(makeBaseV2({ files: [suppFile] })).ok).toBe(
      false
    );
    expect(
      decodeGenomeDeliveryView(makeBaseV2({ formal_files: [suppFile] })).ok
    ).toBe(false);
    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({ formal_groups: [makeGroup({ category: "supplemental" })] })
      ).ok
    ).toBe(false);
    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({ supplements: [makeGroup({ category: "formal" })] })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({
          bot_ready: true,
          web_owner_readable: false,
          service: "success",
          complete: false,
          axes: {
            execution: "succeeded",
            delivery: "pending",
            service: "pending",
            goal: "pending",
            reproduction: "pending",
            reuse: "not_reusable",
          },
        })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({
          bot_ready: true,
          web_owner_readable: false,
          service: "pending",
          complete: true,
          axes: {
            execution: "succeeded",
            delivery: "pending",
            service: "pending",
            goal: "pending",
            reproduction: "pending",
            reuse: "not_reusable",
          },
        })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({
          formal_missing: ["report"],
          supplements: [
            makeGroup({
              group_id: "grp-supp",
              category: "supplemental",
              files: [makeFile({ category: "supplemental" })],
            }),
          ],
          complete: true,
        })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({ legacy_record: true, reusable: true })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(makeLegacyReadonly({ reusable: true as never }))
        .ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({
          authorized: false,
          access_scope: "denied",
          can_control: true,
          files: [],
          formal_files: [],
          formal_groups: [],
        })
      ).ok
    ).toBe(false);

    expect(
      decodeGenomeDeliveryView(
        makeBaseV2({
          access_scope: "delegated_file",
          can_control: true,
        })
      ).ok
    ).toBe(false);
  });

  it("decodes and hydrates optional delivery_view on execution projection v2 and fails closed when corrupted", () => {
    const validView = makeBaseV2();
    const rawProjection = {
      schema_version: 2,
      execution_id: "exec-1",
      latest_seq: 4,
      status: "succeeded",
      todos: [],
      results: [],
      input_required: null,
      terminal: { status: "succeeded", event_id: "evt-4" },
      output_revision: 1,
      output_offset: 10,
      operation_revision: 1,
      tracking_health: "healthy",
      active_span_ids: [],
      targets: [],
      delivery_view: validView,
    };

    const decoded = decodeExecutionProjection(rawProjection);
    expect(decoded.ok).toBe(true);
    if (!decoded.ok) return;
    expect(decoded.value.deliveryView?.run_id).toBe("run-1");

    const state = createExecutionRunState("exec-1");
    const hydrated = hydrateExecutionProjection(state, decoded.value);
    expect(hydrated.deliveryView?.contract_mode).toBe("v2");
    expect(hydrated.deliveryView?.run_id).toBe("run-1");

    const badProjection = {
      ...rawProjection,
      delivery_view: { ...validView, owner_secret: "forbidden" },
    };
    const badDecoded = decodeExecutionProjection(badProjection);
    expect(badDecoded.ok).toBe(false);
  });

  it("decodes optional deployment_profile and residual_risks while rejecting malformed values and all 25 forbidden keys", () => {
    const omitted = decodeGenomeDeliveryView(makeBaseV2());
    expect(omitted.ok).toBe(true);
    if (omitted.ok && omitted.value.contract_mode === "v2") {
      expect(omitted.value.deployment_profile).toBeUndefined();
      expect(omitted.value.residual_risks).toBeUndefined();
    }

    const threeRepo = decodeGenomeDeliveryView(
      makeBaseV2({
        deployment_profile: "three_repo_enforced",
        residual_risks: [
          "logical_subdir_shared_pvc",
          "unsupported_frozen_ga_load_round",
        ],
      })
    );
    expect(threeRepo.ok).toBe(true);
    if (threeRepo.ok && threeRepo.value.contract_mode === "v2") {
      expect(threeRepo.value.deployment_profile).toBe("three_repo_enforced");
      expect(threeRepo.value.residual_risks).toEqual([
        "logical_subdir_shared_pvc",
        "unsupported_frozen_ga_load_round",
      ]);
    }

    const fullHard = decodeGenomeDeliveryView(
      makeBaseV2({
        deployment_profile: "full_hard_isolated",
        residual_risks: [],
      })
    );
    expect(fullHard.ok).toBe(true);
    if (fullHard.ok && fullHard.value.contract_mode === "v2") {
      expect(fullHard.value.deployment_profile).toBe("full_hard_isolated");
      expect(fullHard.value.residual_risks).toEqual([]);
    }

    const invalidPayloads: Array<Record<string, unknown>> = [
      { ...makeBaseV2(), deployment_profile: "legacy" },
      { ...makeBaseV2(), deployment_profile: "" },
      { ...makeBaseV2(), deployment_profile: null },
      { ...makeBaseV2(), residual_risks: null },
      { ...makeBaseV2(), residual_risks: "logical_subdir_shared_pvc" },
      { ...makeBaseV2(), residual_risks: [123] },
      { ...makeBaseV2(), residual_risks: ["   "] },
      { ...makeBaseV2(), residual_risks: ["bad\nline"] },
      { ...makeBaseV2(), residual_risks: ["a".repeat(257)] },
      {
        ...makeBaseV2(),
        residual_risks: Array.from({ length: 33 }, (_, i) => `risk_${i}`),
      },
      {
        ...makeLegacyReadonly(),
        deployment_profile: "three_repo_enforced",
      },
      {
        ...makeLegacyReadonly(),
        residual_risks: ["logical_subdir_shared_pvc"],
      },
      {
        ...makeBaseV2({
          authorized: false,
          access_scope: "denied",
          files: [],
          formal_files: [],
          formal_groups: [],
          supplements: [],
          candidates: [],
          can_control: false,
          can_download: false,
        }),
        deployment_profile: "three_repo_enforced",
      },
      {
        ...makeBaseV2({
          authorized: false,
          access_scope: "denied",
          files: [],
          formal_files: [],
          formal_groups: [],
          supplements: [],
          candidates: [],
          can_control: false,
          can_download: false,
        }),
        residual_risks: ["logical_subdir_shared_pvc"],
      },
    ];
    for (const payload of invalidPayloads) {
      expect(decodeGenomeDeliveryView(payload).ok).toBe(false);
    }

    for (const key of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
      const leaked = makeBaseV2({
        deployment_profile: "three_repo_enforced",
        residual_risks: [`boundary_${key}_leaked`],
      });
      const result = decodeGenomeDeliveryView(leaked);
      expect(result.ok).toBe(false);
      if (!result.ok) {
        expect(result.reason).toBe("forbidden_private_field");
      }
    }
  });
});
