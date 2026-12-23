import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import { unified } from "unified";
import remarkParse from "remark-parse";
import { mountWithApp } from "../../helpers/test-app-context";
import ScientificMarkdown from "@/components/ScientificMarkdown.vue";
import {
  citationPlainText,
  citationMarkdown,
  decodeCitationPresentation,
  decodeClaimEvidenceList,
  decodeClaimEvidenceStrict,
  decodeJournalCitationReferences,
  deduplicateClaimEvidence,
  referenceListPlainText,
  referenceListMarkdown,
  resolveClaimEvidenceRefIndex,
} from "@/utils/citation-presentation";
import {
  canonicalizeC3Json,
  canonicalizeC3JsonFromRaw,
  decodeC3MessageClaimEvidenceRecord,
  decodeEvidenceBundle,
  decodeEvidencePage,
  decodeEvidenceRef,
  decodeReviewVerificationBinding,
  decodeVerificationRequest,
  decodeViewRenewalResult,
  parseStrictC3Json,
  sha256Hex,
  verifyInlineClaimEvidenceEnvelope,
} from "@/utils/claim-evidence-v2";
import { decodeCitationDocuments } from "@/views/chat/utils/format";
import { transformScientificCitations } from "@/utils/scientific-markdown/citations";
import type { ScientificMarkdownNode } from "@/utils/scientific-markdown/types";

const p = {
  runs: [
    { text: "Journal", italic: true },
    { text: " " },
    { text: "12", bold: true },
  ],
  links: [{ label: "PubMed", href: "https://pubmed.ncbi.nlm.nih.gov/123/" }],
};

async function render(source: string) {
  const wrapper = mountWithApp(ScientificMarkdown, { props: { source } });
  await vi.dynamicImportSettled();
  await nextTick();
  await Promise.resolve();
  await nextTick();
  return wrapper;
}

describe("canonical citation presentation", () => {
  it("validates and preserves the canonical vertical enum without merging unlike runs", async () => {
    const presentation = {
      runs: [
        { text: "H" },
        { text: "2", vertical: "subscript" as const },
        { text: "O and " },
        {
          text: "[2]",
          vertical: "superscript" as const,
          italic: true,
          bold: true,
        },
      ],
      links: [],
    };
    expect(decodeCitationPresentation(presentation)).toEqual(presentation);
    const wrapper = await render(citationMarkdown(presentation));
    expect(wrapper.get("sub").text()).toBe("2");
    expect(wrapper.get("sup strong").text()).toBe("[2]");
    expect(wrapper.get("sup em").text()).toBe("[2]");
    expect(wrapper.text()).toBe("H2O and [2]");
    expect(wrapper.findAll(".scientific-citation, a")).toHaveLength(0);
    wrapper.unmount();
  });
  it.each(["baseline", "super", "SUP", "<img>", "", null, 1, {}])(
    "rejects invalid public vertical state %s",
    (vertical) => {
      expect(
        decodeCitationPresentation({
          runs: [{ text: "Title", vertical }],
          links: [],
        })
      ).toBeNull();
    }
  );
  it.each(["2\n3", "2\r3", "2\r\n3", "&lt;sub&gt;2", " *[2]_ "])(
    "serializes vertical text on one physical source line: %s",
    async (text) => {
      const presentation = {
        runs: [{ text, vertical: "superscript" as const, italic: true }],
        links: [],
      };
      expect(decodeCitationPresentation(presentation)).toEqual(presentation);
      const markdown = citationMarkdown(presentation);
      expect(markdown).not.toMatch(/[\r\n]/);
      if (text.includes("\r")) expect(markdown).toContain("&#13;");
      if (text.includes("\n")) expect(markdown).toContain("&#10;");
      const tree = unified()
        .use(remarkParse)
        .parse(markdown) as unknown as ScientificMarkdownNode;
      transformScientificCitations(
        tree,
        { namespace: "", referenceCount: 0 },
        markdown
      );
      const scripts: ScientificMarkdownNode[] = [];
      const collect = (node: ScientificMarkdownNode): string => {
        if (node.data?.scientificVertical) scripts.push(node);
        return node.value ?? (node.children ?? []).map(collect).join("");
      };
      expect(collect(tree)).toBe(text);
      expect(scripts).toHaveLength(1);
      expect(scripts[0].data?.scientificVertical).toBe("superscript");
      const wrapper = await render(markdown);
      expect(wrapper.get("sup em").element.textContent).toBe(
        text.replace(/\r\n?/g, "\n")
      );
      expect(wrapper.findAll("sub, .scientific-citation, a")).toHaveLength(0);
      expect(citationPlainText(presentation)).toBe(text);
      wrapper.unmount();
    }
  );
  it("serializes the same emphasis and external target", () => {
    expect(citationPlainText(p)).toBe("Journal 12");
    expect(citationMarkdown(p)).toBe(
      "*Journal* **12**\n\n[PubMed](https://pubmed.ncbi.nlm.nih.gov/123/)"
    );
  });
  it.each([
    "https://example.org/?q=&copy;",
    "https://example.org/?q=&#169;",
    "https://example.org/?q=&#xA9;",
    "https://example.org/a(b)?q=&copy;&next=&#169;",
  ])("preserves the exact decoded Markdown destination %s", async (href) => {
    const wrapper = await render(
      citationMarkdown({
        runs: [{ text: "Title" }],
        links: [{ label: "Article", href }],
      })
    );
    expect(wrapper.get("a").attributes("href")).toBe(href);
    wrapper.unmount();
  });
  it.each([
    {
      name: "punctuation-adjacent italic",
      runs: [
        { text: "gene" },
        { text: "(ABC)", italic: true },
        { text: "marker" },
      ],
      paragraphs: ["gene(ABC)marker"],
      italic: ["(ABC)"],
      bold: [],
    },
    {
      name: "punctuation-adjacent bold",
      runs: [
        { text: "gene" },
        { text: "(ABC)", bold: true },
        { text: "marker" },
      ],
      paragraphs: ["gene(ABC)marker"],
      italic: [],
      bold: ["(ABC)"],
    },
    {
      name: "punctuation-adjacent both",
      runs: [
        { text: "gene" },
        { text: "(ABC)", bold: true, italic: true },
        { text: "marker" },
      ],
      paragraphs: ["gene(ABC)marker"],
      italic: ["(ABC)"],
      bold: ["(ABC)"],
    },
    {
      name: "italic across paragraphs",
      runs: [{ text: "Alpha\n\nBeta", italic: true }],
      paragraphs: ["Alpha", "Beta"],
      italic: ["Alpha", "Beta"],
      bold: [],
    },
    {
      name: "both across paragraphs",
      runs: [{ text: "Alpha\n\nBeta", italic: true, bold: true }],
      paragraphs: ["Alpha", "Beta"],
      italic: ["Alpha", "Beta"],
      bold: ["Alpha", "Beta"],
    },
    {
      name: "adjacent different emphasis",
      runs: [
        { text: "Alpha", italic: true },
        { text: "(Beta)", bold: true },
        { text: "Gamma", italic: true, bold: true },
      ],
      paragraphs: ["Alpha(Beta)Gamma"],
      italic: ["Alpha", "Gamma"],
      bold: ["(Beta)", "Gamma"],
    },
    {
      name: "punctuation-only span",
      runs: [{ text: "gene" }, { text: "!", italic: true }, { text: "marker" }],
      paragraphs: ["gene!marker"],
      italic: ["!"],
      bold: [],
    },
    {
      name: "Unicode neighbors",
      runs: [{ text: "α" }, { text: "(ABC)", italic: true }, { text: "β" }],
      paragraphs: ["α(ABC)β"],
      italic: ["(ABC)"],
      bold: [],
    },
    {
      name: "literal delimiters with both flags",
      runs: [
        { text: "pre" },
        { text: "*x_[y]", italic: true, bold: true },
        { text: "post" },
      ],
      paragraphs: ["pre*x_[y]post"],
      italic: ["*x_[y]"],
      bold: ["*x_[y]"],
    },
    {
      name: "paragraph and word boundaries",
      runs: [
        { text: "pre" },
        { text: "(Alpha)\n\n(Beta)", italic: true },
        { text: "post" },
      ],
      paragraphs: ["pre(Alpha)", "(Beta)post"],
      italic: ["(Alpha)", "(Beta)"],
      bold: [],
    },
    {
      name: "alternate marker before plain word",
      runs: [
        { text: "Alpha", italic: true },
        { text: "Beta", bold: true },
        { text: "Gamma" },
      ],
      paragraphs: ["AlphaBetaGamma"],
      italic: ["Alpha"],
      bold: ["Beta"],
    },
    {
      name: "both flags adjacent to punctuation-only style",
      runs: [
        { text: "A", italic: true, bold: true },
        { text: "!", italic: true },
        { text: "B" },
      ],
      paragraphs: ["A!B"],
      italic: ["A", "!"],
      bold: ["A"],
    },
    {
      name: "non-BMP letter neighbors",
      runs: [{ text: "𐐀" }, { text: "!", italic: true }, { text: "𐐁" }],
      paragraphs: ["𐐀!𐐁"],
      italic: ["!"],
      bold: [],
    },
  ])(
    "preserves parsed scientific text and emphasis: $name",
    async ({ runs, paragraphs, italic, bold }) => {
      const wrapper = await render(citationMarkdown({ runs, links: [] }));
      expect(
        wrapper.findAll("p").map((node) => node.element.textContent)
      ).toEqual(paragraphs);
      expect(
        wrapper.findAll("em").map((node) => node.element.textContent)
      ).toEqual(italic);
      expect(
        wrapper.findAll("strong").map((node) => node.element.textContent)
      ).toEqual(bold);
      expect(wrapper.find("img, code, pre").exists()).toBe(false);
      wrapper.unmount();
    }
  );
  it("validates runs, flags, link labels and URLs without recovering metadata", () => {
    expect(decodeCitationPresentation(p)).toEqual(p);
    for (const value of [
      null,
      [],
      {},
      { runs: [], links: [] },
      { runs: [{ text: 2 }], links: [] },
      { runs: [{ text: "T", bold: "yes" }], links: [] },
      {
        runs: [{ text: "T" }],
        links: [{ label: "<img>", href: "https://example.org" }],
      },
    ])
      expect(decodeCitationPresentation(value)).toBeNull();
  });
  it("rejects unknown presentation, run and link fields", () => {
    for (const value of [
      { ...p, provider_payload: "private" },
      { ...p, runs: [{ text: "Title", html: "<b>Title</b>" }] },
      { ...p, links: [{ ...p.links[0], file_id: "private" }] },
    ]) {
      expect(decodeCitationPresentation(value)).toBeNull();
    }
  });
  it("bounds run count, text, total text, link count and URL length in code points", () => {
    const text = "\u{10400}".repeat(4096);
    const runs = Array.from({ length: 4 }, () => ({ text }));
    const href = "https://example.org/".padEnd(2048, "x");
    const links = Array.from({ length: 16 }, () => ({
      label: "Article",
      href,
    }));
    const shortRuns = Array.from({ length: 256 }, () => ({ text: "x" }));
    for (const value of [
      { runs, links },
      { runs: shortRuns, links: [] },
    ]) {
      expect(decodeCitationPresentation(value)).toEqual(value);
    }
    for (const value of [
      { ...p, runs: [{ text: "bad\u0000text" }] },
      { ...p, runs: [...shortRuns, { text: "x" }] },
      { ...p, runs: [{ text: text + "x" }] },
      { ...p, runs: [...runs, { text: "x" }] },
      { ...p, links: [...links, p.links[0]] },
      { ...p, links: [{ label: "Article", href: href + "x" }] },
    ]) {
      expect(decodeCitationPresentation(value)).toBeNull();
    }
  });
  it("strictly decodes canonical journal rows and rejects non-journal fields", () => {
    expect(
      decodeJournalCitationReferences([
        {
          title: "Canonical title",
          formatted_citation: "Canonical title.",
          doi_missing: false,
          citation: p,
        },
      ])
    ).toEqual({
      ok: true,
      value: [
        {
          title: "Canonical title",
          formatted_citation: "Canonical title.",
          doi_missing: false,
          citation: p,
        },
      ],
    });
    for (const reference of [
      { title: "T", dl: "https://provider.invalid/file", citation: p },
      { title: "T", file_id: "private-file", citation: p },
      { title: "T", provider_payload: "private", citation: p },
      {
        title: "T",
        citation: { ...p, provider_payload: "private" },
      },
    ]) {
      expect(decodeJournalCitationReferences([reference])).toEqual({
        ok: false,
      });
    }
  });
  it.each([
    "javascript:alert(1)",
    "data:text/html,x",
    "mailto:test@example.org",
    "//example.org",
    "https://user:pass@example.org",
    "https://@example.org",
    "https:example.org",
    "https://example.org/%0a",
    "https://example.org/?x=%7f",
    "https://example.org/\n",
  ])("rejects unsafe destinations: %s", (href) => {
    expect(
      decodeCitationPresentation({ ...p, links: [{ label: "Article", href }] })
    ).toBeNull();
  });
  it("preserves malformed array slots in the shared chat decoder", () => {
    expect(
      decodeCitationDocuments([
        { citation: p, title: "Original" },
        null,
        42,
        { citation: p },
      ])
    ).toEqual([
      { citation: p, title: "Original" },
      { citation: null },
      { citation: null },
      { citation: p },
    ]);
    expect(decodeCitationDocuments(null)).toBeUndefined();
  });
  it("keeps only bounded citation metadata without rebuilding rejected slots", () => {
    const valid = {
      title: "\u{10400}".repeat(512),
      au: "Author",
      ti: "Title",
      so: "Source",
      vl: 1.5,
      bp: 1,
      ep: null,
      ar: "42",
      py: 2026,
      di: "10.1000/example",
      dl: "https://example.org/article",
      pm: Number.MAX_SAFE_INTEGER,
      formatted_citation: "\u{10400}".repeat(4096),
      doi_missing: false,
      citation: p,
    };
    expect(
      decodeCitationDocuments([
        { ...valid, provider_payload: { private: true } },
        { title: "Legacy", formatted_citation: "*untrusted formatting*" },
        { title: "Invalid", citation: { ...p, file_id: "private" } },
        {
          title: "x".repeat(513),
          au: "bad\u0000text",
          ti: ["Title"],
          vl: Infinity,
          bp: Number.MAX_SAFE_INTEGER + 1,
          ep: false,
          formatted_citation: "x".repeat(4097),
          doi_missing: "yes",
          citation: p,
        },
        { formatted_citation: "bad\u0000text", doi_missing: true },
      ])
    ).toStrictEqual([
      valid,
      {
        title: "Legacy",
        formatted_citation: "*untrusted formatting*",
        citation: null,
      },
      { title: "Invalid", citation: null },
      { citation: p },
      { doi_missing: true, citation: null },
    ]);
  });
  it("never reconstructs presentation from metadata or formatted text", () => {
    expect(
      decodeCitationDocuments([
        {
          title: "Legacy title",
          di: "10.1000/legacy",
          formatted_citation: "*untrusted formatting*",
          private_provider_field: "must not survive",
        },
        {
          formatted_citation: "Safe-looking text",
          citation: { runs: "bad", links: [] },
        },
      ])
    ).toEqual([
      {
        title: "Legacy title",
        di: "10.1000/legacy",
        formatted_citation: "*untrusted formatting*",
        citation: null,
      },
      { formatted_citation: "Safe-looking text", citation: null },
    ]);
  });
  it("retains scientific styles through history decoding and keeps invalid slots numbered", () => {
    const citation = {
      runs: [
        { text: "FLC", italic: true },
        { text: "2", vertical: "superscript" as const },
      ],
      links: [],
    };
    expect(
      decodeCitationDocuments([
        { citation },
        {
          citation: { runs: [{ text: "Bad", vertical: "unknown" }], links: [] },
        },
        { citation },
      ])
    ).toEqual([{ citation }, { citation: null }, { citation }]);
  });
  it("serializes numbered rows and fixed link labels without dropping rejected positions", () => {
    const rows = [
      { id: "m-ref-1", index: 1, citation: p },
      { id: "m-ref-2", index: 2, citation: null },
    ];
    expect(referenceListPlainText(rows)).toBe(
      "1. Journal 12\nPubMed: https://pubmed.ncbi.nlm.nih.gov/123/\n\n2. Reference details unavailable."
    );
    expect(referenceListMarkdown(rows)).toBe(
      "1. *Journal* **12**\n\n   [PubMed](https://pubmed.ncbi.nlm.nih.gov/123/)\n\n2. Reference details unavailable."
    );
  });
  it("protects literal delimiters, HTML, entities and block syntax in rendered Markdown", async () => {
    const text =
      "<img src=x onerror=x> &copy; *literal* _literal_ [1](x) `code`\n# heading\n1. list\n> quote\n---\n    indented";
    const markdown = citationMarkdown({ runs: [{ text }], links: [] });
    expect(markdown).toBe(
      "\\<img src=x onerror=x\\> \\&copy; \\*literal\\* \\_literal\\_ \\[1\\]\\(x\\) \\`code\\`\n\\# heading\n1\\. list\n\\> quote\n\\---\n&#32;   indented"
    );
    const wrapper = await render(markdown);
    expect(
      wrapper.find("img, h1, ol, blockquote, hr, pre, code, a, em").exists()
    ).toBe(false);
    // mdast-util-to-hast trims line-prefix spaces in paragraph text nodes.
    // Source escaping stays exact; indentation must not become a code block.
    expect(wrapper.get("p").element.textContent).toBe(
      "<img src=x onerror=x> &copy; *literal* _literal_ [1](x) `code`\n# heading\n1. list\n> quote\n---\nindented"
    );
    wrapper.unmount();
  });
  it("preserves cross-language GFM and scientific delimiters while keeping semantic emphasis", async () => {
    const markdown = citationMarkdown({
      runs: [
        { text: "研究 ~~literal~~ $x^2$ | " },
        { text: "real italic", italic: true },
        { text: " and " },
        { text: "real bold", bold: true },
      ],
      links: [],
    });
    const wrapper = await render(markdown);
    expect(wrapper.get("p").element.textContent).toBe(
      "研究 ~~literal~~ $x^2$ | real italic and real bold"
    );
    expect(wrapper.find("del, .katex, table").exists()).toBe(false);
    expect(wrapper.get("em").text()).toBe("real italic");
    expect(wrapper.get("strong").text()).toBe("real bold");
    wrapper.unmount();
  });
  it("protects Markdown block syntax split across canonical runs", async () => {
    const wrapper = await render(
      citationMarkdown({
        runs: [{ text: "1" }, { text: ". list\n" }, { text: "# heading" }],
        links: [],
      })
    );
    expect(wrapper.find("ol, h1").exists()).toBe(false);
    expect(wrapper.text()).toBe("1. list\n# heading");
    wrapper.unmount();
  });
  it("preserves combined emphasis, edge whitespace and unusual safe link targets", async () => {
    const wrapper = await render(
      citationMarkdown({
        runs: [{ text: " Both ", bold: true, italic: true }],
        links: [{ label: "Article", href: "https://example.org/a(b)?x=1&y=2" }],
      })
    );
    expect(wrapper.get("em strong, strong em").text()).toBe("Both");
    expect(wrapper.get("a").attributes("href")).toBe(
      "https://example.org/a(b)?x=1&y=2"
    );
    wrapper.unmount();
  });
});

describe("claim_evidence decoding and deduplication", () => {
  it("normalizes claim_text alias, unrecognized/empty-locator relations, and strips redacted excerpts", () => {
    const decoded = decodeClaimEvidenceList([
      {
        claim_id: "c1",
        claim_text: "Drought tolerance rises under ABA.",
        doc_id: "doc-1",
        version: "v2",
        locator: "Section 2.1",
        relation: "SUPPORTS",
        evidence_excerpt: "Secret raw excerpt that must be stripped",
        excerpt_redacted: true,
        ref_index: 1,
        provider_payload: "must_be_stripped",
      },
      {
        claim_id: "c2",
        text: "Unlocated claim",
        doc_id: "doc-1",
        locator: "   ",
        relation: "supports",
      },
      {
        claim_id: "c3",
        text: "Unknown relation claim",
        doc_id: "doc-2",
        locator: "Table 1",
        relation: "contradicts_custom",
        evidence_excerpt: "Public excerpt",
      },
    ]);

    expect(decoded).toEqual([
      {
        claim_id: "c1",
        text: "Drought tolerance rises under ABA.",
        doc_id: "doc-1",
        version: "v2",
        locator: "Section 2.1",
        relation: "supports",
        excerpt_redacted: true,
        ref_index: 1,
      },
      {
        claim_id: "c2",
        text: "Unlocated claim",
        doc_id: "doc-1",
        locator: "",
        relation: "unlocated",
      },
      {
        claim_id: "c3",
        text: "Unknown relation claim",
        doc_id: "doc-2",
        locator: "Table 1",
        relation: "unlocated",
        evidence_excerpt: "Public excerpt",
      },
    ]);
    expect(decoded?.[0]).not.toHaveProperty("evidence_excerpt");
    expect(decoded?.[0]).not.toHaveProperty("provider_payload");
  });

  it("keeps 2 assertions and 2 distinct locators on the same doc_id while deduplicating exact composite keys", () => {
    const items = deduplicateClaimEvidence([
      {
        claim_id: "c1",
        text: "First assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 1",
        relation: "supports",
        evidence_excerpt: "Excerpt A",
      },
      {
        claim_id: "c1",
        text: "First assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 2",
        relation: "conflicts",
        evidence_excerpt: "Excerpt B",
      },
      {
        claim_id: "c2",
        text: "Second assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 1",
        relation: "related",
      },
      {
        claim_id: "c1",
        text: "First assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 1",
        relation: "supports",
        excerpt_redacted: true,
        evidence_excerpt: "Should be blanked on merge",
        ref_index: 1,
      },
    ]);

    expect(items).toEqual([
      {
        claim_id: "c1",
        text: "First assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 1",
        relation: "supports",
        excerpt_redacted: true,
        ref_index: 1,
      },
      {
        claim_id: "c1",
        text: "First assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 2",
        relation: "conflicts",
        evidence_excerpt: "Excerpt B",
      },
      {
        claim_id: "c2",
        text: "Second assertion",
        doc_id: "doc-1",
        version: "v1",
        locator: "sec. 1",
        relation: "related",
      },
    ]);
    expect(items[0]).not.toHaveProperty("evidence_excerpt");
  });

  it("prevents linking when doc_id is unknown/empty or doc_list is missing/out-of-range", () => {
    const decoded = decodeClaimEvidenceList([
      {
        claim_id: "c1",
        text: "Unknown doc",
        doc_id: "unknown",
        locator: "p.1",
        relation: "related",
        ref_index: 1,
      },
      {
        claim_id: "c2",
        text: "Empty doc",
        doc_id: "",
        locator: "p.2",
        relation: "related",
        ref_index: 1,
      },
      {
        claim_id: "c3",
        text: "Valid doc out of doc_list range",
        doc_id: "doc-3",
        locator: "p.3",
        relation: "supports",
        ref_index: 3,
      },
    ]);

    expect(decoded).toEqual([
      {
        claim_id: "c1",
        text: "Unknown doc",
        doc_id: "unknown",
        locator: "p.1",
        relation: "related",
      },
      {
        claim_id: "c2",
        text: "Empty doc",
        doc_id: "",
        locator: "p.2",
        relation: "related",
      },
      {
        claim_id: "c3",
        text: "Valid doc out of doc_list range",
        doc_id: "doc-3",
        locator: "p.3",
        relation: "supports",
        ref_index: 3,
      },
    ]);
    if (!decoded) return;
    expect(resolveClaimEvidenceRefIndex(decoded[0], 5)).toBeUndefined();
    expect(resolveClaimEvidenceRefIndex(decoded[1], 5)).toBeUndefined();
    expect(resolveClaimEvidenceRefIndex(decoded[2], 0)).toBeUndefined();
    expect(resolveClaimEvidenceRefIndex(decoded[2], 2)).toBeUndefined();
    expect(resolveClaimEvidenceRefIndex(decoded[2], 3)).toBe(3);
  });

  it("rejects unknown fields, unsafe schemes, and malformed values in strict mode", () => {
    expect(decodeClaimEvidenceStrict(undefined)).toEqual({
      ok: true,
      value: undefined,
    });
    expect(decodeClaimEvidenceStrict("bad")).toEqual({ ok: false });
    for (const invalidItem of [
      {
        claim_id: "c1",
        text: "Valid",
        doc_id: "d1",
        locator: "p.1",
        relation: "supports",
        provider_payload: "secret",
      },
      {
        claim_id: "c1",
        text: "javascript:alert(1)",
        doc_id: "d1",
        locator: "p.1",
        relation: "supports",
      },
      {
        claim_id: "c1",
        text: "Valid",
        doc_id: "d1",
        locator: "p.1",
        relation: "supports",
        evidence_excerpt: "https://evil.example/leak",
      },
      {
        claim_id: "c1",
        text: "Valid",
        doc_id: "d1",
        locator: "p.1",
        relation: "supports",
        ref_index: 0,
      },
      {
        claim_id: "",
        text: "Valid",
        doc_id: "d1",
        locator: "p.1",
        relation: "supports",
      },
    ]) {
      expect(decodeClaimEvidenceStrict([invalidItem])).toEqual({ ok: false });
    }
  });
});

describe("C3 v2 closed contract decoding and S21 canonicalization", () => {
  it("canonicalizes S21 vectors and rejects duplicate keys and BOM", () => {
    expect(
      canonicalizeC3Json(parseStrictC3Json('{"a":"<>&","z":["甲",null,false]}'))
    ).toBe('{"a":"<>&","z":["甲",null,false]}');
    expect(
      canonicalizeC3Json(
        parseStrictC3Json(
          '{"中":true,"a":"甲\\n\\t\\r\\b\\f\\u0001\\u001f\\"\\\\<>&🌾","B":0}'
        )
      )
    ).toBe(
      '{"B":0,"a":"甲\\n\\t\\r\\b\\f\\u0001\\u001f\\"\\\\<>&🌾","中":true}'
    );
    expect(() => parseStrictC3Json('{"a":1,"\\u0061":2}')).toThrow();
    expect(() => parseStrictC3Json('\uFEFF{"a":1}')).toThrow();
    expect(() => parseStrictC3Json('{"a":NaN}')).toThrow();
  });

  it("validates closed EvidenceRef, EvidencePage, ViewRenewalResult, VerificationRequest, ReviewVerificationBinding, and C3MessageClaimEvidenceRecord", () => {
    const sha = "a".repeat(64);
    const ref = {
      kind: "artifact",
      id: "art-1",
      artifact_type: "claim_evidence",
      schema_version: 2,
      answer_identity: {
        kind: "v2",
        execution_id: "exec-1",
        message_id: "msg-1",
        output_revision: 1,
        answer_sha256: sha,
      },
      verification_id: "ver-1",
      view_id: "view-1",
      claim_count: 1,
      row_count: 1,
      size_bytes: 100,
      content_sha256: "b".repeat(64),
    };
    expect(decodeEvidenceRef(ref).ok).toBe(true);
    expect(decodeEvidenceRef({ ...ref, claim_text: "alias" }).ok).toBe(false);
    expect(decodeEvidenceRef({ ...ref, size_bytes: -1 }).ok).toBe(false);

    expect(
      decodeVerificationRequest({
        request_kind: "initial",
        mode: "selected",
        targets: { section_ids: ["sec-1"], quotes: [], claim_ids: [] },
        supplement: true,
        recheck_of: null,
      }).ok
    ).toBe(true);
    expect(
      decodeVerificationRequest({
        request_kind: "initial",
        mode: "selected",
        targets: { section_ids: [], quotes: [], claim_ids: [] },
      }).ok
    ).toBe(false);
    expect(
      decodeVerificationRequest({
        request_kind: "recheck",
        recheck_of: "ver-1",
      }).ok
    ).toBe(true);
    expect(
      decodeVerificationRequest({
        request_kind: "recheck",
        mode: "all",
        recheck_of: "ver-1",
      }).ok
    ).toBe(false);

    expect(
      decodeReviewVerificationBinding({
        schema_version: 2,
        answer_identity: ref.answer_identity,
        verification_id: "ver-1",
        answer_sha256: sha,
        delivery_state: "reference",
        claim_evidence_ref: ref,
        unavailable_reason: null,
        verification_status: "complete",
        incomplete_reason: null,
      }).ok
    ).toBe(true);
    expect(
      decodeReviewVerificationBinding({
        schema_version: 2,
        answer_identity: ref.answer_identity,
        verification_id: "ver-1",
        answer_sha256: sha,
        delivery_state: "inline",
        claim_evidence_ref: null,
        unavailable_reason: null,
        verification_status: "complete",
        incomplete_reason: null,
      }).ok
    ).toBe(false);

    expect(
      decodeC3MessageClaimEvidenceRecord({
        schema_version: 2,
        output_revision: 1,
        answer_sha256: sha,
        delivery_state: "reference",
        claim_evidence_ref: ref,
      }).ok
    ).toBe(true);
    expect(
      decodeC3MessageClaimEvidenceRecord({
        schema_version: 2,
        output_revision: 1,
        answer_sha256: sha,
        delivery_state: "unavailable",
        unavailable_reason: "store_unavailable",
      }).ok
    ).toBe(true);
    expect(
      decodeC3MessageClaimEvidenceRecord({
        schema_version: 2,
        output_revision: 1,
        answer_sha256: sha,
        delivery_state: "unavailable",
        claim_evidence_ref: ref,
        unavailable_reason: "mixed",
      }).ok
    ).toBe(false);

    expect(
      decodeViewRenewalResult({
        schema_version: 2,
        verification_id: "ver-1",
        claim_evidence_ref: ref,
        redacted_material_count: 1,
        missing_material_reasons: ["material_access_revoked"],
      }).ok
    ).toBe(true);

    expect(
      decodeEvidencePage({
        schema_version: 2,
        view: "inventory",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: "ver-1",
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 10,
        total: 0,
        items: [],
        next_cursor: null,
        page_sha256: "c".repeat(64),
      }).ok
    ).toBe(true);
    expect(
      decodeEvidencePage({
        schema_version: 2,
        view: "detail",
        claim_id: null,
        answer_identity: ref.answer_identity,
        verification_id: "ver-1",
        content_sha256: ref.content_sha256,
        view_id: ref.view_id,
        offset: 0,
        limit: 10,
        total: 0,
        items: [],
        next_cursor: null,
        page_sha256: "c".repeat(64),
      }).ok
    ).toBe(false);
  });

  it("matches vendored S21 benchmark vectors, float thresholds, depth limit, and safe integer bounds", async () => {
    const vectorsPath = resolve(
      __dirname,
      "../../../../server/external/bot/testdata/head/claim-evidence/v2/expected/vectors.json"
    );
    const vectors = JSON.parse(readFileSync(vectorsPath, "utf8")) as {
      s21_benchmark_vectors: Array<{
        id: string;
        raw_json: string;
        expected_canonical_utf8: string;
        expected_sha256: string;
      }>;
    };
    for (const vec of vectors.s21_benchmark_vectors) {
      const canonical = canonicalizeC3JsonFromRaw(vec.raw_json);
      expect(canonical).toBe(vec.expected_canonical_utf8);
      expect(await sha256Hex(canonical)).toBe(vec.expected_sha256);
    }

    expect(canonicalizeC3JsonFromRaw('{"a":1.0,"b":0.0,"c":-0.0}')).toBe(
      '{"a":1.0,"b":0.0,"c":-0.0}'
    );
    expect(canonicalizeC3JsonFromRaw('{"lo":1e-5,"hi":1e16}')).toBe(
      '{"hi":1e+16,"lo":1e-05}'
    );

    const deepJson = `${"[".repeat(129)}0${"]".repeat(129)}`;
    expect(() => parseStrictC3Json(deepJson)).toThrow();
    expect(() => parseStrictC3Json('{"n":9007199254740993}')).toThrow();
  });

  it("enforces Go c3.go invariants and verifies inline envelope digest and byte size", async () => {
    const sha = "a".repeat(64);
    const answerIdentity = {
      kind: "v2" as const,
      execution_id: "exec-1",
      message_id: "msg-1",
      output_revision: 1,
      answer_sha256: sha,
    };
    const validOcc = {
      occurrence_id: "occ-1",
      quote: "OsSYN1 boosts yield.",
      context: "Result: OsSYN1 boosts yield.",
      start: 8,
      end: 28,
      section_id: "sec-1",
      candidate_locators: [],
      original_citations: [],
    };
    const validClaim = {
      claim_id: "claim-1",
      text: "OsSYN1 boosts yield.",
      qualifiers: [],
      in_target_scope: true,
      scope_status: "in_scope",
      check_status: "complete",
      has_conflict: false,
      incomplete_reason: null,
      parent_binding: null,
      occurrences: [validOcc],
    };
    const baseBundle = {
      schema_version: 2,
      answer_identity: answerIdentity,
      verification_id: "ver-1",
      record_kind: "initial",
      parent_verification_id: null,
      scope_summary: "All claims",
      inventory_status: "complete",
      verification_status: "complete",
      incomplete_reason: null,
      claim_count: 1,
      row_count: 1,
      material_summary: [],
      claim_inventory: [validClaim],
      claim_evidence: [
        {
          claim_id: "claim-1",
          text: "OsSYN1 boosts yield.",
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
    };
    expect(decodeEvidenceBundle(baseBundle).ok).toBe(true);

    // scope_status mismatch with in_target_scope
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [{ ...validClaim, in_target_scope: false }],
      }).ok
    ).toBe(false);
    // out_of_scope requires check_status === out_of_scope
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [
          {
            ...validClaim,
            in_target_scope: false,
            scope_status: "out_of_scope",
            check_status: "complete",
          },
        ],
      }).ok
    ).toBe(false);
    // quote length vs span mismatch (start/end are full-answer offsets, not local context indices)
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [
          {
            ...validClaim,
            occurrences: [{ ...validOcc, start: 0, end: 21 }],
          },
        ],
      }).ok
    ).toBe(false);
    // full-answer offsets beyond local context length remain valid when quote length matches end - start
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [
          {
            ...validClaim,
            occurrences: [{ ...validOcc, start: 100, end: 120 }],
          },
        ],
      }).ok
    ).toBe(true);
    // duplicate selected_occurrence_ids
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        record_kind: "recheck",
        parent_verification_id: "ver-0",
        claim_inventory: [
          {
            ...validClaim,
            parent_binding: {
              parent_claim_id: "p-1",
              selected_occurrence_ids: ["occ-1", "occ-1"],
              answer_sha256: sha,
            },
          },
        ],
      })
    ).toEqual({ ok: false, reason: "identifier_conflict" });
    // incomplete claim/bundle/binding missing incomplete_reason
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [
          {
            ...validClaim,
            check_status: "incomplete",
            incomplete_reason: null,
          },
        ],
      }).ok
    ).toBe(false);
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        verification_status: "incomplete",
        incomplete_reason: null,
      }).ok
    ).toBe(false);
    expect(
      decodeReviewVerificationBinding({
        schema_version: 2,
        answer_identity: answerIdentity,
        verification_id: "ver-1",
        answer_sha256: sha,
        delivery_state: "unavailable",
        claim_evidence_ref: null,
        unavailable_reason: "timeout",
        verification_status: "incomplete",
        incomplete_reason: null,
      }).ok
    ).toBe(false);
    // unsupported cannot coexist with another row or non-complete claim
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        row_count: 2,
        claim_evidence: [
          ...baseBundle.claim_evidence,
          {
            claim_id: "claim-1",
            text: "OsSYN1 boosts yield.",
            doc_id: "doc-1",
            version: "v1",
            version_source: "upstream",
            version_byte_length: null,
            locator: "p1",
            relation: "supports",
            snippet: "yes",
            doc_title: "Paper",
            verification_origin: "auto_suggested",
            associations: [
              { occurrence_id: "occ-1", source_scope: "original_citation" },
            ],
          },
        ],
      }).ok
    ).toBe(false);
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_inventory: [
          {
            ...validClaim,
            check_status: "incomplete",
            incomplete_reason: "timed_out",
          },
        ],
      }).ok
    ).toBe(false);
    // globally duplicate occurrence_id across claims
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_count: 2,
        claim_inventory: [
          validClaim,
          { ...validClaim, claim_id: "claim-2", text: "Other claim." },
        ],
      })
    ).toEqual({ ok: false, reason: "identifier_conflict" });
    // associations[].occurrence_id FK check
    expect(
      decodeEvidenceBundle({
        ...baseBundle,
        claim_evidence: [
          {
            claim_id: "claim-1",
            text: "OsSYN1 boosts yield.",
            doc_id: "doc-1",
            version: "v1",
            version_source: "upstream",
            version_byte_length: null,
            locator: "p1",
            relation: "supports",
            snippet: "yes",
            doc_title: "Paper",
            verification_origin: "auto_suggested",
            associations: [
              {
                occurrence_id: "occ-missing",
                source_scope: "original_citation",
              },
            ],
          },
        ],
      }).ok
    ).toBe(false);

    // Inline envelope size & digest verification (inline is non_v2 only)
    const inlineBundle = {
      ...baseBundle,
      answer_identity: {
        kind: "non_v2" as const,
        answer_id: "ans-inline-1",
        answer_sha256: sha,
      },
    };
    const canonicalBundle = canonicalizeC3Json(inlineBundle);
    const bundleBytes = new TextEncoder().encode(canonicalBundle);
    const bundleDigest = await sha256Hex(bundleBytes);
    const inlineOk = await verifyInlineClaimEvidenceEnvelope({
      schema_version: 2,
      delivery_state: "inline",
      bundle: inlineBundle,
      transport_metadata: {
        size_bytes: bundleBytes.byteLength,
        content_sha256: bundleDigest,
        claim_count: inlineBundle.claim_count,
        row_count: inlineBundle.row_count,
        view_id: "view-inline-1",
      },
    });
    expect(inlineOk.ok).toBe(true);
    const inlineBad = await verifyInlineClaimEvidenceEnvelope({
      schema_version: 2,
      delivery_state: "inline",
      bundle: inlineBundle,
      transport_metadata: {
        size_bytes: bundleBytes.byteLength + 1,
        content_sha256: bundleDigest,
        claim_count: inlineBundle.claim_count,
        row_count: inlineBundle.row_count,
        view_id: "view-inline-1",
      },
    });
    expect(inlineBad.ok).toBe(false);
    const inlineDigestBad = await verifyInlineClaimEvidenceEnvelope({
      schema_version: 2,
      delivery_state: "inline",
      bundle: inlineBundle,
      transport_metadata: {
        size_bytes: bundleBytes.byteLength,
        content_sha256: "f".repeat(64),
        claim_count: inlineBundle.claim_count,
        row_count: inlineBundle.row_count,
        view_id: "view-inline-1",
      },
    });
    expect(inlineDigestBad.ok).toBe(false);
  });
});
