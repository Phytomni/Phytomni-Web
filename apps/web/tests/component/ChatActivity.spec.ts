import { describe, it, expect } from "vitest";
import { mountWithApp } from "../helpers/test-app-context";
import { nextTick, reactive } from "vue";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import ChatActivity from "@/views/chat/components/ChatActivity.vue";
import ScientificMarkdown from "@/components/ScientificMarkdown.vue";
import type { ContentBlock } from "@/views/chat/types";
import type { AgentTaskLifecycle } from "@/api/types";
import { activityDisclosureStateKey } from "@/views/chat/streaming/presentation";

import type { ActivityStatusTone } from "@/views/chat/executionActivityPresentation";

const ACTIVITY_SOURCE = readFileSync(
  resolve(__dirname, "../../src/views/chat/components/ChatActivity.vue"),
  "utf8"
);

type ChatActivityProps = {
  blocks?: ContentBlock[];
  stateKey?: string | null;
  expanded?: boolean;
  streaming?: boolean;
  ns?: string;
  referenceCount?: number;
  label?: string;
  hideCount?: boolean;
  lifecycle?: AgentTaskLifecycle;
  statusLabel?: string;
  statusTone?: ActivityStatusTone;
};

function mountActivity(props: ChatActivityProps) {
  return mountWithApp(ChatActivity, {
    props,
  });
}

describe("ChatActivity", () => {
  const blocks: ContentBlock[] = [
    { type: "tool", authority: "web", toolName: "knowledge_search" },
    { type: "step", authority: "web", label: "retrieving" },
    { type: "reasoning", authority: "web", text: "thinking…" },
  ];

  const stateKey = activityDisclosureStateKey("req-1", 0);
  const regionId = "chat-activity-stream%3Areq-1%3Aactivity-0";

  it("defaults closed with summary/count/status and controlled region id", () => {
    const w = mountActivity({
      blocks,
      stateKey,
      expanded: false,
      streaming: true,
    });
    const btn = w.find("button");
    expect(btn.exists()).toBe(true);
    expect(btn.attributes("aria-expanded")).toBe("false");
    expect(btn.attributes("aria-controls")).toBe(regionId);
    expect(w.text()).toContain("Activity");
    expect(w.text()).toContain("3");
    expect(w.text()).toContain("In progress");
    expect(w.find(".chat-activity__status").classes()).toContain("is-running");
    expect(w.find(".chat-activity__chevron").attributes("aria-hidden")).toBe(
      "true"
    );
    expect(w.find(".chat-activity__chevron").classes()).not.toContain(
      "is-expanded"
    );
    expect(w.find(`#${CSS.escape(regionId)}`).exists()).toBe(false);
    expect(w.find(".tool-block").exists()).toBe(false);
  });

  it("opens and closes via the disclosure button and emits update:expanded", async () => {
    const w = mountActivity({
      blocks,
      stateKey,
      expanded: false,
      streaming: false,
    });
    await w.find("button").trigger("click");
    expect(w.emitted("update:expanded")?.[0]).toEqual([true]);

    await w.setProps({ expanded: true });
    await nextTick();
    const region = w.find(`#${CSS.escape(regionId)}`);
    expect(region.exists()).toBe(true);
    expect(w.find("button").attributes("aria-expanded")).toBe("true");
    expect(w.find(".tool-block").exists()).toBe(true);
    expect(w.text()).toContain("Done");
    expect(w.find(".chat-activity__status").classes()).toContain("is-done");
    expect(w.find(".chat-activity__chevron").classes()).toContain(
      "is-expanded"
    );

    await w.find("button").trigger("click");
    expect(w.emitted("update:expanded")?.[1]).toEqual([false]);
  });

  it("restores expanded state when parent reopens the same controlled key (A→B→A)", async () => {
    const map = reactive<Record<string, boolean>>({ [stateKey]: true });
    const w = mountActivity({
      blocks,
      stateKey,
      expanded: map[stateKey] === true,
      streaming: false,
    });
    expect(w.find(".tool-block").exists()).toBe(true);

    await w.setProps({
      stateKey: activityDisclosureStateKey("other", 0),
      expanded: false,
    });
    expect(w.find(".tool-block").exists()).toBe(false);

    await w.setProps({ stateKey, expanded: map[stateKey] === true });
    expect(w.find(".tool-block").exists()).toBe(true);
  });

  it("missing state key renders safe content expanded with no disclosure control", () => {
    const w = mountActivity({
      blocks,
      stateKey: null,
      expanded: false,
      streaming: false,
    });
    expect(w.find("button").exists()).toBe(false);
    expect(w.findAll("[aria-expanded]")).toHaveLength(0);
    expect(w.find(".tool-block").exists()).toBe(true);
    expect(w.find(".step-block").exists()).toBe(true);
    expect(w.find(".reasoning-body").exists()).toBe(true);
  });

  it("passes withinActivity to reasoning and exposes exactly one disclosure control", async () => {
    const w = mountActivity({
      blocks,
      stateKey,
      expanded: true,
      streaming: false,
    });
    expect(w.findAll("button[aria-expanded]")).toHaveLength(1);
    expect(w.findAll("[aria-expanded]")).toHaveLength(1);
    expect(w.find("details").exists()).toBe(false);
    expect(w.find(".reasoning-toggle").exists()).toBe(false);
    expect(w.find(".reasoning-body").exists()).toBe(true);
    expect(w.findComponent(ScientificMarkdown).exists()).toBe(true);
  });

  it("keeps Markdown props off tool and step renderer fallthrough attributes", () => {
    const w = mountActivity({
      blocks,
      stateKey: null,
      streaming: true,
      referenceCount: 3,
    });
    for (const selector of [".tool-block", ".step-block"]) {
      const node = w.get(selector);
      expect(node.attributes("reference-count")).toBeUndefined();
      expect(node.attributes("streaming")).toBeUndefined();
    }
  });

  it("supports label override, hideCount, and default slot body content", async () => {
    const w = mountWithApp(ChatActivity, {
      props: {
        blocks: [],
        stateKey: "log:42",
        expanded: true,
        label: "Execution log",
        hideCount: true,
      },
      slots: { default: '<div data-testid="slot-body">analyst body</div>' },
    });
    expect(w.text()).toContain("Execution log");
    expect(w.text()).not.toMatch(/\b0\b/);
    expect(w.find("[data-testid='slot-body']").text()).toBe("analyst body");
  });

  const lifecycle = (
    phase: AgentTaskLifecycle["phase"]
  ): AgentTaskLifecycle => ({
    id: 9,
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

  it("prefers a public lifecycle phase and announces it without hiding slot content", () => {
    for (const [phase, label] of [
      ["PREPARING", "Preparing"],
      ["RUNNING", "Running"],
      ["SUCCEEDED", "Succeeded"],
      ["FAILED", "Failed"],
      ["CANCELLED", "Cancelled"],
    ] as const) {
      const w = mountWithApp(ChatActivity, {
        props: { stateKey, expanded: true, lifecycle: lifecycle(phase) },
        slots: { default: '<div data-testid="slot-body">safe content</div>' },
      });
      expect(w.text()).toContain(label);
      expect(w.get(".chat-activity__status").attributes("aria-live")).toBe(
        "polite"
      );
      expect(w.get("[data-testid='slot-body']").text()).toBe("safe content");
    }
  });

  it("lets a terminal lifecycle override a stale streaming hint", () => {
    const lifecycle: AgentTaskLifecycle = {
      id: 10,
      phase: "SUCCEEDED",
      terminal: true,
      child_task_count: 0,
      child_work_accepted: false,
      report_revision: 1,
      artifact_summary: {
        image_count: 0,
        output_directory_count: 0,
        has_report: true,
      },
      reconciliation: "FRESH",
      tracking_degraded: false,
      error_code: null,
    };
    const wrapper = mountActivity({
      stateKey,
      expanded: true,
      streaming: true,
      lifecycle,
    });

    expect(wrapper.get(".chat-activity__status").text()).toBe("Succeeded");
    expect(wrapper.get(".chat-activity__status").classes()).toContain(
      "is-done"
    );
    expect(wrapper.get(".chat-activity__status").classes()).not.toContain(
      "is-running"
    );
  });

  it.each([
    ["SUCCEEDED", "Succeeded", "is-done"],
    ["FAILED", "Failed", "is-failed"],
    ["TIMED_OUT", "Timed out", "is-failed"],
    ["CANCELLED", "Cancelled", "is-cancelled"],
  ] as const)(
    "lets %s override a stale streaming hint with semantic tone %s",
    async (phase, label, toneClass) => {
      const wrapper = mountActivity({
        stateKey,
        streaming: true,
        lifecycle: lifecycle("FINALIZING"),
      });
      const status = wrapper.get(".chat-activity__status");
      expect(status.classes()).toContain("is-running");

      await wrapper.setProps({ lifecycle: lifecycle(phase) });
      expect(status.text()).toBe(label);
      expect(status.classes()).toContain(toneClass);
      expect(status.classes()).not.toContain("is-running");
      if (toneClass !== "is-done") {
        expect(status.classes()).not.toContain("is-done");
      }
    }
  );

  it("renders explicit statusLabel and semantic statusTone classes over binary streaming fallback", () => {
    for (const [statusLabel, statusTone, expectedClass] of [
      ["Waiting for input", "waiting", "is-waiting"],
      ["Updates paused", "warning", "is-warning"],
      ["Execution failed", "failed", "is-failed"],
      ["Execution cancelled", "cancelled", "is-cancelled"],
      ["Execution completed", "done", "is-done"],
    ] as const) {
      const wrapper = mountActivity({
        blocks,
        stateKey,
        streaming: false,
        statusLabel,
        statusTone,
      });
      const status = wrapper.get(".chat-activity__status");
      expect(status.text()).toBe(statusLabel);
      expect(status.classes()).toContain(expectedClass);
      if (expectedClass !== "is-done") {
        expect(status.classes()).not.toContain("is-done");
      }
    }
  });

  it("uses semantic tokens for a compact timeline instead of nested cards", () => {
    const styles = ACTIVITY_SOURCE.slice(ACTIVITY_SOURCE.indexOf("<style"));
    expect(styles).toContain("max-width: min(100%, 42rem)");
    expect(styles).toContain("var(--phy-color-accent)");
    expect(styles).toContain("var(--phy-color-brand-blue)");
    expect(styles).toContain("var(--el-color-warning)");
    expect(styles).toContain("var(--el-color-danger)");
    expect(styles).toContain("var(--phy-color-text-muted)");
    expect(styles).toContain(":deep(.tool-block)");
    expect(styles).toContain(":deep(.step-block)");
    expect(styles).toContain(":deep(.reasoning-body)");
    expect(styles).toContain(
      ".chat-activity__body--forced :deep(.tool-block)::before"
    );
    expect(styles).not.toMatch(/#[\da-f]{3,8}\b/i);
  });
});
