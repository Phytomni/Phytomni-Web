import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import GenomeDeliveryPanel from "@/components/research/GenomeDeliveryPanel.vue";
import { createTestAppContext } from "../helpers/test-app-context";
import type {
  GenomeDeliveryFile,
  GenomeDeliveryGroup,
  GenomeDeliveryView,
  GenomeDeliveryViewLegacyReadonly,
  GenomeDeliveryViewV2,
} from "@/utils/genome-delivery";

function makeFile(
  overrides: Partial<GenomeDeliveryFile> = {}
): GenomeDeliveryFile {
  return {
    file_id: "file-formal-table",
    name: "formal_table.tsv",
    item: "table",
    category: "formal",
    group_id: "grp-formal-1",
    source_execution_id: "exec-1",
    source_attempt_seq: 1,
    content_digest: "sha256:aaa",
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

function makeV2(
  overrides: Partial<GenomeDeliveryViewV2> = {}
): GenomeDeliveryViewV2 {
  const formalFile = makeFile();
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
    formal_groups: [makeGroup({ files: [formalFile] })],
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

function mountPanel(
  deliveryView: GenomeDeliveryView,
  locale: "en-US" | "zh-CN" = "en-US"
) {
  return createTestAppContext({ locale }).mount(GenomeDeliveryPanel, {
    props: { deliveryView },
  });
}

describe("GenomeDeliveryPanel", () => {
  it("keeps formal deliverables strictly separated from late supplemental deliverables and highlights formal_missing", () => {
    const supplementFile = makeFile({
      file_id: "file-late-report",
      name: "late_supplement_report.md",
      item: "report",
      category: "supplemental",
      group_id: "grp-supp-1",
      delivered_late: true,
    });
    const view = makeV2({
      original_run_status: "failed",
      formal_missing: ["report"],
      supplements: [
        makeGroup({
          group_id: "grp-supp-1",
          category: "supplemental",
          delivered_late: true,
          linked_late: true,
          files: [supplementFile],
          scope_note: "Delivered after deadline as supplement only",
        }),
      ],
      late: true,
      complete: false,
      historical_service: "failed",
      service: "failed",
      current_goal_met: false,
      reusable: false,
      axes: {
        execution: "failed",
        delivery: "late_supplemented",
        service: "failed",
        goal: "unmet",
        reproduction: "incomplete",
        reuse: "not_reusable",
      },
    });

    const wrapper = mountPanel(view);
    const formalSection = wrapper.get(
      '[data-test="genome-delivery-formal-section"]'
    );
    const suppSection = wrapper.get(
      '[data-test="genome-delivery-supplements-section"]'
    );

    expect(formalSection.text()).toContain("formal_table.tsv");
    expect(formalSection.text()).not.toContain("late_supplement_report.md");

    expect(suppSection.text()).toContain("late_supplement_report.md");
    expect(suppSection.text()).not.toContain("formal_table.tsv");
    expect(
      suppSection.find('[data-test="genome-delivery-late-badge"]').exists()
    ).toBe(true);

    const missingAlert = formalSection.get(
      '[data-test="genome-delivery-formal-missing"]'
    );
    expect(missingAlert.text()).toContain("report");

    expect(
      wrapper.get('[data-test="genome-delivery-axis-execution"]').text()
    ).toContain("failed");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-delivery"]').text()
    ).toContain("late_supplemented");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-service"]').text()
    ).toContain("failed");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-goal"]').text()
    ).toContain("unmet");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-reproduction"]').text()
    ).toContain("incomplete");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-reuse"]').text()
    ).toContain("not_reusable");
  });

  it("renders post-delivery key-evidence correction notice without rewriting historical_service", () => {
    const view = makeV2({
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

    const wrapper = mountPanel(view);
    const notice = wrapper.get(
      '[data-test="genome-delivery-correction-notice"]'
    );
    expect(notice.text()).toContain("success");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-service"]').text()
    ).toContain("success");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-goal"]').text()
    ).toContain("unmet");
    expect(
      wrapper.get('[data-test="genome-delivery-axis-reuse"]').text()
    ).toContain("invalidated");
  });

  it("renders bot_ready without web_owner_readable as unconfirmed pending readback", () => {
    const view = makeV2({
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

    const wrapper = mountPanel(view);
    expect(
      wrapper.find('[data-test="genome-delivery-bot-ready-pending"]').exists()
    ).toBe(true);
  });

  it("renders outsider_denied without exposing files or verdict sections", () => {
    const view = makeV2({
      authorized: false,
      access_scope: "denied",
      files: [],
      formal_files: [],
      formal_groups: [],
      supplements: [],
      complete: false,
      bot_ready: false,
      web_owner_readable: false,
      service: "denied",
      historical_service: "denied",
      current_goal_met: false,
      reusable: false,
      can_control: false,
      can_download: false,
      rejection_reasons: ["unauthorized"],
    });

    const wrapper = mountPanel(view);
    expect(
      wrapper.find('[data-test="genome-delivery-unauthorized"]').exists()
    ).toBe(true);
    expect(
      wrapper.find('[data-test="genome-delivery-formal-section"]').exists()
    ).toBe(false);
    expect(
      wrapper.find('[data-test="genome-delivery-supplements-section"]').exists()
    ).toBe(false);
  });

  it("renders delegated_file_only notice and standalone formal files when formal_groups is empty", () => {
    const view = makeV2({
      access_scope: "delegated_file",
      formal_groups: [],
      can_control: false,
      can_download: true,
    });

    const wrapper = mountPanel(view);
    expect(
      wrapper.find('[data-test="genome-delivery-delegated-notice"]').exists()
    ).toBe(true);
    expect(
      wrapper.get('[data-test="genome-delivery-formal-section"]').text()
    ).toContain("formal_table.tsv");
  });

  it("renders legacy pre-isolation record notice with reusable=false", () => {
    const view = makeV2({
      legacy_record: true,
      reusable: false,
      axes: {
        execution: "succeeded",
        delivery: "complete",
        service: "success",
        goal: "met",
        reproduction: "exact",
        reuse: "historical_only",
      },
    });

    const wrapper = mountPanel(view);
    expect(
      wrapper
        .find('[data-test="genome-delivery-legacy-record-notice"]')
        .exists()
    ).toBe(true);
    expect(
      wrapper.get('[data-test="genome-delivery-axis-reuse"]').text()
    ).toContain("historical_only");
  });

  it("renders downgraded legacy_readonly banner in both English and Chinese locales", () => {
    const view: GenomeDeliveryViewLegacyReadonly = {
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
    };

    const enWrapper = mountPanel(view, "en-US");
    expect(
      enWrapper.find('[data-test="genome-delivery-legacy-readonly"]').exists()
    ).toBe(true);
    expect(enWrapper.find('[data-test="genome-delivery-axes"]').exists()).toBe(
      false
    );
    expect(
      enWrapper.get('[data-test="genome-delivery-formal-missing"]').text()
    ).toContain("report");

    const zhWrapper = mountPanel(view, "zh-CN");
    expect(
      zhWrapper.get('[data-test="genome-delivery-legacy-readonly"]').text()
    ).toContain("0");
    expect(
      zhWrapper.get('[data-test="genome-delivery-legacy-meta"]').text()
    ).toContain("否");
  });

  it("uses accessible semantic blue, amber warning, and red danger tokens without page-local dark overrides", () => {
    const retractedView = makeV2({
      retracted: true,
      reusable: false,
      rejection_reasons: ["retracted"],
    });
    const wrapper = mountPanel(retractedView);
    expect(
      wrapper.get('[data-test="genome-delivery-retracted"]').classes()
    ).toContain("genome-delivery-panel__banner--danger");

    const source = readFileSync(
      resolve(
        __dirname,
        "../../src/components/research/GenomeDeliveryPanel.vue"
      ),
      "utf8"
    );
    const supplementalRule = source.match(
      /\.genome-delivery-panel__badge--supplemental\s*\{[\s\S]*?\}/
    )?.[0];
    const warningBannerRule = source.match(
      /\.genome-delivery-panel__banner--warning\s*\{[\s\S]*?\}/
    )?.[0];
    const dangerBannerRule = source.match(
      /\.genome-delivery-panel__banner--danger,\s*\.genome-delivery-panel__alert\s*\{[\s\S]*?\}/
    )?.[0];
    const warningBadgeRule = source.match(
      /\.genome-delivery-panel__badge--late,\s*\.genome-delivery-panel__badge--warning\s*\{[\s\S]*?\}/
    )?.[0];

    expect(supplementalRule).toContain("var(--phy-color-brand-blue-soft)");
    expect(supplementalRule).toContain("var(--phy-color-brand-blue-text)");
    expect(supplementalRule).not.toContain("var(--phy-color-action-text)");

    expect(warningBannerRule).toContain("var(--phy-color-warning-bg)");
    expect(warningBannerRule).toContain("var(--phy-color-warning-border)");
    expect(warningBannerRule).toContain("var(--phy-color-warning-text)");

    expect(dangerBannerRule).toContain("var(--phy-color-danger-bg)");
    expect(dangerBannerRule).toContain("var(--phy-color-danger-border)");
    expect(dangerBannerRule).toContain("var(--phy-color-danger-text)");

    expect(warningBadgeRule).toContain("var(--phy-color-warning-bg)");
    expect(warningBadgeRule).toContain("var(--phy-color-warning-border)");
    expect(warningBadgeRule).toContain("var(--phy-color-warning-text)");

    expect(source).not.toContain(".theme-dark");
  });

  it("renders owner-only delivery controls and emits explicit independent actions only when can_control=true", async () => {
    const view = makeV2({
      can_control: true,
      late_delivery_eligible: true,
      pending_late_delivery_stopped: false,
    });
    const wrapper = mountPanel(view, "en-US");

    expect(
      wrapper.find('[data-test="genome-delivery-controls"]').exists()
    ).toBe(true);
    await wrapper
      .get('[data-test="genome-delivery-control-recompute"]')
      .trigger("click");
    expect(wrapper.emitted("recompute")).toHaveLength(1);

    await wrapper
      .get('[data-test="genome-delivery-control-stop-late"]')
      .trigger("click");
    expect(wrapper.emitted("stop-late-delivery")).toHaveLength(1);

    await wrapper
      .get('[data-test="genome-delivery-control-reference"]')
      .trigger("click");
    expect(wrapper.emitted("reference")).toEqual([[["file-formal-table"]]]);

    const confirmBtn = wrapper.get(
      '[data-test="genome-delivery-control-confirm"]'
    );
    expect(confirmBtn.attributes("disabled")).toBeDefined();
    await wrapper
      .get('[data-test="genome-delivery-control-confirm-input"]')
      .setValue("  conf-42  ");
    await confirmBtn.trigger("click");
    expect(wrapper.emitted("confirm")).toEqual([["conf-42"]]);
  });

  it("hides stop-late button and shows stopped badge once pending_late_delivery_stopped is true", () => {
    const view = makeV2({
      can_control: true,
      late_delivery_eligible: false,
      pending_late_delivery_stopped: true,
    });
    const wrapper = mountPanel(view, "zh-CN");
    expect(
      wrapper.find('[data-test="genome-delivery-control-stop-late"]').exists()
    ).toBe(false);
    expect(
      wrapper.get('[data-test="genome-delivery-late-stopped"]').text()
    ).toContain("已停止待补交迟交产物");
  });

  it.each([
    [
      "delegated_file",
      makeV2({
        access_scope: "delegated_file",
        can_control: false,
        candidates: [],
      }),
    ],
    [
      "outsider_denied",
      makeV2({
        authorized: false,
        access_scope: "denied",
        can_control: false,
        can_download: false,
        files: [],
        formal_files: [],
        formal_groups: [],
        supplements: [],
        candidates: [],
      }),
    ],
    [
      "can_control=false",
      makeV2({
        can_control: false,
        late_delivery_eligible: true,
      }),
    ],
    [
      "retracted",
      makeV2({
        retracted: true,
        can_control: true,
      }),
    ],
    [
      "legacy_readonly",
      {
        contract_version: "0",
        contract_mode: "legacy_readonly",
        authorized: true,
        run_id: "run-legacy-ctrl",
        status: "failed",
        service: "failed",
        complete: false,
        formal_missing: [],
        reusable: false,
        rejection_reasons: [],
      } satisfies GenomeDeliveryViewLegacyReadonly,
    ],
  ])("never renders owner delivery controls for %s", (_label, view) => {
    const wrapper = mountPanel(view);
    expect(
      wrapper.find('[data-test="genome-delivery-controls"]').exists()
    ).toBe(false);
  });

  it("constrains narrow-viewport grid tracks and owner control inputs against horizontal overflow", () => {
    const source = readFileSync(
      resolve(
        __dirname,
        "../../src/components/research/GenomeDeliveryPanel.vue"
      ),
      "utf8"
    );
    const panelRule = source.match(
      /\.genome-delivery-panel\s*\{[\s\S]*?\}/
    )?.[0];
    const sectionRule = source.match(
      /\.genome-delivery-panel__section\s*\{[\s\S]*?\}/
    )?.[0];
    const controlRowRule = source.match(
      /\.genome-delivery-panel__control-row\s*\{[\s\S]*?\}/
    )?.[0];
    const controlFieldRule = source.match(
      /\.genome-delivery-panel__control-field\s*\{[\s\S]*?\}/
    )?.[0];
    const controlInputRule = source.match(
      /\.genome-delivery-panel__control-input\s*\{[\s\S]*?\}/
    )?.[0];

    expect(panelRule).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(panelRule).toContain("min-width: 0");
    expect(sectionRule).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(sectionRule).toContain("min-width: 0");
    expect(controlRowRule).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(controlRowRule).toContain("min-width: 0");
    expect(controlFieldRule).toContain("min-width: 0");
    expect(controlInputRule).toContain("min-width: 0");
    expect(controlInputRule).toContain("max-width: 100%");

    const profileNoteRule = source.match(
      /\.genome-delivery-panel__profile-note\s*\{[\s\S]*?\}/
    )?.[0];
    const profileBadgeRule = source.match(
      /\.genome-delivery-panel__badge--profile\s*\{[\s\S]*?\}/
    )?.[0];
    const profileRiskRule = source.match(
      /\.genome-delivery-panel__profile-risk\s*\{[\s\S]*?\}/
    )?.[0];
    expect(profileNoteRule).toContain("grid-template-columns: minmax(0, 1fr)");
    expect(profileNoteRule).toContain("min-width: 0");
    expect(profileBadgeRule).toContain("var(--phy-color-brand-blue-soft)");
    expect(profileBadgeRule).toContain("var(--phy-color-brand-blue-text)");
    expect(profileRiskRule).toContain("max-width: 100%");
    expect(profileRiskRule).toContain("overflow-wrap: anywhere");
  });

  it("renders calm read-only three_repo_enforced profile note with residual risks in en-US and zh-CN", () => {
    const view = makeV2({
      deployment_profile: "three_repo_enforced",
      residual_risks: [
        "logical_subdir_shared_pvc",
        "unsupported_frozen_ga_load_round",
      ],
    });

    const enWrapper = mountPanel(view, "en-US");
    const enNote = enWrapper.get(
      '[data-test="genome-delivery-deployment-profile"]'
    );
    expect(enNote.classes()).toContain("genome-delivery-panel__banner--info");
    expect(
      enNote
        .get('[data-test="genome-delivery-deployment-profile-badge"]')
        .text()
    ).toContain("Three-repo empirical profile");
    const enRisks = enNote.findAll(
      '[data-test="genome-delivery-residual-risk-item"]'
    );
    expect(enRisks.map((node) => node.text())).toEqual([
      "logical_subdir_shared_pvc",
      "unsupported_frozen_ga_load_round",
    ]);

    const zhWrapper = mountPanel(view, "zh-CN");
    const zhNote = zhWrapper.get(
      '[data-test="genome-delivery-deployment-profile"]'
    );
    expect(
      zhNote
        .get('[data-test="genome-delivery-deployment-profile-badge"]')
        .text()
    ).toContain("三仓实证档");
    expect(zhNote.text()).toContain("部署隔离边界");
    expect(zhNote.text()).toContain("已登记残余边界");
    expect(zhNote.text()).not.toMatch(/[\u4e00-\u9fff]\s+[\u4e00-\u9fff]/u);
  });

  it.each([
    ["omitted metadata", makeV2()],
    [
      "full_hard_isolated",
      makeV2({
        deployment_profile: "full_hard_isolated",
        residual_risks: ["logical_subdir_shared_pvc"],
      }),
    ],
    [
      "three_repo_enforced without residual_risks",
      makeV2({
        deployment_profile: "three_repo_enforced",
        residual_risks: [],
      }),
    ],
    [
      "outsider_denied with metadata",
      makeV2({
        authorized: false,
        access_scope: "denied",
        files: [],
        formal_files: [],
        formal_groups: [],
        supplements: [],
        candidates: [],
        can_control: false,
        can_download: false,
        deployment_profile: "three_repo_enforced",
        residual_risks: ["logical_subdir_shared_pvc"],
      }),
    ],
  ])("hides three_repo_enforced profile note for %s", (_label, view) => {
    const wrapper = mountPanel(view);
    expect(
      wrapper.find('[data-test="genome-delivery-deployment-profile"]').exists()
    ).toBe(false);
  });
});
