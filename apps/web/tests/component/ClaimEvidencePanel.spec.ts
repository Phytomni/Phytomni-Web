import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { mountWithApp } from "../helpers/test-app-context";
import ClaimEvidencePanel from "@/components/ClaimEvidencePanel.vue";
import type { ClaimEvidenceItem } from "@/utils/citation-presentation";
import { canonicalizeC3Json, sha256Hex } from "@/utils/claim-evidence-v2";
import {
  clearClaimEvidenceCache,
  getClaimEvidenceCacheSize,
} from "@/views/chat/claimEvidence";

async function settleAsync(): Promise<void> {
  await flushPromises();
  await new Promise((resolveTimer) => setTimeout(resolveTimer, 0));
  await flushPromises();
  await new Promise((resolveTimer) => setTimeout(resolveTimer, 0));
  await flushPromises();
}

const saveAsMock = vi.fn();
vi.mock("file-saver", () => ({
  saveAs: (...args: unknown[]) => saveAsMock(...args),
}));

async function sha256HexForTest(input: string | Uint8Array): Promise<string> {
  return sha256Hex(input);
}

async function sealPageForTest(
  pageWithoutHash: Record<string, unknown>
): Promise<Record<string, unknown>> {
  const page_sha256 = await sha256HexForTest(
    canonicalizeC3Json(pageWithoutHash)
  );
  return { ...pageWithoutHash, page_sha256 };
}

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

  describe("C3 v2 claim-evidence reading, separation, paging, renewal, and E2/D32", () => {
    const answerSha = "a".repeat(64);
    const contentSha = "b".repeat(64);
    const originalFetch = globalThis.fetch;

    beforeEach(() => {
      clearClaimEvidenceCache();
      saveAsMock.mockReset();
    });

    afterEach(() => {
      clearClaimEvidenceCache();
      globalThis.fetch = originalFetch;
    });

    it("keeps original citations separate", async () => {
      const largeSizeBytes = 1_572_864;
      const bundlePayload = JSON.stringify({
        schema_version: 2,
        padding: "x".repeat(largeSizeBytes),
      });
      const bundleBytes = new TextEncoder().encode(bundlePayload);
      const bundleSha = await sha256HexForTest(bundleBytes);
      const ref = {
        kind: "artifact",
        id: "art-c3-large",
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-sep-1",
          message_id: "msg-sep-1",
          output_revision: 1,
          answer_sha256: answerSha,
        },
        verification_id: "ver-sep-1",
        view_id: "view-owner-1",
        claim_count: 2,
        row_count: 4,
        size_bytes: bundleBytes.byteLength,
        content_sha256: bundleSha,
      };
      const invPage = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 2,
        total: 2,
        items: [
          {
            claim_id: "claim-001",
            text: "OsSYN1 boosts stem length under mild drought.",
            qualifiers: ["mild drought"],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: true,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-abstract",
                quote: "OsSYN1 boosts stem length [1].",
                context: "Abstract: OsSYN1 boosts stem length [1].",
                start: 10,
                end: 40,
                section_id: "sec-abstract",
                candidate_locators: [],
                original_citations: [
                  {
                    citation_ref: "[1]",
                    doc_id: "doc-abs-wrong",
                    version: "v1",
                    version_source: "upstream",
                    version_byte_length: null,
                    accessibility: "accessible",
                    inaccessible_reason: null,
                    relation: "related_only",
                  },
                ],
              },
              {
                occurrence_id: "occ-body",
                quote: "OsSYN1 boosts stem length [2].",
                context: "Results: OsSYN1 boosts stem length [2].",
                start: 9,
                end: 39,
                section_id: "sec-results",
                candidate_locators: [],
                original_citations: [
                  {
                    citation_ref: "[2]",
                    doc_id: "doc-body-right",
                    version: "v1",
                    version_source: "upstream",
                    version_byte_length: null,
                    accessibility: "accessible",
                    inaccessible_reason: null,
                    relation: "supports",
                  },
                ],
              },
            ],
          },
          {
            claim_id: "claim-002",
            text: "OsSYN1 database note has no literature material.",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "no_checkable_material",
            has_conflict: false,
            incomplete_reason: "no_literature_material",
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-db",
                quote: "OsSYN1 database note.",
                context: "Note: OsSYN1 database note.",
                start: 6,
                end: 27,
                section_id: "sec-notes",
                candidate_locators: [],
                original_citations: [],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      const detailPage1 = await sealPageForTest({
        schema_version: 2,
        view: "detail",
        claim_id: "claim-001",
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 2,
        total: 4,
        items: [
          {
            claim_id: "claim-001",
            text: "OsSYN1 boosts stem length under mild drought.",
            doc_id: "doc-body-right",
            version: "v1",
            version_source: "upstream",
            version_byte_length: null,
            locator: "section:results#p2",
            relation: "supports",
            snippet: "Body citation directly supports stem length increase.",
            doc_title: "Body Study",
            verification_origin: "auto_suggested",
            associations: [
              {
                occurrence_id: "occ-body",
                source_scope: "original_citation",
              },
            ],
          },
          {
            claim_id: "claim-001",
            text: "OsSYN1 boosts stem length under mild drought.",
            doc_id: "doc-other-contra",
            version: "v1",
            version_source: "upstream",
            version_byte_length: null,
            locator: "section:results#p5",
            relation: "contradicts",
            snippet: "Comparable drought trial reports shorter stems.",
            doc_title: "Contra Study",
            verification_origin: "auto_suggested",
            associations: [
              {
                occurrence_id: "occ-body",
                source_scope: "same_round_other",
              },
            ],
          },
        ],
        next_cursor: "cur-detail-2",
      });
      const detailPage2 = await sealPageForTest({
        schema_version: 2,
        view: "detail",
        claim_id: "claim-001",
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 2,
        limit: 2,
        total: 4,
        items: [
          {
            claim_id: "claim-001",
            text: "OsSYN1 boosts stem length under mild drought.",
            doc_id: "doc-supp-1",
            version: "v2",
            version_source: "upstream",
            version_byte_length: null,
            locator: "section:discussion#p1",
            relation: "supports",
            snippet: "Supplement paper supports stem length rise.",
            doc_title: "Supplement Study",
            verification_origin: "auto_suggested",
            associations: [
              {
                occurrence_id: "occ-abstract",
                source_scope: "supplement",
              },
            ],
          },
          {
            claim_id: "claim-001",
            text: "OsSYN1 boosts stem length under mild drought.",
            doc_id: "doc-unlocated-1",
            version: null,
            version_source: null,
            version_byte_length: null,
            locator: null,
            relation: "supports",
            snippet: "Support without version or locator.",
            doc_title: "Unlocated Study",
            verification_origin: "auto_suggested",
            associations: [
              {
                occurrence_id: "occ-body",
                source_scope: "same_round_other",
              },
            ],
          },
        ],
        next_cursor: null,
      });

      let failDownloadDigest = true;
      const fetchMock = vi.fn(async (input: string | URL) => {
        const url = String(input);
        if (url.includes("view=inventory")) {
          return new Response(JSON.stringify(invPage), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref.content_sha256,
              "X-Claim-Evidence-View-Id": ref.view_id,
            },
          });
        }
        if (url.includes("view=detail") && !url.includes("cursor=")) {
          return new Response(JSON.stringify(detailPage1), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref.content_sha256,
              "X-Claim-Evidence-View-Id": ref.view_id,
            },
          });
        }
        if (url.includes("cursor=cur-detail-2")) {
          return new Response(JSON.stringify(detailPage2), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref.content_sha256,
              "X-Claim-Evidence-View-Id": ref.view_id,
            },
          });
        }
        if (!url.includes("view=")) {
          const outBytes = failDownloadDigest
            ? new TextEncoder().encode(bundlePayload.slice(0, -1) + "!")
            : bundleBytes;
          return new Response(outBytes, {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref.content_sha256,
              "X-Claim-Evidence-View-Id": ref.view_id,
            },
          });
        }
        return new Response("unexpected", { status: 404 });
      });
      globalThis.fetch = fetchMock as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-1",
        evidenceRef: ref,
        verificationStatus: "complete",
        inventoryStatus: "complete",
        draftContext: {
          draftRevision: 3,
          answerSha256: answerSha,
          verificationBinding: null,
          verificationGap: "draft_verification_incomplete",
        },
      });
      try {
        // Lazy summary loaded first; detail NOT requested before click.
        await vi.waitFor(() => {
          expect(fetchMock).toHaveBeenCalledTimes(1);
          expect(
            wrapper
              .find('[data-testid="claim-inventory-item-claim-001"]')
              .exists()
          ).toBe(true);
        });
        expect(String(fetchMock.mock.calls[0][0])).toContain("view=inventory");

        // Original citations denominator MUST stay 1/2 (abstract [1] wrong, body [2] right).
        const originalSection = wrapper.get(
          '[data-testid="claim-original-citations"]'
        );
        expect(originalSection.text()).toContain("1/2");
        expect(originalSection.text()).toContain("[1]");
        expect(originalSection.text()).toContain("doc-abs-wrong");
        expect(originalSection.text()).toContain("[2]");
        expect(originalSection.text()).toContain("doc-body-right");

        // E1 no_checkable_material MUST NOT display unsupported.
        expect(wrapper.text()).toContain("No checkable material");
        expect(wrapper.text()).not.toContain("Unsupported");

        // Click claim-001 lazily fetches page 1 then next page fetches page 2.
        await wrapper
          .get('[data-testid="claim-inventory-item-claim-001"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(fetchMock).toHaveBeenCalledTimes(2);
          expect(
            wrapper.find('[data-testid="claim-detail-load-more"]').exists()
          ).toBe(true);
        });
        await wrapper
          .get('[data-testid="claim-detail-load-more"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(fetchMock).toHaveBeenCalledTimes(3);
          expect(
            wrapper.get('[data-testid="claim-detail-original"]').text()
          ).toContain("doc-body-right");
          expect(
            wrapper.get('[data-testid="claim-supplement"]').text()
          ).toContain("doc-supp-1");
        });

        // Separate categories visible: original, same-round other, supplement, conflict, traceability.
        expect(
          wrapper.get('[data-testid="claim-detail-original"]').text()
        ).toContain("doc-body-right");
        expect(
          wrapper.get('[data-testid="claim-same-round-other"]').text()
        ).toContain("doc-other-contra");
        expect(
          wrapper.get('[data-testid="claim-supplement"]').text()
        ).toContain("doc-supp-1");
        const conflictText = wrapper
          .get('[data-testid="claim-conflicts"]')
          .text();
        expect(conflictText).toContain("doc-body-right");
        expect(conflictText).toContain("doc-other-contra");
        expect(conflictText).toContain("Original citations");
        expect(conflictText).toContain("Same-round other materials");
        expect(conflictText).toContain("Auto-suggested");
        expect(
          wrapper
            .get('[data-testid="claim-incomplete-reason-claim-002"]')
            .text()
        ).toContain("no_literature_material");
        expect(
          wrapper.get('[data-testid="claim-traceability-summary"]').text()
        ).toContain("Traceable");

        // Original denominator still 1/2 even after supplement support loaded!
        expect(originalSection.text()).toContain("1/2");

        // Full >1 MiB download: digest mismatch MUST fail and NEVER call saveAs or announce complete.
        await wrapper
          .get('[data-testid="claim-evidence-download"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(
            wrapper.get('[data-testid="claim-evidence-download-status"]').text()
          ).toContain("Download verification failed");
        });
        expect(saveAsMock).not.toHaveBeenCalled();
        expect(
          wrapper.get('[data-testid="claim-evidence-download-status"]').text()
        ).not.toContain("Download complete");

        // Retry with matching digest succeeds.
        failDownloadDigest = false;
        await wrapper
          .get('[data-testid="claim-evidence-download"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(saveAsMock).toHaveBeenCalledTimes(1);
          expect(
            wrapper.get('[data-testid="claim-evidence-download-status"]').text()
          ).toContain("Download complete");
        });

        // E2 draft approval shows exact draft gap before approval and distinguishes approval from verification.
        const approval = wrapper.get('[data-testid="claim-draft-approval"]');
        expect(approval.text()).toContain("draft_verification_incomplete");
        expect(approval.text()).toContain(
          "does not substitute for verification"
        );
        await wrapper
          .get('[data-testid="claim-draft-approve-btn"]')
          .trigger("click");
        expect(wrapper.emitted("approve-draft")).toEqual([
          [
            {
              expected_answer_sha256: answerSha,
              expected_verification_id: null,
              expected_draft_revision: 3,
              verification_gap: "draft_verification_incomplete",
              approval_scope: "text_only",
            },
          ],
        ]);
      } finally {
        wrapper.unmount();
      }
    });

    it("shows D32 dual state simultaneously when check is complete and original citation is inaccessible", async () => {
      const ref = {
        kind: "artifact",
        id: "art-d32",
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-d32",
          message_id: "msg-d32",
          output_revision: 0,
          answer_sha256: answerSha,
        },
        verification_id: "ver-d32",
        view_id: "view-d32",
        claim_count: 1,
        row_count: 0,
        size_bytes: 512,
        content_sha256: contentSha,
      };
      const invPage = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 10,
        total: 1,
        items: [
          {
            claim_id: "claim-d32",
            text: "Restricted paper claims higher yield [1].",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: false,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-d32",
                quote: "Restricted paper claims higher yield [1].",
                context: "Restricted paper claims higher yield [1].",
                start: 0,
                end: 41,
                section_id: "sec-1",
                candidate_locators: [],
                original_citations: [
                  {
                    citation_ref: "[1]",
                    doc_id: "doc-paywall",
                    version: "v1",
                    version_source: "upstream",
                    version_byte_length: null,
                    accessibility: "inaccessible",
                    inaccessible_reason: "paywall_no_access",
                    relation: null,
                  },
                ],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      globalThis.fetch = vi.fn(
        async () =>
          new Response(JSON.stringify(invPage), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref.content_sha256,
              "X-Claim-Evidence-View-Id": ref.view_id,
            },
          })
      ) as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-d32",
        evidenceRef: ref,
        verificationStatus: "complete",
        inventoryStatus: "complete",
      });
      try {
        await vi.waitFor(() => {
          expect(
            wrapper.get('[data-testid="claim-process-complete"]').text()
          ).toContain("Check process complete");
          expect(
            wrapper.get('[data-testid="claim-original-unverified"]').text()
          ).toContain("Original citation unverified");
          expect(
            wrapper.get('[data-testid="claim-d32-notice"]').text()
          ).toContain("paywall_no_access");
          expect(
            wrapper.get('[data-testid="claim-original-citations"]').text()
          ).toContain("0/1");
        });
      } finally {
        wrapper.unmount();
      }
    });

    it("clears cache and renews view when permission is revoked (403)", async () => {
      const ref1 = {
        kind: "artifact",
        id: "art-rev-1",
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-rev",
          message_id: "msg-rev",
          output_revision: 1,
          answer_sha256: answerSha,
        },
        verification_id: "ver-rev",
        view_id: "view-old",
        claim_count: 1,
        row_count: 1,
        size_bytes: 512,
        content_sha256: contentSha,
      };
      const ref2 = {
        ...ref1,
        id: "art-rev-2",
        view_id: "view-redacted",
        content_sha256: "c".repeat(64),
      };
      const inv1 = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref1.answer_identity,
        verification_id: ref1.verification_id,
        content_sha256: ref1.content_sha256,
        view_id: ref1.view_id,
        offset: 0,
        limit: 10,
        total: 1,
        items: [
          {
            claim_id: "claim-r1",
            text: "Revocable claim text.",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: false,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-r1",
                quote: "Revocable claim text.",
                context: "Revocable claim text.",
                start: 0,
                end: 21,
                section_id: null,
                candidate_locators: [],
                original_citations: [],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      const inv2 = await sealPageForTest({
        ...inv1,
        content_sha256: ref2.content_sha256,
        view_id: ref2.view_id,
      });
      delete (inv2 as Record<string, unknown>).page_sha256;
      const sealedInv2 = await sealPageForTest(inv2);

      let revoked = false;
      const fetchMock = vi.fn(async (input: string | URL) => {
        const url = String(input);
        if (url.includes("view=renew")) {
          return new Response(
            JSON.stringify({
              schema_version: 2,
              verification_id: ref1.verification_id,
              claim_evidence_ref: ref2,
              redacted_material_count: 1,
              missing_material_reasons: ["material_access_revoked"],
            }),
            {
              status: 200,
              headers: {
                "Content-Type": "application/json",
                "X-Claim-Evidence-Sha256": ref2.content_sha256,
                "X-Claim-Evidence-View-Id": ref2.view_id,
              },
            }
          );
        }
        if (url.includes("view=detail") && revoked) {
          return new Response(
            JSON.stringify({ code: 403, message: "forbidden" }),
            { status: 403, headers: { "Content-Type": "application/json" } }
          );
        }
        if (url.includes("art-rev-2") && url.includes("view=inventory")) {
          return new Response(JSON.stringify(sealedInv2), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref2.content_sha256,
              "X-Claim-Evidence-View-Id": ref2.view_id,
            },
          });
        }
        return new Response(JSON.stringify(inv1), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        });
      });
      globalThis.fetch = fetchMock as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-rev",
        evidenceRef: ref1,
        verificationStatus: "complete",
        inventoryStatus: "complete",
      });
      try {
        await vi.waitFor(() => {
          expect(
            wrapper
              .find('[data-testid="claim-inventory-item-claim-r1"]')
              .exists()
          ).toBe(true);
        });
        revoked = true;
        await wrapper
          .get('[data-testid="claim-inventory-item-claim-r1"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(
            wrapper.get('[data-testid="claim-renewal-notice"]').text()
          ).toContain("material_access_revoked");
        });
        expect(
          fetchMock.mock.calls.some((call) =>
            String(call[0]).includes("view=renew")
          )
        ).toBe(true);
      } finally {
        wrapper.unmount();
      }
    });

    it("derives ref-only V2 D32 dual-state, partial inventory notice, unsupported rows, unloaded conflict notice, non-V2 restrictions, and E2 status without static props", async () => {
      const ref = {
        kind: "artifact",
        id: "art-refonly",
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-refonly",
          message_id: "msg-refonly",
          output_revision: 1,
          answer_sha256: answerSha,
        },
        verification_id: "ver-refonly",
        view_id: "view-refonly",
        claim_count: 2,
        row_count: 1,
        size_bytes: 512,
        content_sha256: contentSha,
      };
      const invPageComplete = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 1,
        total: 1,
        items: [
          {
            claim_id: "claim-refonly",
            text: "Restricted claim with conflict [1].",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: true,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-ro",
                quote: "Restricted claim with conflict [1].",
                context: "Restricted claim with conflict [1].",
                start: 0,
                end: 35,
                section_id: "sec-1",
                candidate_locators: [],
                original_citations: [
                  {
                    citation_ref: "[1]",
                    doc_id: "doc-paywall-ro",
                    version: "v1",
                    version_source: "upstream",
                    version_byte_length: null,
                    accessibility: "inaccessible",
                    inaccessible_reason: "paywall_no_access",
                    relation: null,
                  },
                ],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      const invPagePartial = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 1,
        total: 2,
        items: invPageComplete.items,
        next_cursor: "cur-inv-2",
      });
      const detailPage = await sealPageForTest({
        schema_version: 2,
        view: "detail",
        claim_id: "claim-refonly",
        answer_identity: ref.answer_identity,
        verification_id: ref.verification_id,
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 10,
        total: 1,
        items: [
          {
            claim_id: "claim-refonly",
            text: "Restricted claim with conflict [1].",
            doc_id: null,
            version: null,
            version_source: null,
            version_byte_length: null,
            locator: null,
            relation: "unsupported",
            snippet: null,
            doc_title: null,
            verification_origin: "auto_suggested",
            associations: [],
          },
        ],
        next_cursor: null,
      });

      let servePartial = false;
      globalThis.fetch = vi.fn(async (input: string | URL) => {
        const url = String(input);
        const body = url.includes("view=detail")
          ? detailPage
          : servePartial
            ? invPagePartial
            : invPageComplete;
        return new Response(JSON.stringify(body), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref.content_sha256,
            "X-Claim-Evidence-View-Id": ref.view_id,
          },
        });
      }) as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-ro",
        evidenceRef: ref,
      });
      try {
        await vi.waitFor(() => {
          expect(
            wrapper.get('[data-testid="claim-process-complete"]').text()
          ).toContain("Check process complete");
          expect(
            wrapper.get('[data-testid="claim-original-unverified"]').text()
          ).toContain("Original citation unverified");
          expect(
            wrapper.get('[data-testid="claim-d32-notice"]').text()
          ).toContain("paywall_no_access");
        });

        await wrapper
          .get('[data-testid="claim-inventory-item-claim-refonly"]')
          .trigger("click");
        await vi.waitFor(() => {
          expect(
            wrapper.get('[data-testid="claim-unsupported"]').text()
          ).toContain("Unsupported");
          expect(
            wrapper.get('[data-testid="claim-conflict-unloaded"]').exists()
          ).toBe(true);
        });
      } finally {
        wrapper.unmount();
      }

      clearClaimEvidenceCache();
      servePartial = true;
      const partialWrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-ro-partial",
        evidenceRef: ref,
        draftContext: {
          draftRevision: 2,
          answerSha256: answerSha,
          verificationBinding: {
            schema_version: 2,
            answer_identity: ref.answer_identity,
            verification_id: ref.verification_id,
            answer_sha256: answerSha,
            delivery_state: "reference",
            claim_evidence_ref: ref,
            unavailable_reason: null,
            verification_status: "running",
            incomplete_reason: null,
          },
          verificationGap: null,
        },
      });
      try {
        await vi.waitFor(() => {
          expect(
            partialWrapper
              .get('[data-testid="claim-partial-inventory-notice"]')
              .exists()
          ).toBe(true);
          expect(
            partialWrapper
              .get('[data-testid="claim-draft-verification-status"]')
              .text()
          ).toContain("Verifying");
        });
      } finally {
        partialWrapper.unmount();
      }

      const nonV2Ref = {
        ...ref,
        id: "art-nonv2",
        answer_identity: {
          kind: "non_v2",
          answer_id: "ans-1",
          answer_sha256: answerSha,
        },
      };
      const nonV2Wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-nonv2",
        evidenceRef: nonV2Ref,
      });
      try {
        await vi.waitFor(() => {
          expect(
            nonV2Wrapper.get('[data-testid="claim-non-v2-notice"]').exists()
          ).toBe(true);
        });
        expect(
          nonV2Wrapper.find('[data-testid="claim-evidence-download"]').exists()
        ).toBe(false);
        expect(
          nonV2Wrapper.find('[data-testid="claim-request-recheck"]').exists()
        ).toBe(false);
      } finally {
        nonV2Wrapper.unmount();
      }
    });

    it("clears the previous scope cache on account, chat, output_revision switch and unmount, and discards stale in-flight responses", async () => {
      const makeTestRef = (id: string, outputRevision: number) => ({
        kind: "artifact",
        id,
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-sw",
          message_id: "msg-sw",
          output_revision: outputRevision,
          answer_sha256: answerSha,
        },
        verification_id: "ver-sw",
        view_id: `view-${id}`,
        claim_count: 1,
        row_count: 0,
        size_bytes: 512,
        content_sha256: contentSha,
      });
      const makeInv = async (refVal: ReturnType<typeof makeTestRef>) =>
        sealPageForTest({
          schema_version: 2,
          view: "inventory",
          claim_id: null,
          answer_identity: refVal.answer_identity,
          verification_id: refVal.verification_id,
          content_sha256: refVal.content_sha256,
          view_id: refVal.view_id,
          offset: 0,
          limit: 10,
          total: 1,
          items: [
            {
              claim_id: `claim-${refVal.id}`,
              text: `Claim from ${refVal.id}.`,
              qualifiers: [],
              in_target_scope: true,
              scope_status: "in_scope",
              check_status: "complete",
              has_conflict: false,
              incomplete_reason: null,
              parent_binding: null,
              occurrences: [
                {
                  occurrence_id: `occ-${refVal.id}`,
                  quote: `Claim from ${refVal.id}.`,
                  context: `Claim from ${refVal.id}.`,
                  start: 0,
                  end: `Claim from ${refVal.id}.`.length,
                  section_id: null,
                  candidate_locators: [],
                  original_citations: [],
                },
              ],
            },
          ],
          next_cursor: null,
        });

      const ref1 = makeTestRef("art-r1", 1);
      const ref2 = makeTestRef("art-r2", 2);
      const inv1 = await makeInv(ref1);
      const inv2 = await makeInv(ref2);
      let resolveStaleDetail: ((res: Response) => void) | null = null;
      const staleDetailPromise = new Promise<Response>((resolve) => {
        resolveStaleDetail = resolve;
      });
      const staleDetailPage = await sealPageForTest({
        schema_version: 2,
        view: "detail",
        claim_id: "claim-art-r1",
        answer_identity: ref1.answer_identity,
        verification_id: ref1.verification_id,
        content_sha256: ref1.content_sha256,
        view_id: ref1.view_id,
        offset: 0,
        limit: 10,
        total: 0,
        items: [],
        next_cursor: null,
      });

      const fetchMock = vi.fn(async (input: string | URL) => {
        const url = String(input);
        if (url.includes("view=detail")) {
          return staleDetailPromise;
        }
        const isR2 = url.includes("art-r2");
        const targetRef = isR2 ? ref2 : ref1;
        return new Response(JSON.stringify(isR2 ? inv2 : inv1), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": targetRef.content_sha256,
            "X-Claim-Evidence-View-Id": targetRef.view_id,
          },
        });
      });
      globalThis.fetch = fetchMock as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-1",
        evidenceRef: ref1,
      });
      await vi.waitFor(() => {
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(getClaimEvidenceCacheSize()).toBe(1);
        expect(
          wrapper
            .find('[data-testid="claim-inventory-item-claim-art-r1"]')
            .exists()
        ).toBe(true);
      });

      // Start an in-flight detail fetch for ref1, then switch accountScope before it resolves.
      await wrapper
        .get('[data-testid="claim-inventory-item-claim-art-r1"]')
        .trigger("click");
      await wrapper.setProps({ accountScope: "acct-bob" });
      await vi.waitFor(() => {
        expect(fetchMock).toHaveBeenCalledTimes(3);
        expect(getClaimEvidenceCacheSize()).toBe(1);
      });

      // Resolve the stale response after switch -> must NOT overwrite UI or repopulate alice cache.
      resolveStaleDetail?.(
        new Response(JSON.stringify(staleDetailPage), {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Claim-Evidence-Sha256": ref1.content_sha256,
            "X-Claim-Evidence-View-Id": ref1.view_id,
          },
        })
      );
      await settleAsync();
      expect(getClaimEvidenceCacheSize()).toBe(1);
      expect(
        wrapper.find('[data-testid="claim-detail-container"]').exists()
      ).toBe(false);

      // Switch chatId and output_revision -> previous scope cleared each time.
      await wrapper.setProps({ chatId: "dlg-2" });
      await vi.waitFor(() => {
        expect(fetchMock).toHaveBeenCalledTimes(4);
        expect(getClaimEvidenceCacheSize()).toBe(1);
      });
      await wrapper.setProps({ evidenceRef: ref2 });
      await vi.waitFor(() => {
        expect(fetchMock).toHaveBeenCalledTimes(5);
        expect(getClaimEvidenceCacheSize()).toBe(1);
        expect(wrapper.text()).toContain("Claim from art-r2");
      });

      // Unmount clears the active scope's cache.
      wrapper.unmount();
      expect(getClaimEvidenceCacheSize()).toBe(0);
    });

    it("keeps download, inventory, and detail lanes independent and ignores stale 403 before evicting the new scope cache", async () => {
      const bundlePayload = JSON.stringify({ schema_version: 2, ok: true });
      const bundleBytes = new TextEncoder().encode(bundlePayload);
      const bundleSha = await sha256HexForTest(bundleBytes);
      const makeLaneRef = (id: string, outputRevision: number) => ({
        kind: "artifact",
        id,
        artifact_type: "claim_evidence",
        schema_version: 2,
        answer_identity: {
          kind: "v2",
          execution_id: "exec-lanes",
          message_id: "msg-lanes",
          output_revision: outputRevision,
          answer_sha256: answerSha,
        },
        verification_id: "ver-lanes",
        view_id: `view-${id}`,
        claim_count: 1,
        row_count: 1,
        size_bytes: bundleBytes.byteLength,
        content_sha256: bundleSha,
      });
      const ref1 = makeLaneRef("art-lane-1", 1);
      const ref2 = makeLaneRef("art-lane-2", 2);
      const inv1 = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref1.answer_identity,
        verification_id: ref1.verification_id,
        content_sha256: ref1.content_sha256,
        view_id: ref1.view_id,
        offset: 0,
        limit: 1,
        total: 2,
        items: [
          {
            claim_id: "claim-lane-1",
            text: "Lane one claim.",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: false,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-lane-1",
                quote: "Lane one claim.",
                context: "Lane one claim.",
                start: 0,
                end: 15,
                section_id: null,
                candidate_locators: [],
                original_citations: [],
              },
            ],
          },
        ],
        next_cursor: "cur-lane-2",
      });
      const inv1More = await sealPageForTest({
        ...inv1,
        offset: 1,
        items: [
          {
            claim_id: "claim-lane-2",
            text: "Lane two claim.",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: false,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-lane-2",
                quote: "Lane two claim.",
                context: "Lane two claim.",
                start: 0,
                end: 15,
                section_id: null,
                candidate_locators: [],
                original_citations: [],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      delete (inv1More as Record<string, unknown>).page_sha256;
      const sealedInv1More = await sealPageForTest(inv1More);

      const inv2 = await sealPageForTest({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref2.answer_identity,
        verification_id: ref2.verification_id,
        content_sha256: ref2.content_sha256,
        view_id: ref2.view_id,
        offset: 0,
        limit: 10,
        total: 1,
        items: [
          {
            claim_id: "claim-lane-r2",
            text: "Ref two claim.",
            qualifiers: [],
            in_target_scope: true,
            scope_status: "in_scope",
            check_status: "complete",
            has_conflict: false,
            incomplete_reason: null,
            parent_binding: null,
            occurrences: [
              {
                occurrence_id: "occ-lane-r2",
                quote: "Ref two claim.",
                context: "Ref two claim.",
                start: 0,
                end: 14,
                section_id: null,
                candidate_locators: [],
                original_citations: [],
              },
            ],
          },
        ],
        next_cursor: null,
      });
      const detail1 = await sealPageForTest({
        schema_version: 2,
        view: "detail",
        claim_id: "claim-lane-1",
        answer_identity: ref1.answer_identity,
        verification_id: ref1.verification_id,
        content_sha256: ref1.content_sha256,
        view_id: ref1.view_id,
        offset: 0,
        limit: 10,
        total: 1,
        items: [
          {
            claim_id: "claim-lane-1",
            text: "Lane one claim.",
            doc_id: null,
            version: null,
            version_source: null,
            version_byte_length: null,
            locator: null,
            relation: "unsupported",
            snippet: null,
            doc_title: null,
            verification_origin: "auto_suggested",
            associations: [],
          },
        ],
        next_cursor: null,
      });

      let resolveDownload: ((res: Response) => void) | null = null;
      let resolveDetail: ((res: Response) => void) | null = null;
      let resolveInvMore: ((res: Response) => void) | null = null;
      let downloadAborted = false;
      let detailAborted = false;
      let invMoreAborted = false;
      let rejectOldDetailWith403 = false;
      let resolveOld403: ((res: Response) => void) | null = null;

      globalThis.fetch = vi.fn(
        async (input: string | URL, init?: RequestInit) => {
          const url = String(input);
          const signal = init?.signal;
          if (url.includes("art-lane-2") && url.includes("view=inventory")) {
            return new Response(JSON.stringify(inv2), {
              status: 200,
              headers: {
                "Content-Type": "application/json",
                "X-Claim-Evidence-Sha256": ref2.content_sha256,
                "X-Claim-Evidence-View-Id": ref2.view_id,
              },
            });
          }
          if (url.includes("cursor=cur-lane-2")) {
            signal?.addEventListener("abort", () => {
              invMoreAborted = true;
            });
            return new Promise<Response>((resolve) => {
              resolveInvMore = resolve;
            });
          }
          if (url.includes("view=inventory")) {
            return new Response(JSON.stringify(inv1), {
              status: 200,
              headers: {
                "Content-Type": "application/json",
                "X-Claim-Evidence-Sha256": ref1.content_sha256,
                "X-Claim-Evidence-View-Id": ref1.view_id,
              },
            });
          }
          if (url.includes("view=detail")) {
            if (rejectOldDetailWith403) {
              return new Promise<Response>((resolve) => {
                resolveOld403 = resolve;
              });
            }
            signal?.addEventListener("abort", () => {
              detailAborted = true;
            });
            return new Promise<Response>((resolve) => {
              resolveDetail = resolve;
            });
          }
          signal?.addEventListener("abort", () => {
            downloadAborted = true;
          });
          return new Promise<Response>((resolve) => {
            resolveDownload = resolve;
          });
        }
      ) as unknown as typeof fetch;

      const wrapper = mountPanel({
        accountScope: "acct-alice",
        chatId: "dlg-lanes",
        evidenceRef: ref1,
      });
      try {
        await vi.waitFor(() => {
          expect(
            wrapper.find('[data-testid="claim-inventory-load-more"]').exists()
          ).toBe(true);
          expect(
            wrapper
              .find('[data-testid="claim-inventory-item-claim-lane-1"]')
              .exists()
          ).toBe(true);
        });
        // Start download, load more inventory, and load detail concurrently.
        await wrapper
          .get('[data-testid="claim-evidence-download"]')
          .trigger("click");
        await wrapper
          .get('[data-testid="claim-inventory-load-more"]')
          .trigger("click");
        await wrapper
          .get('[data-testid="claim-inventory-item-claim-lane-1"]')
          .trigger("click");

        expect(downloadAborted).toBe(false);
        expect(invMoreAborted).toBe(false);
        expect(detailAborted).toBe(false);

        resolveInvMore?.(
          new Response(JSON.stringify(sealedInv1More), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          })
        );
        resolveDetail?.(
          new Response(JSON.stringify(detail1), {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          })
        );
        resolveDownload?.(
          new Response(bundleBytes, {
            status: 200,
            headers: {
              "Content-Type": "application/json",
              "X-Claim-Evidence-Sha256": ref1.content_sha256,
              "X-Claim-Evidence-View-Id": ref1.view_id,
            },
          })
        );
        await vi.waitFor(() => {
          expect(saveAsMock).toHaveBeenCalledTimes(1);
          expect(
            wrapper.get('[data-testid="claim-evidence-download-status"]').text()
          ).toContain("Download complete");
          expect(
            wrapper
              .find('[data-testid="claim-inventory-item-claim-lane-2"]')
              .exists()
          ).toBe(true);
          expect(
            wrapper.get('[data-testid="claim-unsupported"]').text()
          ).toContain("Unsupported");
        });

        // Late 403 from previous scope MUST NOT clear the new scope's cache.
        rejectOldDetailWith403 = true;
        await wrapper
          .get('[data-testid="claim-inventory-item-claim-lane-2"]')
          .trigger("click");
        await wrapper.setProps({ accountScope: "acct-bob", evidenceRef: ref2 });
        await vi.waitFor(() => {
          expect(getClaimEvidenceCacheSize()).toBe(1);
          expect(wrapper.text()).toContain("Ref two claim.");
        });
        resolveOld403?.(new Response("forbidden", { status: 403 }));
        await settleAsync();
        expect(getClaimEvidenceCacheSize()).toBe(1);
      } finally {
        wrapper.unmount();
      }
    });
  });
});
