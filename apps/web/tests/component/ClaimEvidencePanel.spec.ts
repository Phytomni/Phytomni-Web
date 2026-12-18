import { describe, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { mountWithApp } from "../helpers/test-app-context";
import ClaimEvidencePanel from "@/components/ClaimEvidencePanel.vue";
import type { ClaimEvidenceItem } from "@/utils/citation-presentation";

const PANEL_SOURCE = readFileSync(
  resolve(__dirname, "../../src/components/ClaimEvidencePanel.vue"),
  "utf8"
);

const mountPanel = (props: Record<string, unknown>) =>
  mountWithApp(ClaimEvidencePanel, {
    props: { ns: "m0", ...props },
    attachTo: document.body,
  });

describe("ClaimEvidencePanel", () => {
  it("renders nothing when claimEvidence is absent or empty", () => {
    const empty = mountPanel({ claimEvidence: [] });
    expect(empty.find('[data-testid="claim-evidence-panel"]').exists()).toBe(
      false
    );
    empty.unmount();

    const absent = mountPanel({});
    expect(absent.find('[data-testid="claim-evidence-panel"]').exists()).toBe(
      false
    );
    absent.unmount();
  });

  it("renders all relation tones, doc version, locator, unlocated notice, and plain-text excerpts", () => {
    const items: ClaimEvidenceItem[] = [
      {
        claim_id: "c1",
        text: "DREB1A improves drought tolerance.",
        doc_id: "doc-rice-1",
        version: "v2",
        locator: "Section 2.1",
        relation: "supports",
        evidence_excerpt: "Excerpt with <img src=x onerror=alert(1)> literal",
        ref_index: 1,
      },
      {
        claim_id: "c2",
        text: "Yield decreases in field trial B.",
        doc_id: "doc-rice-2",
        locator: "Table 3",
        relation: "conflicts",
      },
      {
        claim_id: "c3",
        text: "Related pathway note.",
        doc_id: "doc-rice-3",
        locator: "Figure 1",
        relation: "related",
      },
      {
        claim_id: "c4",
        text: "Unlocated claim.",
        doc_id: "unknown",
        locator: "",
        relation: "unlocated",
      },
    ];

    const wrapper = mountPanel({
      claimEvidence: items,
      referencesCount: 2,
    });
    try {
      const relations = wrapper.findAll(
        '[data-testid="claim-evidence-relation"]'
      );
      expect(relations.map((node) => node.text())).toEqual([
        "Supports",
        "Conflicts",
        "Related",
        "Unlocated",
      ]);
      expect(relations.map((node) => node.classes())).toEqual([
        ["claim-evidence-relation", "is-supports"],
        ["claim-evidence-relation", "is-conflicts"],
        ["claim-evidence-relation", "is-related"],
        ["claim-evidence-relation", "is-unlocated"],
      ]);

      expect(wrapper.text()).toContain("doc-rice-1");
      expect(wrapper.text()).toContain("(v2)");
      expect(wrapper.text()).toContain("Section 2.1");
      expect(wrapper.get('[data-testid="claim-evidence-excerpt"]').text()).toBe(
        "Excerpt with <img src=x onerror=alert(1)> literal"
      );
      expect(wrapper.find("img").exists()).toBe(false);
      expect(
        wrapper.get('[data-testid="claim-evidence-unlocated"]').text()
      ).toBe("No exact document locator available.");
      expect(
        wrapper.get('[data-testid="claim-evidence-ref-jump"]').text()
      ).toBe("Reference [1]");
    } finally {
      wrapper.unmount();
    }
  });

  it("never leaks raw excerpt when excerpt_redacted is true", () => {
    const wrapper = mountPanel({
      claimEvidence: [
        {
          claim_id: "c-secret",
          text: "Restricted document assertion.",
          doc_id: "doc-restricted",
          locator: "Section 4",
          relation: "supports",
          excerpt_redacted: true,
          evidence_excerpt: "CONFIDENTIAL_RAW_EXCERPT_MUST_NOT_RENDER",
        },
      ],
    });
    try {
      expect(
        wrapper.find('[data-testid="claim-evidence-excerpt"]').exists()
      ).toBe(false);
      expect(
        wrapper.get('[data-testid="claim-evidence-redacted"]').text()
      ).toBe("Source excerpt hidden due to document permissions.");
      expect(wrapper.html()).not.toContain(
        "CONFIDENTIAL_RAW_EXCERPT_MUST_NOT_RENDER"
      );
    } finally {
      wrapper.unmount();
    }
  });

  it("gives distinct anchors and independent highlight state to two claims with different locators on the same doc_id", async () => {
    const wrapper = mountPanel({
      ns: "m4",
      referencesCount: 1,
      claimEvidence: [
        {
          claim_id: "c1",
          text: "First locator claim",
          doc_id: "doc-shared",
          locator: "Section 1.1",
          relation: "supports",
          ref_index: 1,
        },
        {
          claim_id: "c1",
          text: "Second locator claim",
          doc_id: "doc-shared",
          locator: "Section 3.4",
          relation: "conflicts",
          ref_index: 1,
        },
      ],
    });
    try {
      const triggers = wrapper.findAll(
        '[data-testid="claim-evidence-trigger"]'
      );
      const fragments = wrapper.findAll(
        '[data-testid="claim-evidence-fragment"]'
      );
      expect(fragments.map((f) => f.attributes("id"))).toEqual([
        "evidence-m4-0-c1",
        "evidence-m4-1-c1",
      ]);

      const scrollA = vi.fn();
      const scrollB = vi.fn();
      Object.defineProperty(fragments[0].element, "scrollIntoView", {
        configurable: true,
        value: scrollA,
      });
      Object.defineProperty(fragments[1].element, "scrollIntoView", {
        configurable: true,
        value: scrollB,
      });

      await triggers[0].trigger("click");
      expect(fragments[0].classes()).toContain("is-evidence-target");
      expect(fragments[1].classes()).not.toContain("is-evidence-target");
      expect(fragments[0].attributes("aria-current")).toBe("true");
      expect(fragments[1].attributes("aria-current")).toBeUndefined();
      expect(scrollA).toHaveBeenCalledWith({ block: "nearest" });
      expect(wrapper.emitted("focus-reference")).toEqual([[1]]);

      await triggers[1].trigger("click");
      expect(fragments[0].classes()).not.toContain("is-evidence-target");
      expect(fragments[1].classes()).toContain("is-evidence-target");
      expect(scrollB).toHaveBeenCalledWith({ block: "nearest" });
      expect(wrapper.emitted("focus-reference")).toEqual([[1], [1]]);
    } finally {
      wrapper.unmount();
    }
  });

  it("uses semantic tokens only without raw hex literals, v-html, or outline suppression", () => {
    expect(PANEL_SOURCE).not.toMatch(/#[0-9a-f]{3,8}/i);
    expect(PANEL_SOURCE).not.toMatch(/v-html\s*=/);
    expect(PANEL_SOURCE).not.toMatch(/transition\s*:\s*all/i);
    expect(PANEL_SOURCE).not.toMatch(/outline\s*:\s*(?:none|0|unset)/i);
  });
});
