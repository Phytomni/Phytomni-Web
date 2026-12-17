import { afterEach, describe, expect, it } from "vitest";
import {
  buildConsultationDraft,
  buildDigitalDesignConfirmationSnapshot,
  confirmationMatchesFingerprint,
  digitalDesignInputFingerprint,
} from "@/views/digital-design-agent/confirmation";
import {
  applyConsultationHandoff,
  clearConsultationHandoff,
  consumeConsultationHandoff,
  stageConsultationHandoff,
} from "@/views/chat/utils/consultation-handoff";

describe("digital design confirmation helpers", () => {
  afterEach(() => {
    clearConsultationHandoff();
  });

  it("builds a deterministic fingerprint that invalidates when question, geneId, speciesCode, or attachments change", () => {
    const base = {
      question: "  Design a promoter variant  ",
      geneId: "  AT1G01010 ",
      speciesCode: " ATH ",
      attachments: [
        { assetId: "file_a", name: "alpha.fasta" },
        { assetId: "file_b", name: "beta.csv" },
      ],
    };
    const snapshot = buildDigitalDesignConfirmationSnapshot(base);

    expect(snapshot.question).toBe("Design a promoter variant");
    expect(snapshot.geneId).toBe("AT1G01010");
    expect(snapshot.speciesCode).toBe("ath");
    expect(snapshot.attachmentAssetIds).toEqual(["file_a", "file_b"]);
    expect(snapshot.attachmentNames).toEqual(["alpha.fasta", "beta.csv"]);

    const normalizedSame = digitalDesignInputFingerprint({
      question: "Design a promoter variant",
      geneId: "AT1G01010",
      speciesCode: "ath",
      attachments: [
        { assetId: "file_a", name: "alpha.fasta" },
        { assetId: "file_b", name: "beta.csv" },
      ],
    });
    expect(confirmationMatchesFingerprint(snapshot, normalizedSame)).toBe(true);
    expect(confirmationMatchesFingerprint(null, normalizedSame)).toBe(false);

    const mutations = [
      { ...base, question: "Design a protein variant" },
      { ...base, geneId: "AT1G01020" },
      { ...base, speciesCode: "osa" },
      { ...base, attachments: [{ assetId: "file_a", name: "alpha.fasta" }] },
      {
        ...base,
        attachments: [
          { assetId: "file_b", name: "beta.csv" },
          { assetId: "file_a", name: "alpha.fasta" },
        ],
      },
      { ...base, attachments: [] },
    ];
    for (const mutated of mutations) {
      expect(
        confirmationMatchesFingerprint(
          snapshot,
          digitalDesignInputFingerprint(mutated)
        )
      ).toBe(false);
    }
  });

  it("builds consultation draft text with gene/species context without leaking asset IDs or cloud paths", () => {
    const draft = buildConsultationDraft({
      question: "  How can I fine-tune expression?  ",
      geneId: "AT1G01010",
      speciesCode: "ATH",
    });
    expect(draft).toContain("How can I fine-tune expression?");
    expect(draft).toContain("AT1G01010");
    expect(draft).toContain("ath");
    expect(draft).not.toMatch(/^\s|\s$/);

    const alreadyContextualized = buildConsultationDraft({
      question: "How can I fine-tune AT1G01010 expression in ath?",
      geneId: "AT1G01010",
      speciesCode: "ath",
    });
    expect(alreadyContextualized).toBe(
      "How can I fine-tune AT1G01010 expression in ath?"
    );

    const substringCollision = buildConsultationDraft({
      question: "How does this gene regulate the auxin pathway?",
      geneId: "AT1G01010",
      speciesCode: "ath",
    });
    expect(substringCollision).toBe(
      "How does this gene regulate the auxin pathway? (AT1G01010, ath)"
    );

    const riceSubstringCollision = buildConsultationDraft({
      question: "Does dosage affect mosaic leaf development?",
      geneId: "LOC_Os01g01010",
      speciesCode: "osa",
    });
    expect(riceSubstringCollision).toBe(
      "Does dosage affect mosaic leaf development? (LOC_Os01g01010, osa)"
    );
  });

  it("stores consultation handoff in memory once and clears on consume or explicit clear", () => {
    stageConsultationHandoff({
      query: "  Ask about gene  ",
      preferredMode: "instant",
    });
    expect(consumeConsultationHandoff()).toEqual({
      query: "Ask about gene",
      preferredMode: "instant",
    });
    expect(consumeConsultationHandoff()).toBeNull();

    stageConsultationHandoff({
      query: "   ",
      preferredMode: "instant",
    });
    expect(consumeConsultationHandoff()).toBeNull();

    stageConsultationHandoff({
      query: "Pending draft",
      preferredMode: "instant",
    });
    clearConsultationHandoff();
    expect(consumeConsultationHandoff()).toBeNull();
  });

  it("applyConsultationHandoff prefills draft, clears selectedAgent, and respects mode permissions", () => {
    const bothEnabled = {
      messageInput: "",
      mode: "expert" as const,
      selectedAgent: "DigitalDesignAgent",
    };
    expect(
      applyConsultationHandoff(
        bothEnabled,
        { query: "Compare approaches", preferredMode: "instant" },
        { instantModeEnabled: true, expertModeEnabled: true }
      )
    ).toBe(true);
    expect(bothEnabled).toEqual({
      messageInput: "Compare approaches",
      mode: "instant",
      selectedAgent: "",
    });

    const expertOnly = {
      messageInput: "",
      mode: "expert" as const,
      selectedAgent: "DigitalDesignAgent",
    };
    expect(
      applyConsultationHandoff(
        expertOnly,
        { query: "Compare approaches", preferredMode: "instant" },
        { instantModeEnabled: false, expertModeEnabled: true }
      )
    ).toBe(true);
    expect(expertOnly).toEqual({
      messageInput: "Compare approaches",
      mode: "expert",
      selectedAgent: "",
    });

    const neitherEnabled = {
      messageInput: "",
      mode: "expert" as const,
      selectedAgent: "DigitalDesignAgent",
    };
    expect(
      applyConsultationHandoff(
        neitherEnabled,
        { query: "Compare approaches", preferredMode: "instant" },
        { instantModeEnabled: false, expertModeEnabled: false }
      )
    ).toBe(true);
    expect(neitherEnabled).toEqual({
      messageInput: "Compare approaches",
      mode: "expert",
      selectedAgent: "",
    });
  });
});
