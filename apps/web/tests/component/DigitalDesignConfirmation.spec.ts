import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { flushPromises } from "@vue/test-utils";
import { nextTick, ref } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { REMOTE_AGENT_PRODUCT_REGISTRY } from "@/constants/agents";
import DigitalDesignAgentView from "@/views/digital-design-agent/DigitalDesignAgentView.vue";
import type { BotRemoteAgentRunState } from "@/views/chat/composables/useBotRemoteAgentRun";
import type { BotLifecycleState } from "@/views/chat/streaming/botLifecycleReducer";
import {
  clearConsultationHandoff,
  consumeConsultationHandoff,
} from "@/views/chat/utils/consultation-handoff";
import { createTestAppContext } from "../helpers/test-app-context";

const DESIGN_VIEW_SOURCE = readFileSync(
  resolve(
    __dirname,
    "../../src/views/digital-design-agent/DigitalDesignAgentView.vue"
  ),
  "utf8"
);

const mocks = vi.hoisted(() => {
  const state: { value: BotRemoteAgentRunState } = {
    value: {
      runId: null,
      status: "RUNNING",
      reportRevision: -1,
      visibleReport: "",
      intermediateReport: "",
      finalReport: "",
      degraded: false,
      failures: [],
      artifacts: [],
      phase: "idle",
      requestId: null,
      uploadTransfer: null,
      projection: null,
      error: null,
      dialogueId: null,
      messageId: null,
    },
  };
  const capabilities = {
    loaded: { value: true },
    loading: { value: false },
    load: vi.fn().mockResolvedValue([]),
    byTool: {
      value: {
        DigitalDesignAgent: {
          tool: "DigitalDesignAgent",
          slug: "design",
          execution: "agent_run",
          stream: false,
          a2ui: false,
          resolver: true,
          attachments: true,
          attachmentChannels: ["document", "dataset"],
          artifacts: true,
          enabled: true,
        },
      },
    },
    upload: {
      value: {
        enabled: true,
        protocol: "obs-multipart-v2",
        upload_origin: "https://uploads.example.test",
        max_file_bytes: 10 * 1024 * 1024 * 1024,
        max_attachments: 10,
      },
    },
  };
  const chatState = { fileList: [] as unknown[] };
  const uploadQueue = {
    queueFiles: vi.fn().mockResolvedValue(undefined),
    removeUpload: vi.fn().mockResolvedValue(undefined),
    removeUploadById: vi.fn().mockResolvedValue(undefined),
    cancelUpload: vi.fn().mockResolvedValue(undefined),
    pauseUpload: vi.fn().mockResolvedValue(undefined),
    resumeUpload: vi.fn().mockResolvedValue(undefined),
    retryUpload: vi.fn().mockResolvedValue(undefined),
    reselectUpload: vi.fn(),
    cancelDialogue: vi.fn().mockResolvedValue(undefined),
    recoveryStore: {},
    hasBlockingUploads: { value: false, __v_isRef: true },
    completedAssetIds: {
      value: [] as Array<{ asset_id: string }>,
      __v_isRef: true,
    },
  };
  return {
    state,
    capabilities,
    submit: vi.fn().mockResolvedValue(null),
    hydrate: vi.fn(),
    cancel: vi.fn().mockReturnValue(true),
    reset: vi.fn(),
    chatState,
    uploadQueue,
    getChatState: vi.fn(() => chatState),
    getChatdownloadURL: vi.fn(),
    getAnswerCheck: vi.fn().mockResolvedValue({ code: 200, data: [] }),
    getTaskLifecycle: vi.fn(),
    routerBack: vi.fn(),
    routerPush: vi.fn().mockResolvedValue(undefined),
    routeQuery: {} as Record<string, string>,
  };
});

vi.mock("@/api/chat", () => ({
  getChatdownloadURL: mocks.getChatdownloadURL,
  getAnswerCheck: mocks.getAnswerCheck,
}));

vi.mock("@/api/task", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/task")>();
  return { ...actual, getTaskLifecycle: mocks.getTaskLifecycle };
});

vi.mock("@/views/chat/composables/useBotCapabilities", () => ({
  useBotCapabilities: () => mocks.capabilities,
}));

vi.mock("@/views/chat/composables/useBotRemoteAgentRun", () => ({
  useBotRemoteAgentRun: () => ({
    state: mocks.state,
    submit: mocks.submit,
    hydrate: mocks.hydrate,
    cancel: mocks.cancel,
    abortTransport: vi.fn(),
    reset: mocks.reset,
  }),
}));

vi.mock("@/views/chat/composables/useChatStates", () => ({
  useChatStates: () => ({ getChatState: mocks.getChatState }),
}));

vi.mock("@/views/chat/composables/useResumableUploads", () => ({
  useResumableUploads: () => mocks.uploadQueue,
}));

vi.mock("vue-router", () => ({
  useRouter: () => ({ back: mocks.routerBack, push: mocks.routerPush }),
  useRoute: () => ({ query: mocks.routeQuery }),
}));

function resetMocks(): void {
  mocks.state = ref({
    runId: null,
    status: "RUNNING",
    reportRevision: -1,
    visibleReport: "",
    intermediateReport: "",
    finalReport: "",
    degraded: false,
    failures: [],
    artifacts: [],
    phase: "idle",
    requestId: null,
    uploadTransfer: null,
    projection: null,
    error: null,
    dialogueId: null,
    messageId: null,
  });
  mocks.submit.mockReset();
  mocks.submit.mockResolvedValue(null);
  mocks.getTaskLifecycle.mockReset();
  mocks.getTaskLifecycle.mockResolvedValue({
    code: 200,
    data: {
      id: 19,
      phase: "RUNNING",
      terminal: false,
      child_task_count: 0,
      child_work_accepted: false,
      report_revision: 0,
      artifact_summary: {
        image_count: 0,
        output_directory_count: 0,
        has_report: false,
      },
      reconciliation: "FRESH",
      tracking_degraded: false,
      error_code: null,
    },
  });
  mocks.routerPush.mockReset();
  mocks.routerPush.mockResolvedValue(undefined);
  mocks.routeQuery = {};
  mocks.chatState.fileList = [];
  mocks.uploadQueue.hasBlockingUploads = ref(false);
  mocks.uploadQueue.completedAssetIds = ref([]);
  mocks.uploadQueue.removeUpload.mockReset();
  mocks.uploadQueue.removeUpload.mockResolvedValue(undefined);
  mocks.capabilities.loaded.value = true;
  REMOTE_AGENT_PRODUCT_REGISTRY.DigitalDesignAgent.live = true;
}

function mountView(state?: BotLifecycleState) {
  return createTestAppContext().mount(DigitalDesignAgentView, {
    attachTo: document.body,
    props: state ? { state } : undefined,
    global: {
      stubs: {
        ResearchArtifactShell: {
          template:
            '<section data-test="artifact-shell"><button data-test="design-reset" @click="$emit(\'action\', \'reset\')">reset</button><slot name="content"/><slot name="activity"/></section>',
        },
        BotReportState: {
          template: '<div data-test="bot-report-state" />',
        },
      },
    },
  });
}

async function fillValidForm(
  wrapper: ReturnType<typeof mountView>,
  overrides: {
    question?: string;
    geneId?: string;
    speciesCode?: string;
  } = {}
) {
  await wrapper
    .get('[data-test="design-question"]')
    .setValue(
      overrides.question ??
        "How can I fine-tune the expression of this gene? Please help design an experiment."
    );
  await wrapper
    .get('[data-test="design-gene-id"]')
    .setValue(overrides.geneId ?? "AT1G01010");
  await wrapper
    .get('[data-test="design-species-code"]')
    .setValue(overrides.speciesCode ?? "ath");
}

describe("DigitalDesignAgentView pre-submit confirmation", () => {
  beforeEach(() => {
    resetMocks();
    clearConsultationHandoff();
  });

  afterEach(() => {
    clearConsultationHandoff();
    document.body.innerHTML = "";
  });

  it("submits once after explicit confirmation", async () => {
    let resolveSubmit!: () => void;
    mocks.submit.mockImplementationOnce(
      () =>
        new Promise<null>((resolve) => {
          resolveSubmit = () => resolve(null);
        })
    );
    const wrapper = mountView();
    await fillValidForm(wrapper);

    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();

    expect(mocks.submit).not.toHaveBeenCalled();
    const panel = wrapper.get('[data-test="design-confirmation"]');
    expect(panel.attributes("role")).toBe("region");
    expect(panel.text()).toContain("AT1G01010");
    expect(panel.text()).toContain("ath");
    expect(panel.text()).toContain(
      "How can I fine-tune the expression of this gene?"
    );
    expect(panel.text()).not.toMatch(/12[-–]48/);
    expect(wrapper.find('[data-test="design-progress"]').exists()).toBe(false);

    // Two rapid synchronous clicks before the promise settles must submit strictly once.
    const confirmBtn = wrapper.get('[data-test="design-confirm-submit"]');
    const firstClick = confirmBtn.trigger("click");
    const secondClick = confirmBtn.trigger("click");
    await Promise.all([firstClick, secondClick]);

    expect(mocks.submit).toHaveBeenCalledTimes(1);
    expect(mocks.submit).toHaveBeenCalledWith({
      query:
        "How can I fine-tune the expression of this gene? Please help design an experiment.",
      attachments: [],
      resolver: { geneId: "AT1G01010", speciesCode: "ath" },
    });

    resolveSubmit();
    await flushPromises();
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      false
    );
    wrapper.unmount();
  });

  it("does not create a run on back-to-edit or switch-to-consultation, and stages consultation draft on switch", async () => {
    mocks.chatState.fileList = [
      {
        localId: "u1",
        assetId: "file_secret_asset_1",
        name: "promoter.fasta",
        size: 10,
        type: "text/plain",
        file: null,
        status: "completed",
        partSize: 10,
        partCount: 1,
        receivedParts: [1],
        loadedBytes: 10,
        speedBytesPerSecond: 0,
        etaSeconds: null,
        retryCount: 0,
        errorCode: null,
      },
    ];
    mocks.uploadQueue.completedAssetIds.value = [
      { asset_id: "file_secret_asset_1" },
    ];
    const wrapper = mountView();
    await fillValidForm(wrapper, {
      question: "Should I test a promoter deletion first?",
      geneId: "AT1G01010",
      speciesCode: "ath",
    });

    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    const summaryText = wrapper
      .get('[data-test="design-confirm-summary"]')
      .text();
    expect(summaryText).toContain("promoter.fasta");
    expect(summaryText).not.toContain("file_secret_asset_1");

    // Back to edit: closes panel, keeps inputs, creates no run.
    await wrapper.get('[data-test="design-confirm-edit"]').trigger("click");
    await nextTick();
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      false
    );
    expect(wrapper.get('[data-test="design-question"]').element).toHaveProperty(
      "value",
      "Should I test a promoter deletion first?"
    );
    expect(mocks.submit).not.toHaveBeenCalled();

    // Re-open confirmation and switch to consultation: stages draft, navigates to /chat, creates no run.
    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-consult"]').trigger("click");
    await flushPromises();

    expect(mocks.submit).not.toHaveBeenCalled();
    expect(mocks.routerPush).toHaveBeenCalledWith({ name: "chat" });
    const staged = consumeConsultationHandoff();
    expect(staged).not.toBeNull();
    expect(staged?.preferredMode).toBe("instant");
    expect(staged?.query).toContain("Should I test a promoter deletion first?");
    expect(staged?.query).toContain("AT1G01010");
    expect(staged?.query).toContain("ath");
    expect(staged?.query).not.toContain("file_secret_asset_1");
    wrapper.unmount();
  });

  it("invalidates prior confirmation when question, gene ID, species code, or attachments change", async () => {
    const wrapper = mountView();
    await fillValidForm(wrapper);

    for (const mutate of [
      () =>
        wrapper
          .get('[data-test="design-question"]')
          .setValue("Edited design question"),
      () => wrapper.get('[data-test="design-gene-id"]').setValue("AT2G02020"),
      () => wrapper.get('[data-test="design-species-code"]').setValue("osa"),
      async () => {
        mocks.uploadQueue.completedAssetIds.value = [
          { asset_id: "file_added" },
        ];
        await nextTick();
      },
    ]) {
      await wrapper.get("form.digital-design-form").trigger("submit");
      await nextTick();
      expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
        true
      );

      await mutate();
      await nextTick();
      expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
        false
      );
      expect(mocks.submit).not.toHaveBeenCalled();
    }
    wrapper.unmount();
  });

  it("allows explicit retry after a confirmed submit failure without re-prompting, until inputs change", async () => {
    mocks.submit
      .mockRejectedValueOnce(new Error("transient failure"))
      .mockResolvedValueOnce(null);
    const wrapper = mountView();
    await fillValidForm(wrapper, { question: "Design retryable run" });

    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-submit"]').trigger("click");
    await flushPromises();

    expect(mocks.submit).toHaveBeenCalledTimes(1);
    expect(wrapper.find('[data-test="design-form-error"]').exists()).toBe(true);
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      false
    );
    const retryBtn = wrapper.get('[data-test="design-retry-submit"]');
    expect(retryBtn.exists()).toBe(true);

    // Explicit retry submits directly without reopening confirmation.
    await retryBtn.trigger("click");
    await flushPromises();
    expect(mocks.submit).toHaveBeenCalledTimes(2);
    expect(wrapper.find('[data-test="design-retry-submit"]').exists()).toBe(
      false
    );

    // Fail again, then edit input -> retry disappears and confirmation is required again.
    mocks.submit.mockRejectedValueOnce(new Error("second failure"));
    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-submit"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-test="design-retry-submit"]').exists()).toBe(
      true
    );

    await wrapper
      .get('[data-test="design-question"]')
      .setValue("Modified after failure");
    await nextTick();
    expect(wrapper.find('[data-test="design-retry-submit"]').exists()).toBe(
      false
    );

    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      true
    );
    expect(mocks.submit).toHaveBeenCalledTimes(3);
    wrapper.unmount();
  });

  it("blocks confirmation submission if a blocking upload starts while confirmation is open", async () => {
    const wrapper = mountView();
    await fillValidForm(wrapper);

    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    mocks.uploadQueue.hasBlockingUploads.value = true;
    await nextTick();

    const confirmBtn = wrapper.get('[data-test="design-confirm-submit"]');
    expect(confirmBtn.element).toHaveProperty("disabled", true);
    await confirmBtn.trigger("click");
    expect(mocks.submit).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("never opens confirmation when restoring an existing run via props.state", () => {
    const restored: BotLifecycleState = {
      runId: "run-restored",
      status: "RUNNING",
      reportRevision: 1,
      visibleReport: "Restored report",
      intermediateReport: "Restored report",
      finalReport: "",
      degraded: false,
      failures: [],
      artifacts: [],
    };
    const wrapper = mountView(restored);
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      false
    );
    expect(wrapper.find('[data-test="design-artifact"]').exists()).toBe(true);
    expect(mocks.submit).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("clears staged consultation handoff when navigation to /chat fails or is aborted", async () => {
    mocks.routerPush.mockResolvedValueOnce({ type: 16 });
    const wrapper = mountView();
    await fillValidForm(wrapper, {
      question: "Should I test a promoter deletion first?",
      geneId: "AT1G01010",
      speciesCode: "ath",
    });
    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-consult"]').trigger("click");
    await flushPromises();

    expect(consumeConsultationHandoff()).toBeNull();

    mocks.routerPush.mockRejectedValueOnce(new Error("navigation failed"));
    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-consult"]').trigger("click");
    await flushPromises();

    expect(consumeConsultationHandoff()).toBeNull();
    wrapper.unmount();
  });

  it("clears retryable confirmation state on reset and never confirms restored dialogue runs", async () => {
    mocks.submit.mockRejectedValueOnce(new Error("submit failed"));
    const wrapper = mountView({
      runId: "run-done",
      status: "SUCCEEDED",
      reportRevision: 1,
      visibleReport: "Prior report",
      intermediateReport: "",
      finalReport: "Prior report",
      degraded: false,
      failures: [],
      artifacts: [],
    });
    await fillValidForm(wrapper, { question: "Start another run" });
    await wrapper.get("form.digital-design-form").trigger("submit");
    await nextTick();
    await wrapper.get('[data-test="design-confirm-submit"]').trigger("click");
    await flushPromises();
    expect(wrapper.find('[data-test="design-retry-submit"]').exists()).toBe(
      true
    );

    await wrapper.get('[data-test="design-reset"]').trigger("click");
    await nextTick();
    expect(wrapper.find('[data-test="design-retry-submit"]').exists()).toBe(
      false
    );
    expect(wrapper.find('[data-test="design-confirmation"]').exists()).toBe(
      false
    );
    wrapper.unmount();

    mocks.routeQuery = { dialogue_id: "dialogue-restored" };
    mocks.state.value = {
      ...mocks.state.value,
      runId: "run-active-restored",
      phase: "running",
      dialogueId: "dialogue-restored",
      messageId: "19",
    };
    const activeRestored = mountView();
    expect(
      activeRestored.find('[data-test="design-confirmation"]').exists()
    ).toBe(false);
    expect(activeRestored.find('[data-test="design-artifact"]').exists()).toBe(
      true
    );
    expect(mocks.submit).toHaveBeenCalledTimes(1);
    activeRestored.unmount();
  });

  it("uses semantic CSS tokens with zero hardcoded hex colors and stacks confirmation summary on narrow screens", () => {
    const styles = DESIGN_VIEW_SOURCE.slice(
      DESIGN_VIEW_SOURCE.indexOf("<style")
    );
    expect(styles).not.toMatch(/#[\da-f]{3,8}\b/i);
    expect(styles).toMatch(
      /@media\s*\(max-width:\s*700px\)[\s\S]*\.digital-design-confirmation__summary\s*>\s*div[\s\S]*grid-template-columns:\s*1fr/
    );
  });
});
