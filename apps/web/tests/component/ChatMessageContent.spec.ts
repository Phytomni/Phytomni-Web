import { describe, expect, it, vi } from "vitest";
import { type VueWrapper } from "@vue/test-utils";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

// Real scientific Markdown / DeepGenome import graphs pull vue-element-plus-x CSS.
vi.mock("vue-element-plus-x", () => ({
  XMarkdown: { name: "XMarkdown", template: "<div><slot /></div>" },
  Typewriter: { name: "Typewriter", template: "<div></div>" },
  FilesCard: { name: "FilesCard", template: "<div></div>" },
  Prompts: { name: "Prompts", template: "<div></div>" },
}));

import ChatMessageContent from "@/views/chat/components/ChatMessageContent.vue";
import type { ChatMessage, ContentBlock } from "@/views/chat/types";
import type { AgentTaskLifecycle } from "@/api/types";
import type { A2uiSurfaceActionEvent } from "@/views/chat/composables/useA2uiInteraction";
import type { ScientificCitationActivation } from "@/utils/scientific-markdown/types";
import {
  MESSAGE_SHORT_GENERIC,
  MESSAGE_LONG_GENERIC,
  MESSAGE_CITED,
  MESSAGE_DEEP_GENOME,
  MESSAGE_TABLE,
  MESSAGE_STEPS,
  MESSAGE_IMAGE,
  MESSAGE_STREAMING,
  MESSAGE_INTERLEAVED_STREAMING,
  MESSAGE_STREAM_REFS_CAPTURED,
  MESSAGE_FIXTURES,
  PHASE_3B_MESSAGE_KEYS,
  SHORT_GENERIC_MARKDOWN,
  LONG_GENERIC_MARKDOWN,
  CITED_MARKDOWN,
  FIXTURE_REFERENCE_DOC,
} from "../fixtures/chat";
import { getSharedMessageFixture } from "../visual/chat/fixture-data";
import { mountWithApp } from "../helpers/test-app-context";
import { isCompletedDeepGenomeMessage } from "@/views/chat/utils/artifact-policy";
import { initBotLifecycleState } from "@/views/chat/streaming/botLifecycleReducer";
import { parseBotProjection } from "@/views/chat/botProjection";

const CHAT_SOURCE = readFileSync(
  resolve(__dirname, "../../src/views/chat/ChatView.vue"),
  "utf8"
);

const EMPTY_IMAGES = {} as Record<string, string[]>;
const EMPTY_LOADING = {} as Record<string, boolean>;

type Branch =
  | "stream"
  | "gene-network"
  | "digital-design"
  | "deep-genome"
  | "artifact-preview"
  | "cited"
  | "markdown"
  | "table"
  | "legacy";

/** Mirror of the live truthiness gate (empty arrays are truthy). */
function expectedBranch(message: ChatMessage): Branch {
  const entersBubble =
    message.role === "user" ||
    (message.role === "assistant" && message.tool_name === "DeepGenomeAgent") ||
    (!message.steps && !message.tableHeaders);
  if (entersBubble) {
    if (
      message.role === "assistant" &&
      (message.streaming || (message.blocks && message.blocks.length))
    ) {
      return "stream";
    }
    if (
      message.role === "assistant" &&
      message.tool_name === "GeneNetworkAgent"
    ) {
      return "gene-network";
    }
    if (
      message.role === "assistant" &&
      message.tool_name === "DigitalDesignAgent"
    ) {
      return "digital-design";
    }
    if (isCompletedDeepGenomeMessage(message)) {
      return "artifact-preview";
    }
    if (
      message.role === "assistant" &&
      message.tool_name === "DeepGenomeAgent"
    ) {
      return "deep-genome";
    }
    if (
      message.doc_list &&
      message.doc_list.length > 0 &&
      message.role === "assistant"
    ) {
      return "cited";
    }
    return "markdown";
  }
  if (message.tableHeaders) {
    return "table";
  }
  return "legacy";
}

function detectBranch(wrapper: VueWrapper): Branch {
  if (wrapper.find('[data-testid="stream-message"]').exists()) return "stream";
  if (wrapper.find(".research-artifact-preview").exists())
    return "artifact-preview";
  if (wrapper.find('[data-testid="deep-genome"]').exists())
    return "deep-genome";
  if (wrapper.find('[data-testid="cited-answer"]').exists()) return "cited";
  if (wrapper.find(".gene-network-images").exists()) {
    const tool = (wrapper.props("message") as ChatMessage).tool_name;
    return tool === "DigitalDesignAgent" ? "digital-design" : "gene-network";
  }
  if (wrapper.find(".table-response").exists()) return "table";
  if (wrapper.find(".ai-response").exists()) return "legacy";
  if (wrapper.find('[data-testid="scientific-markdown"]').exists())
    return "markdown";
  throw new Error(`Unable to detect branch from: ${wrapper.html()}`);
}

const mountContent = (
  message: ChatMessage,
  overrides: Record<string, unknown> = {}
) =>
  mountWithApp(ChatMessageContent, {
    props: {
      message,
      index: 0,
      isLastMessage: true,
      artifactPreview: isCompletedDeepGenomeMessage(message)
        ? {
            title: "Finished",
            kind: "Deep Genome Agent",
            summary: "Deep genome analysis",
            openLabel: "View",
          }
        : null,
      geneNetworkImages: EMPTY_IMAGES,
      geneNetworkImagesLoading: EMPTY_LOADING,
      digitalDesignImages: EMPTY_IMAGES,
      digitalDesignImagesLoading: EMPTY_LOADING,
      ...overrides,
    },
    global: {
      stubs: {
        StreamMessage: {
          name: "StreamMessage",
          props: ["blocks", "ns", "references", "claimEvidence"],
          emits: ["a2ui-action", "a2ui-retry", "citation-activate"],
          template:
            "<div data-testid=\"stream-message\" :data-ns=\"ns === undefined || ns === '' ? '__absent__' : ns\" :data-ref-count=\"Array.isArray(references) && references.length ? String(references.length) : '0'\" :data-claim-count=\"Array.isArray(claimEvidence) ? String(claimEvidence.length) : '0'\" />",
        },
        DeepGenomeResultViewer: {
          name: "DeepGenomeResultViewer",
          props: {
            markdown: String,
            references: Array,
            resources: Array,
            ns: String,
            renderingFileId: String,
            embedded: Boolean,
            showActions: Boolean,
            showReferences: Boolean,
          },
          template:
            "<div data-testid=\"deep-genome\" :data-ns=\"ns === undefined ? '__absent__' : ns\" :data-embedded=\"embedded ? 'true' : 'false'\" :data-show-actions=\"showActions ? 'true' : 'false'\" :data-show-references=\"showReferences ? 'true' : 'false'\" :data-resource-count=\"Array.isArray(resources) ? String(resources.length) : '0'\" />",
        },
        CitedAnswer: {
          name: "CitedAnswer",
          props: [
            "content",
            "references",
            "claimEvidence",
            "ns",
            "instantMessage",
          ],
          template:
            '<div data-testid="cited-answer" :data-ns="ns === undefined ? \'__absent__\' : ns" :data-claim-count="Array.isArray(claimEvidence) ? String(claimEvidence.length) : \'0\'" />',
        },
        ScientificMarkdown: {
          name: "ScientificMarkdown",
          props: ["source", "citationNamespace"],
          template:
            '<div data-testid="scientific-markdown" :data-ns="citationNamespace === undefined ? \'__absent__\' : citationNamespace">{{ source }}</div>',
        },
        ScientificMarkdownTypewriter: {
          name: "ScientificMarkdownTypewriter",
          props: ["source", "citationNamespace"],
          emits: ["finish"],
          template:
            '<div data-testid="scientific-markdown" :data-ns="citationNamespace === undefined ? \'__absent__\' : citationNamespace">{{ source }}</div>',
        },
        ElTable: {
          name: "ElTable",
          template: '<div data-testid="el-table" />',
        },
        ElTableColumn: true,
        ElIcon: true,
        Loading: true,
      },
      mocks: {
        $t: (key: string) =>
          ({
            "chat.lifecycle.preparing": "Preparing",
            "chat.lifecycle.running": "Running",
            "chat.lifecycle.finalizing": "Finalizing",
            "chat.lifecycle.succeeded": "Succeeded",
            "chat.lifecycle.failed": "Failed",
            "chat.lifecycle.timed_out": "Timed out",
            "chat.lifecycle.cancelled": "Cancelled",
            "chat.lifecycle.resultUnavailable":
              "The task finished, but the report is not yet available.",
          })[key] || key,
      },
    },
  });

const block = (text = "hi"): ContentBlock => ({
  type: "markdown",
  authority: "web",
  text,
});

describe("ChatMessageContent branch selection (truthiness gate)", () => {
  it("opens a partial projection report despite an empty body and cached running lifecycle", async () => {
    const wrapper = mountContent(
      {
        role: "assistant",
        id: "42",
        tool_name: "DeepGenomeAgent",
        status: "FAILED",
        content: "",
        botLifecycle: initBotLifecycleState(),
        botProjection: parseBotProjection({
          agent: "DeepGenomeAgent",
          status: "FAILED",
          report_revision: 3,
          final_report: "Server task created: synthetic",
          intermediate_report: "# Retained science [1]",
          report: {
            state: "degraded",
            degraded: true,
            source_artifact_count: 2,
          },
          report_warning_codes: ["report_synthesis_failed"],
        }),
      },
      {
        artifactPreview: {
          title: "Partial report available",
          kind: "Deep Genome",
          summary: "",
          openLabel: "View",
        },
      }
    );
    expect(wrapper.find(".research-artifact-preview").exists()).toBe(true);
    expect(wrapper.text()).toContain("Partial report available");
    expect(wrapper.find('[data-test="send-progress"]').exists()).toBe(false);
    await wrapper.get(".research-artifact-preview button").trigger("click");
    expect(wrapper.emitted("open-artifact")).toHaveLength(1);
    wrapper.unmount();
  });

  it("mounts and downloads a ready archive with no scientific body or View card", async () => {
    const artifact = {
      id: "archive-synthetic",
      name: "design-results.zip",
      kind: "archive" as const,
    };
    const wrapper = mountContent({
      role: "assistant",
      id: "43",
      tool_name: "DigitalDesignAgent",
      status: "SUCCEEDED",
      content: "",
      artifacts: [artifact],
      botProjection: parseBotProjection({
        agent: "DigitalDesignAgent",
        status: "SUCCEEDED",
        report: { state: "degraded", degraded: true, source_artifact_count: 2 },
        report_warning_codes: ["report_synthesis_failed"],
        result_archive_v1: true,
        delivery: {
          schema_version: 1,
          required: true,
          status: "ready",
          revision: 1,
          name: artifact.name,
          size_bytes: 24,
          error_code: null,
          retryable: false,
        },
      }),
    });
    expect(wrapper.find(".research-artifact-preview").exists()).toBe(false);
    expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
      false
    );
    expect(wrapper.find('[data-test="send-progress"]').exists()).toBe(false);
    await wrapper.get('[data-test="result-archive-download"]').trigger("click");
    expect(wrapper.emitted("download-result-archive")).toEqual([[artifact]]);
    expect(wrapper.text()).toContain("Scientific report unavailable");
    wrapper.unmount();
  });

  it.each([
    {
      error_code: "artifact_listing_failed" as const,
      retryable: true,
      retryVisible: true,
    },
    {
      error_code: "archive_inventory_limit_exceeded" as const,
      retryable: false,
      retryVisible: true,
    },
  ])(
    "keeps the report visible while archive delivery is $error_code",
    ({ error_code, retryable, retryVisible }) => {
      const wrapper = mountContent({
        role: "assistant",
        id: `archive-failure-${error_code}`,
        tool_name: "AnalystAgent",
        status: "SUCCEEDED",
        content: "# Valid analysis report\n\nThe report remains available.",
        delivery: {
          schema_version: 1,
          required: true,
          status: "failed",
          revision: 2,
          name: null,
          size_bytes: null,
          error_code,
          retryable,
        },
      });

      expect(
        wrapper.get('[data-testid="scientific-markdown"]').text()
      ).toContain("Valid analysis report");
      expect(
        wrapper.find('[data-test="result-archive-download"]').exists()
      ).toBe(false);
      expect(wrapper.find('[data-test="result-archive-retry"]').exists()).toBe(
        retryVisible
      );
      wrapper.unmount();
    }
  );
  const lifecycle = (
    phase: AgentTaskLifecycle["phase"]
  ): AgentTaskLifecycle => ({
    id: 1,
    phase,
    terminal: ["SUCCEEDED", "FAILED", "TIMED_OUT", "CANCELLED"].includes(phase),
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
  });

  it("hides an Analyst acknowledgement while running and after success overtakes history", async () => {
    const message: ChatMessage = {
      role: "assistant",
      tool_name: "AnalystAgent",
      status: "RUNNING",
      content: "Task created successfully:synthetic",
      instantMessage: true,
    };
    const wrapper = mountContent(message);
    expect(wrapper.get(".agent-lifecycle").text()).toBe("Running");
    expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
      false
    );

    await wrapper.setProps({
      message: { ...message, instantMessage: false },
      lifecycle: lifecycle("SUCCEEDED"),
    });
    expect(wrapper.get(".message-text").text()).toBe("Succeeded");
    expect(wrapper.find('[data-testid="routing-notice"]').exists()).toBe(false);

    await wrapper.setProps({ message: { ...message, content: "# Report" } });
    expect(wrapper.get('[data-testid="scientific-markdown"]').text()).toBe(
      "# Report"
    );
  });

  it("shows only the terminal status when a projection ends a stale running task", () => {
    const wrapper = mountContent(
      {
        role: "assistant",
        tool_name: "AnalystAgent",
        status: "RUNNING",
        content: "Task created: synthetic",
        botProjection: parseBotProjection({
          agent: "AnalystAgent",
          status: "FAILED",
          report_revision: 2,
        }),
      },
      { lifecycle: lifecycle("RUNNING") }
    );
    expect(wrapper.get(".agent-lifecycle").text()).toBe("Failed");
    expect(wrapper.text()).toBe("Failed");
  });

  it.each(["DigitalDesignAgent", "GeneNetworkAgent"])(
    "keeps %s placeholders out of the report while images finalize",
    (tool_name) => {
      const run = lifecycle("FINALIZING");
      run.artifact_summary.image_count = 1;
      const wrapper = mountContent(
        { role: "assistant", tool_name, content: "Server task created: test" },
        { lifecycle: run }
      );
      expect(wrapper.get(".agent-lifecycle").text()).toBe("Finalizing");
      expect.soft(wrapper.find(".images-loading").exists()).toBe(true);
      expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
        false
      );
    }
  );

  it("prefers terminal history to stale active polling without a projection", () => {
    const wrapper = mountContent(
      {
        role: "assistant",
        tool_name: "AnalystAgent",
        status: "FAILED",
        content: "",
      },
      { lifecycle: lifecycle("RUNNING") }
    );
    expect(wrapper.get(".agent-lifecycle").text()).toBe("Failed");
    expect(wrapper.text()).not.toContain("Running");
  });

  it("uses persisted message status before lifecycle polling attaches", () => {
    for (const tool_name of [
      "GeneNetworkAgent",
      "DigitalDesignAgent",
    ] as const) {
      const running = mountContent({
        role: "assistant",
        content: "",
        id: `${tool_name}-status-running`,
        tool_name,
        status: "RUNNING",
      });
      expect(running.text()).toContain("Running");
      expect(running.text()).not.toContain("common.noData");

      const failed = mountContent({
        role: "assistant",
        content: "",
        id: `${tool_name}-status-failed`,
        tool_name,
        status: "FAILED",
      });
      expect(failed.text()).toContain("Failed");
      expect(failed.text()).not.toContain("common.noData");
    }
  });

  it.each(["TIMEOUT", "TIMED_OUT"])(
    "renders a Research %s row as timed out without mounting an artifact",
    (status) => {
      const wrapper = mountContent(
        {
          role: "assistant",
          content: "",
          id: `research-${status.toLowerCase()}`,
          tool_name: "InSilicoResearchAgent",
          status,
          doc_list: [],
        },
        {
          artifactPreview: {
            title: "Finished",
            kind: "In Silico Research Agent",
            summary: "Research result",
            openLabel: "View",
          },
        }
      );

      expect(wrapper.get(".agent-lifecycle").text()).toBe("Timed out");
      expect(wrapper.find(".research-artifact-preview").exists()).toBe(false);
      expect(wrapper.find('[data-testid="cited-answer"]').exists()).toBe(false);
      expect(wrapper.text()).not.toContain("No references available.");
      expect(wrapper.text()).not.toContain("Finished");
      expect(wrapper.text()).not.toContain("Failed");
    }
  );

  it("renders lifecycle before specialized-agent artifact emptiness", () => {
    for (const tool_name of [
      "GeneNetworkAgent",
      "DigitalDesignAgent",
    ] as const) {
      const preparing = mountContent(
        {
          role: "assistant",
          content: "",
          id: `${tool_name}-preparing`,
          tool_name,
        },
        { lifecycle: lifecycle("PREPARING") }
      );
      expect(preparing.text()).toContain("Preparing");
      expect(preparing.text()).not.toContain("common.noData");

      const failed = mountContent(
        {
          role: "assistant",
          content: "",
          id: `${tool_name}-failed`,
          tool_name,
        },
        { lifecycle: lifecycle("FAILED") }
      );
      expect(failed.text()).toContain("Failed");
      expect(failed.text()).not.toContain("common.noData");

      const cancelled = mountContent(
        {
          role: "assistant",
          content: "",
          id: `${tool_name}-cancelled`,
          tool_name,
        },
        { lifecycle: lifecycle("CANCELLED") }
      );
      expect(cancelled.text()).toContain("Cancelled");
      expect(cancelled.text()).not.toContain("common.noData");

      const report = mountContent(
        {
          role: "assistant",
          content: "partial report",
          id: `${tool_name}-report`,
          tool_name,
        },
        { lifecycle: lifecycle("RUNNING") }
      );
      expect(report.text()).toContain("Running");
      expect(
        report.findComponent({ name: "ScientificMarkdown" }).props("source")
      ).toBe("partial report");

      const pendingImage = mountContent(
        { role: "assistant", content: "", id: `${tool_name}-image`, tool_name },
        {
          lifecycle: {
            ...lifecycle("RUNNING"),
            artifact_summary: {
              image_count: 1,
              output_directory_count: 0,
              has_report: false,
            },
          },
        }
      );
      expect(pendingImage.text()).toContain("Running");
      expect(pendingImage.text()).not.toContain("common.noData");

      const imageId = `${tool_name}-success`;
      const successfulImage = mountContent(
        { role: "assistant", content: "", id: imageId, tool_name },
        {
          lifecycle: lifecycle("SUCCEEDED"),
          ...(tool_name === "GeneNetworkAgent"
            ? {
                geneNetworkImages: {
                  [imageId]: ["data:image/svg+xml,%3Csvg/%3E"],
                },
              }
            : {
                digitalDesignImages: {
                  [imageId]: ["data:image/svg+xml,%3Csvg/%3E"],
                },
              }),
        }
      );
      expect(successfulImage.find("img.result-image").exists()).toBe(true);

      const empty = mountContent(
        { role: "assistant", content: "", id: `${tool_name}-empty`, tool_name },
        { lifecycle: lifecycle("SUCCEEDED") }
      );
      expect(empty.text()).toContain("common.noData");

      const downloadOnly = mountContent(
        {
          role: "assistant",
          content: "",
          id: `${tool_name}-download`,
          tool_name,
        },
        {
          lifecycle: {
            ...lifecycle("SUCCEEDED"),
            artifact_summary: {
              image_count: 0,
              output_directory_count: 1,
              has_report: false,
            },
          },
        }
      );
      expect(downloadOnly.text()).not.toContain("common.noData");
    }
  });
  it("renders a non-blocking degraded context status without replacing the answer", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "Answer remains visible",
      contextNotice: { rebuilt: false, degraded: true },
    });

    expect(wrapper.get('[role="status"]').text()).toBe("chat.contextDegraded");
    expect(
      wrapper.findComponent({ name: "ScientificMarkdown" }).props("source")
    ).toBe("Answer remains visible");
  });

  it("shows a chat-fallback routing notice", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "plain chat answer",
      tool_name: "ChatAgent",
      route_reason_code: "CHAT_FALLBACK",
    });

    expect(wrapper.get('[data-testid="routing-notice"]').text()).toMatch(
      /routingFallbackChat|fell back to Chat/
    );
    const notice = wrapper.get('[data-testid="routing-notice"]');
    expect(notice.attributes("role")).toBe("status");
  });

  it("shows the selected agent after a successful Expert route", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "knowledge answer",
      tool_name: "KnowledgeAgent",
      route_reason_code: "ROUTER_SELECTED",
    });

    const label = wrapper.get('[data-testid="routing-notice"]');
    expect(label.text()).toBe("Knowledge Agent");
    expect(label.attributes("role")).toBeUndefined();
  });

  it("labels a known running agent without adding a second live status", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "",
      tool_name: "ReviewAgent",
      status: "RUNNING",
    });

    expect(wrapper.get('[data-testid="routing-notice"]').text()).toBe(
      "Review Agent"
    );
    expect(wrapper.findAll('[role="status"]')).toHaveLength(1);
    expect(wrapper.get('[role="status"]').text()).toBe("Running");
  });

  it("does not infer a route from the agent on a V2 execution shell", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "",
      tool_name: "ReviewAgent",
      status: "RUNNING",
      executionId: "turn-running",
    });
    expect(wrapper.find('[data-testid="routing-notice"]').exists()).toBe(false);
  });

  it("hides routing notices for instant chat", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "instant answer",
      tool_name: "ChatAgent",
      route_reason_code: "INSTANT_LOCK",
    });

    expect(wrapper.find('[data-testid="routing-notice"]').exists()).toBe(false);
  });

  it("keeps rebuilt-only context notices silent", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "Answer remains visible",
      contextNotice: { rebuilt: true, degraded: false },
    });

    expect(wrapper.find('[role="status"]').exists()).toBe(false);
  });

  const cases: Array<{ name: string; message: ChatMessage }> = [
    {
      name: "user bubble → markdown",
      message: { role: "user", content: "hello" },
    },
    {
      name: "assistant plain → markdown",
      message: { role: "assistant", content: "answer", tool_name: "ChatAgent" },
    },
    {
      name: "legacy object content → markdown",
      message: {
        role: "assistant",
        content: { final_answer: "legacy answer", steps: ["retrieve"] },
        tool_name: "ChatAgent",
      },
    },
    {
      name: "assistant streaming → stream",
      message: {
        role: "assistant",
        content: "",
        streaming: true,
        blocks: [block()],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "assistant non-empty blocks → stream",
      message: {
        role: "assistant",
        content: "",
        blocks: [block()],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "GeneNetworkAgent → gene-network",
      message: {
        role: "assistant",
        content: "",
        tool_name: "GeneNetworkAgent",
        id: "gn-1",
      },
    },
    {
      name: "DigitalDesignAgent → digital-design",
      message: {
        role: "assistant",
        content: "",
        tool_name: "DigitalDesignAgent",
        id: "dd-1",
      },
    },
    {
      name: "legacy DeepGenomeAgent with docs → embedded report",
      message: {
        role: "assistant",
        content: "md",
        tool_name: "DeepGenomeAgent",
        doc_list: [{ title: "Doc" }],
      },
    },
    {
      name: "referenced assistant → cited",
      message: {
        role: "assistant",
        content: "cited body",
        tool_name: "KnowledgeAgent",
        doc_list: [{ title: "Doc" }],
      },
    },
    {
      name: "ReviewAgent referenced assistant → cited",
      message: {
        role: "assistant",
        content: "review body",
        tool_name: "ReviewAgent",
        doc_list: [{ title: "Review source" }],
      },
    },
    {
      name: "truthy tableHeaders → table",
      message: {
        role: "assistant",
        content: [{ a: 1 }],
        tableHeaders: [{ prop: "a", label: "A" }],
        tool_name: "DataAgent",
      },
    },
    {
      name: "truthy steps (no table) → legacy",
      message: {
        role: "assistant",
        content: "final",
        steps: ["step-1"],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "absent steps/tableHeaders → bubble markdown",
      message: { role: "assistant", content: "x", tool_name: "ChatAgent" },
    },
    {
      name: "empty steps=[] is truthy → legacy",
      message: {
        role: "assistant",
        content: "final",
        steps: [],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "empty tableHeaders=[] is truthy → table",
      message: {
        role: "assistant",
        content: [],
        tableHeaders: [],
        tool_name: "DataAgent",
      },
    },
    {
      name: "user with structural fields still enters bubble",
      message: {
        role: "user",
        content: "q",
        steps: ["s"],
        tableHeaders: [{ prop: "a", label: "A" }],
      },
    },
    {
      name: "streaming + steps does not jump ahead of outer gate → legacy",
      message: {
        role: "assistant",
        content: "final",
        streaming: true,
        blocks: [block()],
        steps: ["s"],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "streaming + tableHeaders → table",
      message: {
        role: "assistant",
        content: [],
        streaming: true,
        blocks: [block()],
        tableHeaders: [{ prop: "a", label: "A" }],
        tool_name: "DataAgent",
      },
    },
    {
      name: "blocks + empty steps=[] → legacy (mixed)",
      message: {
        role: "assistant",
        content: "final",
        blocks: [block()],
        steps: [],
        tool_name: "ChatAgent",
      },
    },
    {
      name: "blocks + empty tableHeaders=[] → table (mixed)",
      message: {
        role: "assistant",
        content: [],
        blocks: [block()],
        tableHeaders: [],
        tool_name: "DataAgent",
      },
    },
  ];

  for (const { name, message } of cases) {
    it(name, () => {
      const want = expectedBranch(message);
      const wrapper = mountContent(message);
      expect(detectBranch(wrapper)).toBe(want);
    });
  }
});

describe("ChatMessageContent shared Phase 3B fixtures (branch order)", () => {
  const expectedByKey: Record<string, Branch> = {
    "short-generic": "markdown",
    "long-generic": "markdown",
    cited: "cited",
    "deep-genome": "artifact-preview",
    table: "table",
    steps: "legacy",
    image: "gene-network",
    streaming: "stream",
    "interleaved-streaming": "stream",
  };

  for (const key of PHASE_3B_MESSAGE_KEYS) {
    it(`fixture ${key} selects ${expectedByKey[key]}`, () => {
      const message = MESSAGE_FIXTURES[key];
      expect(detectBranch(mountContent(message))).toBe(expectedByKey[key]);
      expect(expectedBranch(message)).toBe(expectedByKey[key]);
    });
  }

  it("DeepGenome uses the artifact preview before generic cited rendering", () => {
    const wrapper = mountContent(MESSAGE_DEEP_GENOME, {
      artifactPreview: {
        title: "Finished",
        kind: "Deep Genome Agent",
        summary: "Deep genome analysis",
        openLabel: "View",
      },
    });
    expect(detectBranch(wrapper)).toBe("artifact-preview");
    expect(wrapper.find('[data-testid="cited-answer"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
      false
    );
  });

  it("formats InSilico artifact labels only on the Chat preview path", () => {
    const artifactPreview = {
      title: "Finished",
      kind: "In Silico Research Agent",
      summary: "Research report",
      openLabel: "View",
    };
    const wrapper = mountContent(
      { ...MESSAGE_DEEP_GENOME, tool_name: "InSilicoResearchAgent" },
      { artifactPreview }
    );
    expect(wrapper.get(".research-artifact-preview__kind em").text()).toBe(
      "In Silico"
    );
  });

  it("specialized families are never captured by generic Markdown", () => {
    for (const message of [
      MESSAGE_CITED,
      MESSAGE_DEEP_GENOME,
      MESSAGE_IMAGE,
      MESSAGE_TABLE,
      MESSAGE_STEPS,
      MESSAGE_STREAMING,
      MESSAGE_INTERLEAVED_STREAMING,
    ]) {
      const wrapper = mountContent(message);
      const branch = detectBranch(wrapper);
      // Bubble-path generic Markdown must not win over specialized families.
      expect(branch).not.toBe("markdown");
      // Bubble specialized renderers do not mount the generic renderer.
      if (
        branch === "cited" ||
        branch === "deep-genome" ||
        branch === "artifact-preview" ||
        branch === "stream" ||
        branch === "gene-network" ||
        branch === "digital-design" ||
        branch === "table"
      ) {
        expect(
          wrapper.find('[data-testid="scientific-markdown"]').exists()
        ).toBe(false);
      }
    }
  });

  it("harness imports the identical fixture objects (no copied bodies)", () => {
    expect(getSharedMessageFixture("short-generic")).toBe(
      MESSAGE_SHORT_GENERIC
    );
    expect(getSharedMessageFixture("long-generic")).toBe(MESSAGE_LONG_GENERIC);
    expect(getSharedMessageFixture("cited")).toBe(MESSAGE_CITED);
    expect(getSharedMessageFixture("deep-genome")).toBe(MESSAGE_DEEP_GENOME);
    expect(getSharedMessageFixture("table")).toBe(MESSAGE_TABLE);
    expect(getSharedMessageFixture("steps")).toBe(MESSAGE_STEPS);
    expect(getSharedMessageFixture("image")).toBe(MESSAGE_IMAGE);
    expect(getSharedMessageFixture("streaming")).toBe(MESSAGE_STREAMING);
    expect(getSharedMessageFixture("interleaved-streaming")).toBe(
      MESSAGE_INTERLEAVED_STREAMING
    );
    expect(MESSAGE_SHORT_GENERIC.content).toBe(SHORT_GENERIC_MARKDOWN);
    expect(MESSAGE_LONG_GENERIC.content).toBe(LONG_GENERIC_MARKDOWN);
    expect(MESSAGE_CITED.content).toBe(CITED_MARKDOWN);
    expect(MESSAGE_CITED.doc_list?.[0]).toEqual(FIXTURE_REFERENCE_DOC);
  });
});

describe("ChatMessageContent DeepGenome lifecycle presentation", () => {
  const deepGenomeMessage = (
    overrides: Partial<ChatMessage> = {}
  ): ChatMessage => ({
    role: "assistant",
    content: "",
    id: "42",
    tool_name: "DeepGenomeAgent",
    ...overrides,
  });

  it.each([
    { id: "42", executionId: undefined, expected: "42" },
    { id: "demo", executionId: undefined, expected: undefined },
    { id: "msg-assistant", executionId: "turn-42", expected: undefined },
    { id: "77", executionId: "turn-77", expected: undefined },
  ])(
    "only supplies a persisted row id for inline PDF export ($id)",
    ({ id, executionId, expected }) => {
      const wrapper = mountContent(
        deepGenomeMessage({ id, executionId, content: "# Report" }),
        { artifactPreview: null }
      );
      const viewer = wrapper.getComponent({ name: "DeepGenomeResultViewer" });
      expect(viewer.props("renderingFileId")).toBe(expected);
    }
  );

  it("keeps final actions off a persisted finalizing report", () => {
    const wrapper = mountContent(
      deepGenomeMessage({ status: "FINALIZING", content: "# Report" }),
      { artifactPreview: null }
    );
    expect(wrapper.get(".agent-lifecycle").text()).toBe("Finalizing");
    const viewer = wrapper.getComponent({ name: "DeepGenomeResultViewer" });
    expect(viewer.props("showActions")).toBe(false);
  });

  it("passes DeepGenome Markdown newlines and literal backslashes unchanged", () => {
    const content = String.raw`line1
line2\nline3`;
    const wrapper = mountContent(deepGenomeMessage({ content }), {
      artifactPreview: null,
    });

    expect(
      wrapper
        .findComponent({ name: "DeepGenomeResultViewer" })
        .props("markdown")
    ).toBe(content);
  });

  it("renders an anchored task placeholder as preparing without raw content", () => {
    const wrapper = mountContent(
      deepGenomeMessage({ content: "Server task created: child-task-123" })
    );

    expect(wrapper.text()).toContain("Preparing");
    expect(wrapper.text()).not.toContain("Server task created");
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
      false
    );
  });

  it("renders a running empty result without viewer or reference fallback", () => {
    const wrapper = mountContent(deepGenomeMessage({ status: "RUNNING" }));

    expect(wrapper.text()).toContain("Running");
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain("No references available.");
  });

  it("renders a running partial report as a View candidate", () => {
    const wrapper = mountContent(
      deepGenomeMessage({
        status: "RUNNING",
        content: "# Partial report",
      })
    );

    expect(wrapper.text()).toContain("Running");
    expect(wrapper.find(".research-artifact-preview").exists()).toBe(true);
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it("keeps a running partial report in the View path when references exist", () => {
    const wrapper = mountContent(
      deepGenomeMessage({
        status: "RUNNING",
        content: "# Partial report",
        doc_list: [{ title: "Partial source" }],
      })
    );

    expect(wrapper.find(".research-artifact-preview").exists()).toBe(true);
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it.each([
    ["FAILED", "Failed"],
    ["CANCELLED", "Cancelled"],
  ])("renders a %s partial report as a View candidate", (status, label) => {
    const wrapper = mountContent(
      deepGenomeMessage({ status, content: "# Partial report" })
    );

    expect(wrapper.text()).toContain(label);
    expect(wrapper.find(".research-artifact-preview").exists()).toBe(true);
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it.each([
    ["FAILED", "Failed"],
    ["CANCELLED", "Cancelled"],
  ])(
    "renders a %s empty result as the terminal label only",
    (status, label) => {
      const wrapper = mountContent(deepGenomeMessage({ status }));

      expect(wrapper.text()).toContain(label);
      expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
      expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
        false
      );
    }
  );

  it("renders a succeeded meaningful report as an artifact preview", () => {
    const wrapper = mountContent(
      deepGenomeMessage({ status: "SUCCEEDED", content: "# Final report" })
    );

    expect(wrapper.find(".research-artifact-preview").exists()).toBe(true);
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it("renders bounded unavailable copy for a succeeded result without a report", () => {
    const wrapper = mountContent(deepGenomeMessage({ status: "SUCCEEDED" }));

    expect(wrapper.text()).toContain(
      "The task finished, but the report is not yet available."
    );
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it.each([
    {
      name: "active row with steps",
      status: "RUNNING",
      label: "Running",
      content: "Server task created: child-task-steps",
      structure: { steps: ["internal active step"] },
      hasViewer: false,
    },
    {
      name: "active row with table headers",
      status: "RUNNING",
      label: "Running",
      content: "# Partial active report",
      structure: {
        tableHeaders: [{ prop: "gene", label: "Gene" }],
      },
      hasViewer: false,
    },
    {
      name: "terminal row with steps",
      status: "FAILED",
      label: "Failed",
      content: "# Partial failed report",
      structure: { steps: ["internal terminal step"] },
      hasViewer: false,
    },
    {
      name: "terminal row with table headers",
      status: "CANCELLED",
      label: "Cancelled",
      content: "",
      structure: {
        tableHeaders: [{ prop: "gene", label: "Gene" }],
      },
      hasViewer: false,
    },
  ])(
    "keeps DeepGenome lifecycle precedence for a $name",
    ({ status, label, content, structure, hasViewer }) => {
      const wrapper = mountContent(
        deepGenomeMessage({ status, content, ...structure })
      );

      expect(wrapper.text()).toContain(label);
      expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(
        hasViewer
      );
      expect(wrapper.find(".table-response").exists()).toBe(false);
      expect(wrapper.find(".ai-response").exists()).toBe(false);
      expect(wrapper.find('[data-testid="scientific-markdown"]').exists()).toBe(
        false
      );
      expect(wrapper.text()).not.toContain("Server task created");
      expect(wrapper.text()).not.toContain("internal active step");
      expect(wrapper.text()).not.toContain("internal terminal step");
    }
  );
});

describe("ChatMessageContent namespace and message-owned stream context", () => {
  it("does not forward runtime transport props to StreamMessage", () => {
    const transport = async () => undefined;
    const wrapper = mountContent(
      {
        role: "assistant",
        content: "",
        streaming: true,
        blocks: [block()],
        tool_name: "ChatAgent",
        a2uiRuntime: {
          dialogueId: "dialogue-42",
          messageId: "142",
          runId: "run-42",
          transport,
        },
      },
      { index: 4 }
    );
    const stream = wrapper.findComponent({ name: "StreamMessage" });
    expect(stream.exists()).toBe(true);
    expect(stream.attributes("data-ns")).toBe("__absent__");
    expect(stream.props("runId")).toBeUndefined();
    expect(stream.props("transport")).toBeUndefined();
    expect(transport).toBeTypeOf("function");
  });

  it("keeps a context-free row free of transport props", () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "",
      streaming: true,
      blocks: [block()],
      tool_name: "ChatAgent",
    });
    const stream = wrapper.findComponent({ name: "StreamMessage" });
    expect(stream.props("runId")).toBeUndefined();
    expect(stream.props("transport")).toBeUndefined();
  });

  it("preserves typed A2UI action and retry events from StreamMessage", async () => {
    const wrapper = mountContent({
      role: "assistant",
      content: "",
      streaming: true,
      blocks: [block()],
      tool_name: "ChatAgent",
    });
    const stream = wrapper.findComponent({ name: "StreamMessage" });
    const event: A2uiSurfaceActionEvent = {
      surfaceId: "surface-1",
      intent: { widget: "confirm", payload: { accepted: true } },
    };
    await stream.vm.$emit("a2ui-action", event);
    await stream.vm.$emit("a2ui-retry", "surface-1");
    expect(wrapper.emitted("a2ui-action")).toEqual([[event]]);
    expect(wrapper.emitted("a2ui-retry")).toEqual([["surface-1"]]);
  });

  it("relays streamed citation activation to the owning chat surface", async () => {
    const wrapper = mountContent(MESSAGE_STREAM_REFS_CAPTURED, { index: 2 });
    const stream = wrapper.findComponent({ name: "StreamMessage" });
    const activation: ScientificCitationActivation = {
      namespace: "m2",
      indices: [1],
    };

    await stream.vm.$emit("citation-activate", activation);

    expect(wrapper.emitted("citation-activate")).toEqual([[activation]]);
  });

  it("reference-free streaming fixtures invent no namespace", () => {
    for (const message of [MESSAGE_STREAMING, MESSAGE_INTERLEAVED_STREAMING]) {
      const wrapper = mountContent(message, { index: 5 });
      expect(detectBranch(wrapper)).toBe("stream");
      expect(
        wrapper.find('[data-testid="stream-message"]').attributes("data-ns")
      ).toBe("__absent__");
    }
  });

  it("forwards demo case resources to the inline Deep Genome viewer", () => {
    const resources = [
      {
        id: "tree",
        name: "Tree Image",
        kind: "image" as const,
        markdownHref: "./.out/Os01g0177400/Os01g0177400_tree.png",
        displayUrl: "/attachments/Os01g0177400/Os01g0177400_tree.png",
      },
    ];
    const wrapper = mountContent({
      role: "assistant",
      content: "# Deep Genome Analysis of Os01g0177400\n\nBody",
      tool_name: "DeepGenomeAgent",
      doc_list: [{ title: "One" }],
      resources,
    });

    expect(detectBranch(wrapper)).toBe("deep-genome");
    expect(
      wrapper
        .find('[data-testid="deep-genome"]')
        .attributes("data-resource-count")
    ).toBe("1");
    expect(
      wrapper
        .findComponent({ name: "DeepGenomeResultViewer" })
        .props("resources")
    ).toEqual(resources);
  });

  it("keeps the DeepGenome full source out of the Chat preview", () => {
    const deep = mountContent(MESSAGE_DEEP_GENOME, {
      index: 7,
      artifactPreview: {
        title: "Finished",
        kind: "Deep Genome Agent",
        summary: "Deep genome analysis",
        openLabel: "View",
      },
    });
    expect(deep.find(".research-artifact-preview").exists()).toBe(true);
    expect(deep.text()).not.toContain(String(MESSAGE_DEEP_GENOME.content));

    const cited = mountContent(MESSAGE_CITED, { index: 3 });
    expect(
      cited.find('[data-testid="cited-answer"]').attributes("data-ns")
    ).toBe("m3");

    const plain = mountContent(MESSAGE_SHORT_GENERIC, { index: 9 });
    expect(
      plain.find('[data-testid="scientific-markdown"]').attributes("data-ns")
    ).toBe("m9");
  });

  it("emits finish from CitedAnswer and ScientificMarkdownTypewriter paths", async () => {
    const cited = mountContent(MESSAGE_CITED);
    await cited.findComponent({ name: "CitedAnswer" }).vm.$emit("finish");
    expect(cited.emitted("finish")).toBeTruthy();

    const md = mountContent({ ...MESSAGE_SHORT_GENERIC, instantMessage: true });
    await md
      .findComponent({ name: "ScientificMarkdownTypewriter" })
      .vm.$emit("finish");
    expect(md.emitted("finish")).toBeTruthy();
  });
});

describe("ChatMessageContent live streaming citations", () => {
  it("passes doc_list + ns=m${index} to StreamMessage when references are nonempty", () => {
    expect(MESSAGE_STREAM_REFS_CAPTURED.doc_list).toEqual([
      FIXTURE_REFERENCE_DOC,
    ]);
    expect(MESSAGE_STREAM_REFS_CAPTURED.blocks?.length).toBeGreaterThan(0);

    const wrapper = mountContent(MESSAGE_STREAM_REFS_CAPTURED, { index: 2 });
    expect(detectBranch(wrapper)).toBe("stream");
    const stream = wrapper.find('[data-testid="stream-message"]');
    expect(stream.attributes("data-ns")).toBe("m2");
    expect(stream.attributes("data-ref-count")).toBe("1");
    // Still StreamMessage — never a CitedAnswer duplicate body for the same turn.
    expect(wrapper.find('[data-testid="cited-answer"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="deep-genome"]').exists()).toBe(false);
  });

  it("keeps empty namespace before doc_list arrives, then wires ns without remounting", async () => {
    const message: ChatMessage = {
      role: "assistant",
      content: "",
      streaming: true,
      blocks: [block("See [1].")],
      tool_name: "ChatAgent",
    };
    const wrapper = mountContent(message, { index: 5 });
    const stream = wrapper.find('[data-testid="stream-message"]');
    expect(stream.attributes("data-ns")).toBe("__absent__");
    expect(stream.attributes("data-ref-count")).toBe("0");

    // Finalizer reactively assigns phyto.references → doc_list on the same message.
    message.doc_list = [{ title: "Live Paper" }];
    message.streaming = false;
    await wrapper.setProps({ message: { ...message } });

    const after = wrapper.find('[data-testid="stream-message"]');
    expect(after.attributes("data-ns")).toBe("m5");
    expect(after.attributes("data-ref-count")).toBe("1");
    expect(detectBranch(wrapper)).toBe("stream");
  });

  it("gives two cited streams disjoint page namespaces", () => {
    const msg = (text: string): ChatMessage => ({
      role: "assistant",
      content: "",
      blocks: [block(text)],
      doc_list: [{ title: "Doc" }],
      tool_name: "ChatAgent",
    });
    const a = mountContent(msg("A [1]"), { index: 0 });
    const b = mountContent(msg("B [1]"), { index: 1 });
    expect(a.find('[data-testid="stream-message"]').attributes("data-ns")).toBe(
      "m0"
    );
    expect(b.find('[data-testid="stream-message"]').attributes("data-ns")).toBe(
      "m1"
    );
  });

  /**
   * Live-session limitation: the Go accumulator does not persist a dedicated
   * streaming-reference field. After history reload, blocks-bearing messages
   * without doc_list have no safe citation targets — do not invent rows here.
   */
  it("documents history-refresh fixtures as references-unavailable", () => {
    // MESSAGE_STREAMING / interleaved fixtures mimic a reloaded stream without
    // persisted phyto.references — empty ns, no reference rows.
    for (const message of [MESSAGE_STREAMING, MESSAGE_INTERLEAVED_STREAMING]) {
      expect(message.doc_list).toBeUndefined();
      const wrapper = mountContent(message, { index: 3 });
      expect(detectBranch(wrapper)).toBe("stream");
      expect(
        wrapper.find('[data-testid="stream-message"]').attributes("data-ns")
      ).toBe("__absent__");
      expect(
        wrapper
          .find('[data-testid="stream-message"]')
          .attributes("data-ref-count")
      ).toBe("0");
    }
  });
});

describe("ChatMessageContent integration in chat index", () => {
  it("is mounted from ChatView.vue and ChatView no longer inlines StreamMessage/CitedAnswer branches", () => {
    expect(CHAT_SOURCE).toContain("<ChatMessageContent");
    expect(CHAT_SOURCE).toMatch(
      /import ChatMessageContent from ["']\.\/components\/ChatMessageContent\.vue["']/
    );
    // Content renderers live in ChatMessageContent; index keeps its log surface only.
    expect(CHAT_SOURCE).not.toMatch(
      /<StreamMessage[\s\S]*:blocks="message\.blocks/
    );
    expect(CHAT_SOURCE).not.toMatch(/<CitedAnswer[\s\S]*:ns="'m' \+ index"/);
    expect(CHAT_SOURCE).not.toMatch(
      /<DeepGenomeResultViewer[\s\S]*:ns="'m' \+ index"/
    );
  });
});

describe("ChatMessageContent overflow and agent image presentation", () => {
  const CONTENT_SOURCE = readFileSync(
    resolve(
      __dirname,
      "../../src/views/chat/components/ChatMessageContent.vue"
    ),
    "utf8"
  );
  const contentStyles = [
    ...CONTENT_SOURCE.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/g),
  ]
    .map((m) => m[1])
    .join("\n");

  it("preserves user whitespace without adding gaps to assistant Markdown", () => {
    expect(contentStyles).toMatch(
      /\.phy-bubble-user\s*\{[^}]*white-space:\s*pre-wrap/
    );
    expect(contentStyles).toMatch(
      /\.phy-bubble-assistant\s*\{[^}]*white-space:\s*normal/
    );
  });

  it("owns internal overflow so wide table/code/image children stay in transcript", () => {
    expect(contentStyles).toMatch(/min-width:\s*0/);
    expect(contentStyles).toMatch(/overflow-x:\s*auto/);
    // Table branch and bubble body both need an overflow owner.
    expect(contentStyles).toMatch(/\.table-response|\.message-text/);
  });

  it("frames Data Agent tables with a distinct header row", () => {
    const wrapper = mountContent(MESSAGE_TABLE);

    expect(wrapper.find(".table-response .phy-table-frame").exists()).toBe(
      true
    );
    expect(CONTENT_SOURCE).toContain("humanizeTableHeaderLabel");
    expect(CONTENT_SOURCE).toContain("chat-table-header-cell");
    expect(CONTENT_SOURCE).toContain('max-height="min(24rem, 55vh)"');
    expect(contentStyles).toContain("--el-table-header-bg-color");
    expect(contentStyles).toContain("font-weight: 650");
    expect(contentStyles).toContain(
      "box-shadow: inset 0 -1px 0 var(--phy-color-border-control)"
    );
  });

  it("captions Data Agent tables from title or row count", () => {
    const titled = mountContent({
      ...MESSAGE_TABLE,
      tableCaption: "Proteins interacting with Os04g0269100",
    });
    expect(titled.get("figcaption").text()).toBe(
      "Proteins interacting with Os04g0269100"
    );

    const counted = mountContent({ ...MESSAGE_TABLE, tableCaption: "" });
    expect(counted.get("figcaption").text()).toBe("2 rows");
  });

  it("uses locale-reactive result image alt with one-based index", () => {
    expect(CONTENT_SOURCE).toMatch(
      /\$t\(\s*["']chat\.resultImageAlt["']\s*,\s*\{\s*index:\s*imgIndex\s*\+\s*1\s*\}\s*\)/
    );
    expect(CONTENT_SOURCE).not.toMatch(/['"]Result ['"]\s*\+\s*\(imgIndex/);
  });

  it("renders GeneNetwork/DigitalDesign alt from the locale key at mount", () => {
    const gn = mountContent(
      {
        role: "assistant",
        content: "",
        tool_name: "GeneNetworkAgent",
        id: "gn-alt",
      },
      {
        geneNetworkImages: {
          "gn-alt": ["data:image/svg+xml,%3Csvg/%3E"],
        },
      }
    );
    const img = gn.find("img.result-image");
    expect(img.exists()).toBe(true);
    // Mock $t returns the key; production interpolates {index}.
    expect(img.attributes("alt")).toBe("chat.resultImageAlt");

    const dd = mountContent(
      {
        role: "assistant",
        content: "",
        tool_name: "DigitalDesignAgent",
        id: "dd-alt",
      },
      {
        digitalDesignImages: {
          "dd-alt": ["data:image/svg+xml,%3Csvg/%3E"],
        },
      }
    );
    expect(dd.find("img.result-image").attributes("alt")).toBe(
      "chat.resultImageAlt"
    );
  });

  it("styles image/loading/no-image with semantic tokens and contained overflow", () => {
    expect(contentStyles).toMatch(/var\(--phy-color-text-muted\)/);
    expect(contentStyles).toMatch(
      /var\(--phy-shadow-soft\)|var\(--phy-radius-sm\)/
    );
    expect(contentStyles).not.toMatch(/#909399/);
    expect(contentStyles).not.toMatch(
      /box-shadow:\s*0\s+2px\s+8px\s+rgba\(0,\s*0,\s*0,\s*0\.1\)/
    );
    // Gene image chrome left ChatView.vue — styles live on Content now.
    expect(CHAT_SOURCE).not.toMatch(/\.gene-network-images\s*\{[\s\S]*#909399/);
  });

  it("does not change GeneNetwork image map keys or loading gates", () => {
    expect(CONTENT_SOURCE).toMatch(
      /geneNetworkImagesLoading\[message\.id \|\| ['"]['"]\]/
    );
    expect(CONTENT_SOURCE).toMatch(
      /geneNetworkImages\[message\.id \|\| ['"]['"]\]/
    );
    expect(CONTENT_SOURCE).toMatch(
      /digitalDesignImagesLoading\[message\.id \|\| ['"]['"]\]/
    );
    expect(CONTENT_SOURCE).toMatch(
      /digitalDesignImages\[message\.id \|\| ['"]['"]\]/
    );
  });

  it("forwards claim_evidence to StreamMessage, CitedAnswer, and DeepGenome embedded view", () => {
    const claimEvidence = [
      {
        claim_id: "c1",
        text: "OsDREB1A improves cold tolerance.",
        doc_id: "doc-1",
        locator: "Section 2",
        relation: "supports" as const,
        ref_index: 1,
      },
    ];

    const stream = mountContent(
      {
        ...MESSAGE_STREAM_REFS_CAPTURED,
        claim_evidence: claimEvidence,
      },
      { index: 2 }
    );
    expect(
      stream
        .find('[data-testid="stream-message"]')
        .attributes("data-claim-count")
    ).toBe("1");

    const cited = mountContent(
      {
        ...MESSAGE_CITED,
        claim_evidence: claimEvidence,
      },
      { index: 3 }
    );
    expect(
      cited.find('[data-testid="cited-answer"]').attributes("data-claim-count")
    ).toBe("1");

    const claimOnly = mountContent(
      {
        role: "assistant",
        content: "Claim-only body",
        tool_name: "KnowledgeAgent",
        claim_evidence: claimEvidence,
      },
      { index: 4 }
    );
    expect(
      claimOnly
        .find('[data-testid="cited-answer"]')
        .attributes("data-claim-count")
    ).toBe("1");

    const deepGenome = mountContent(
      {
        role: "assistant",
        content: "# Deep Genome Analysis",
        tool_name: "DeepGenomeAgent",
        doc_list: [{ title: "Doc 1" }],
        claim_evidence: claimEvidence,
      },
      { index: 5, artifactPreview: null }
    );
    expect(deepGenome.find('[data-testid="deep-genome"]').exists()).toBe(true);
    expect(
      deepGenome.find('[data-testid="claim-evidence-panel"]').exists()
    ).toBe(true);
  });

  it("focuses the DeepGenome reference row when clicking a claim reference trigger", async () => {
    const claimEvidence = [
      {
        claim_id: "c1",
        text: "OsDREB1A improves cold tolerance.",
        doc_id: "doc-1",
        locator: "Section 2",
        relation: "supports" as const,
        ref_index: 1,
      },
    ];
    const wrapper = mountWithApp(ChatMessageContent, {
      props: {
        message: {
          role: "assistant",
          content: "# Deep Genome Analysis",
          tool_name: "DeepGenomeAgent",
          doc_list: [{ title: "Doc 1" }],
          claim_evidence: claimEvidence,
        },
        index: 5,
        isLastMessage: true,
        artifactPreview: null,
        geneNetworkImages: EMPTY_IMAGES,
        geneNetworkImagesLoading: EMPTY_LOADING,
        digitalDesignImages: EMPTY_IMAGES,
        digitalDesignImagesLoading: EMPTY_LOADING,
      },
      attachTo: document.body,
      global: {
        stubs: {
          DeepGenomeResultViewer: {
            name: "DeepGenomeResultViewer",
            props: ["ns", "references"],
            template:
              '<div data-testid="deep-genome"><div :id="ns + \'-ref-1\'" tabindex="-1">Ref 1</div></div>',
          },
        },
      },
    });
    try {
      const refRow = wrapper.get("#m5-ref-1");
      const scrollIntoView = vi.fn();
      Object.defineProperty(refRow.element, "scrollIntoView", {
        configurable: true,
        value: scrollIntoView,
      });

      await wrapper
        .get('[data-testid="claim-evidence-trigger"]')
        .trigger("click");
      expect(refRow.classes()).toContain("is-citation-target");
      expect(scrollIntoView).toHaveBeenCalledWith({ block: "nearest" });
      expect(document.activeElement).toBe(refRow.element);
    } finally {
      wrapper.unmount();
    }
  });

  it("propagates accountScope, chatId, claimEvidenceEnvelope, and C3 actions through CitedAnswer and StreamMessage", async () => {
    const answerSha = "a".repeat(64);
    const contentSha = "b".repeat(64);
    const refV2 = {
      kind: "artifact" as const,
      id: "art-cmc-1",
      artifact_type: "claim_evidence" as const,
      schema_version: 2 as const,
      answer_identity: {
        kind: "v2" as const,
        execution_id: "exec-cmc",
        message_id: "msg-cmc",
        output_revision: 1,
        answer_sha256: answerSha,
      },
      verification_id: "ver-cmc",
      view_id: "view-cmc",
      claim_count: 1,
      row_count: 0,
      size_bytes: 128,
      content_sha256: contentSha,
    };
    const envelope = {
      schema_version: 2 as const,
      delivery_state: "reference" as const,
      claim_evidence_ref: refV2,
    };
    const binding = {
      expected_answer_sha256: answerSha,
      expected_verification_id: "ver-cmc",
      expected_draft_revision: 2,
      verification_gap: "incomplete",
      approval_scope: "text_only" as const,
    };
    const supplementReq = {
      request_kind: "initial" as const,
      mode: "selected" as const,
      targets: { section_ids: [], quotes: [], claim_ids: ["claim-1"] },
      supplement: true,
      recheck_of: null,
    };
    const recheckReq = {
      request_kind: "recheck" as const,
      recheck_of: "ver-cmc",
    };

    const panelStub = {
      name: "ClaimEvidencePanel",
      props: ["accountScope", "chatId", "claimEvidenceEnvelope"],
      emits: ["approve-draft", "request-supplement", "request-recheck"],
      template:
        '<div data-testid="stub-panel" :data-account="accountScope" :data-chat="chatId" :data-envelope="claimEvidenceEnvelope?.delivery_state ?? \'\'"><button data-testid="emit-approve" @click="$emit(\'approve-draft\', $attrs.binding)" /><button data-testid="emit-supp" @click="$emit(\'request-supplement\', $attrs.supp)" /><button data-testid="emit-recheck" @click="$emit(\'request-recheck\', $attrs.recheck)" /></div>',
    };

    const citedStub = {
      name: "CitedAnswer",
      props: [
        "accountScope",
        "chatId",
        "claimEvidenceEnvelope",
        "claimEvidenceV2",
      ],
      emits: ["approve-draft", "request-supplement", "request-recheck"],
      template:
        '<div data-testid="stub-cited" :data-account="accountScope" :data-chat="chatId" :data-envelope="claimEvidenceEnvelope?.delivery_state ?? \'\'" />',
    };

    const citedWrapper = mountWithApp(ChatMessageContent, {
      props: {
        message: {
          role: "assistant",
          content: "Answer text",
          claim_evidence_envelope: envelope,
        },
        index: 1,
        isLastMessage: true,
        accountScope: "acct-alice",
        chatId: "dlg-cmc",
        geneNetworkImages: EMPTY_IMAGES,
        geneNetworkImagesLoading: EMPTY_LOADING,
        digitalDesignImages: EMPTY_IMAGES,
        digitalDesignImagesLoading: EMPTY_LOADING,
      },
      global: {
        stubs: {
          CitedAnswer: citedStub,
          ClaimEvidencePanel: panelStub,
        },
      },
    });
    try {
      const cited = citedWrapper.get('[data-testid="stub-cited"]');
      expect(cited.attributes("data-account")).toBe("acct-alice");
      expect(cited.attributes("data-chat")).toBe("dlg-cmc");
      expect(cited.attributes("data-envelope")).toBe("reference");
      const citedComp = citedWrapper.findComponent(citedStub);
      citedComp.vm.$emit("approve-draft", binding);
      citedComp.vm.$emit("request-supplement", supplementReq);
      citedComp.vm.$emit("request-recheck", recheckReq);
      expect(citedWrapper.emitted("approve-draft")).toEqual([[binding]]);
      expect(citedWrapper.emitted("request-supplement")).toEqual([
        [supplementReq],
      ]);
      expect(citedWrapper.emitted("request-recheck")).toEqual([[recheckReq]]);
    } finally {
      citedWrapper.unmount();
    }

    const streamStub = {
      name: "StreamMessage",
      props: ["accountScope", "chatId", "claimEvidenceEnvelope"],
      emits: ["approve-draft", "request-supplement", "request-recheck"],
      template:
        '<div data-testid="stub-stream" :data-account="accountScope" :data-chat="chatId" :data-envelope="claimEvidenceEnvelope?.delivery_state ?? \'\'" />',
    };
    const streamWrapper = mountWithApp(ChatMessageContent, {
      props: {
        message: {
          role: "assistant",
          content: "",
          streaming: true,
          blocks: [{ type: "markdown", text: "hi" }],
          claim_evidence_envelope: envelope,
        },
        index: 2,
        isLastMessage: true,
        accountScope: "acct-bob",
        chatId: "dlg-stream",
        geneNetworkImages: EMPTY_IMAGES,
        geneNetworkImagesLoading: EMPTY_LOADING,
        digitalDesignImages: EMPTY_IMAGES,
        digitalDesignImagesLoading: EMPTY_LOADING,
      },
      global: {
        stubs: {
          StreamMessage: streamStub,
        },
      },
    });
    try {
      const stream = streamWrapper.get('[data-testid="stub-stream"]');
      expect(stream.attributes("data-account")).toBe("acct-bob");
      expect(stream.attributes("data-chat")).toBe("dlg-stream");
      expect(stream.attributes("data-envelope")).toBe("reference");
      const streamComp = streamWrapper.findComponent(streamStub);
      streamComp.vm.$emit("approve-draft", binding);
      streamComp.vm.$emit("request-supplement", supplementReq);
      streamComp.vm.$emit("request-recheck", recheckReq);
      expect(streamWrapper.emitted("approve-draft")).toEqual([[binding]]);
      expect(streamWrapper.emitted("request-supplement")).toEqual([
        [supplementReq],
      ]);
      expect(streamWrapper.emitted("request-recheck")).toEqual([[recheckReq]]);
    } finally {
      streamWrapper.unmount();
    }
  });
});
