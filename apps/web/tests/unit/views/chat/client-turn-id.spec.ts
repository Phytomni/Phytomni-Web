import { afterEach, describe, expect, it, vi } from "vitest";
import enUS from "@/locales/langs/en-US";
import zhCN from "@/locales/langs/zh-CN";
import {
  classifyDeliveryGovernanceError,
  clientTurnDraftFingerprint,
  clientTurnDraftFingerprintMatches,
  createClientTurnId,
  isDefinitePreDispatch4xx,
  type ClientTurnDraft,
} from "@/views/chat/utils/client-turn-id";

const baseDraft = (): ClientTurnDraft => ({
  parentRowId: 42,
  operation: "append",
  mode: "expert",
  selectedAgent: "KnowledgeAgent",
  query: "Find evidence",
  attachments: ["file_evidence"],
});

describe("client turn identity", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("creates opaque IDs with the documented shape and distinct values", () => {
    let sequence = 0;
    vi.stubGlobal("crypto", {
      randomUUID: () =>
        `00000000-0000-4000-8000-${String(sequence++).padStart(12, "0")}`,
    });

    const first = createClientTurnId();
    const second = createClientTurnId();

    expect(first).toMatch(/^turn-[A-Za-z0-9-]{16,64}$/);
    expect(second).toMatch(/^turn-[A-Za-z0-9-]{16,64}$/);
    expect(first).not.toBe(second);
  });

  it("uses secure random bytes when randomUUID is unavailable", () => {
    const actualCrypto = globalThis.crypto;
    if (!actualCrypto) throw new Error("test crypto is unavailable");
    const getRandomValues = vi.fn((bytes: Uint8Array) =>
      actualCrypto.getRandomValues(bytes)
    );
    vi.stubGlobal("crypto", { randomUUID: undefined, getRandomValues });

    const id = createClientTurnId();

    expect(id).toMatch(/^turn-[A-Za-z0-9-]{16,64}$/);
    expect(getRandomValues).toHaveBeenCalledTimes(1);
  });

  it("fingerprints identical structured drafts deterministically", () => {
    expect(clientTurnDraftFingerprint(baseDraft())).toBe(
      clientTurnDraftFingerprint(baseDraft())
    );
  });

  it("writes only the current turn fields and omits dataset description", () => {
    const fingerprint = JSON.parse(clientTurnDraftFingerprint(baseDraft()));

    expect(fingerprint).toEqual({
      parentRowId: 42,
      operation: "append",
      mode: "expert",
      selectedAgent: "KnowledgeAgent",
      query: "Find evidence",
      attachments: ["file_evidence"],
      interopMode: "off",
      interopTargets: [],
    });
    expect(fingerprint).not.toHaveProperty("datasetDescription");
  });

  it("normalizes interop controls into the fingerprint", () => {
    const implicitOff = clientTurnDraftFingerprint(baseDraft());
    const explicitOff = clientTurnDraftFingerprint({
      ...baseDraft(),
      interopMode: "off",
      interopTargets: ["mcp-peer"],
    });
    const delegated = JSON.parse(
      clientTurnDraftFingerprint({
        ...baseDraft(),
        interopMode: "auto",
        interopTargets: ["mcp-peer"],
      })
    );

    expect(explicitOff).toBe(implicitOff);
    expect(delegated.interopMode).toBe("auto");
    expect(delegated.interopTargets).toEqual(["mcp-peer"]);
  });

  it("changes when a normalized interop target changes", () => {
    expect(
      clientTurnDraftFingerprint({
        ...baseDraft(),
        interopMode: "auto",
        interopTargets: ["mcp-peer"],
      })
    ).not.toBe(
      clientTurnDraftFingerprint({
        ...baseDraft(),
        interopMode: "auto",
        interopTargets: ["mcp-other"],
      })
    );
  });

  it.each([
    ["parent row", { parentRowId: 43 }],
    ["operation", { operation: "replace" as const }],
    ["mode", { mode: "instant" as const }],
    ["selected agent", { selectedAgent: "DataAgent" }],
    ["query", { query: "Find different evidence" }],
    [
      "attachment order",
      {
        attachments: ["file_other", ...baseDraft().attachments],
      },
    ],
    [
      "asset reference",
      {
        attachments: ["file_different"],
      },
    ],
  ])("changes when %s changes", (_label, change) => {
    expect(clientTurnDraftFingerprint({ ...baseDraft(), ...change })).not.toBe(
      clientTurnDraftFingerprint(baseDraft())
    );
  });

  it("matches a pending draft across a temporary-to-server parent rekey", () => {
    const temporary = clientTurnDraftFingerprint({
      ...baseDraft(),
      parentRowId: 0,
    });
    const canonical = clientTurnDraftFingerprint({
      ...baseDraft(),
      parentRowId: 99,
    });

    expect(temporary).not.toBe(canonical);
    expect(clientTurnDraftFingerprintMatches(temporary, canonical)).toBe(true);
  });

  it("ignores a legacy dataset description during parent rekey comparison", () => {
    const temporary = JSON.parse(
      clientTurnDraftFingerprint({ ...baseDraft(), parentRowId: 0 })
    ) as Record<string, unknown>;
    temporary.datasetDescription = "Legacy dataset context";
    const canonical = clientTurnDraftFingerprint({
      ...baseDraft(),
      parentRowId: 99,
    });

    expect(
      clientTurnDraftFingerprintMatches(JSON.stringify(temporary), canonical)
    ).toBe(true);
  });

  it("does not match a rekeyed draft after the query changes", () => {
    const temporary = clientTurnDraftFingerprint({
      ...baseDraft(),
      parentRowId: 0,
    });
    const edited = clientTurnDraftFingerprint({
      ...baseDraft(),
      parentRowId: 99,
      query: "Find different evidence",
    });

    expect(clientTurnDraftFingerprintMatches(temporary, edited)).toBe(false);
  });

  it("does not relax an arbitrary persisted parent-row change", () => {
    expect(
      clientTurnDraftFingerprintMatches(
        clientTurnDraftFingerprint(baseDraft()),
        clientTurnDraftFingerprint({ ...baseDraft(), parentRowId: 99 })
      )
    ).toBe(false);
  });

  it.each([
    [400, true, { pre_dispatch: true }],
    [406, true, { pre_dispatch: true }],
    [422, true, { detail: { pre_dispatch: true } }],
    [409, false],
    [429, false],
    [504, false],
  ])("classifies HTTP %s as pre-dispatch=%s", (status, expected, marker) => {
    expect(
      isDefinitePreDispatch4xx({ response: { status, data: marker } })
    ).toBe(expected);
  });

  it("recognizes X-Phyto-Dispatch-State header marker for 406 and 422", () => {
    const headers = new Headers({ "X-Phyto-Dispatch-State": "not-started" });
    expect(
      isDefinitePreDispatch4xx({ response: { status: 406, headers } })
    ).toBe(true);
    expect(
      isDefinitePreDispatch4xx({ response: { status: 422, headers } })
    ).toBe(true);
  });

  it("does not infer pre-dispatch provenance from status alone", () => {
    expect(isDefinitePreDispatch4xx({ response: { status: 406 } })).toBe(false);
    expect(isDefinitePreDispatch4xx({ response: { status: 422 } })).toBe(false);
  });

  it.each([
    {
      name: "406 unsupported_delivery_contract",
      error: {
        response: {
          status: 406,
          data: {
            error_code: " UNSUPPORTED_DELIVERY_CONTRACT ",
            pre_dispatch: true,
          },
        },
      },
      expected: {
        status: 406,
        errorCode: "unsupported_delivery_contract",
        kind: "contract_mismatch",
        i18nKey: "chat.genomeDelivery.errors.unsupportedContract",
      },
    },
    {
      name: "406 without error_code falls back to contract_mismatch",
      error: {
        response: { status: 406, data: { pre_dispatch: true } },
      },
      expected: {
        status: 406,
        errorCode: null,
        kind: "contract_mismatch",
        i18nKey: "chat.genomeDelivery.errors.unsupportedContract",
      },
    },
    {
      name: "406 with non-allowlisted error_code strips code",
      error: {
        response: {
          status: 406,
          data: { error_code: "internal_secret", pre_dispatch: true },
        },
      },
      expected: {
        status: 406,
        errorCode: null,
        kind: "contract_mismatch",
        i18nKey: "chat.genomeDelivery.errors.unsupportedContract",
      },
    },
    {
      name: "422 delivery_control_conflict",
      error: {
        response: {
          status: 422,
          data: {
            error_code: "delivery_control_conflict",
            pre_dispatch: true,
          },
        },
      },
      expected: {
        status: 422,
        errorCode: "delivery_control_conflict",
        kind: "control_conflict",
        i18nKey: "chat.genomeDelivery.errors.controlConflict",
      },
    },
    {
      name: "422 delivery_control_clarification_required via detail.error_code",
      error: {
        response: {
          status: 422,
          data: {
            error_code: "",
            detail: {
              error_code: "delivery_control_clarification_required",
              pre_dispatch: true,
            },
          },
        },
      },
      expected: {
        status: 422,
        errorCode: "delivery_control_clarification_required",
        kind: "control_clarification_required",
        i18nKey: "chat.genomeDelivery.errors.controlClarificationRequired",
      },
    },
    {
      name: "422 unsupported_delivery_control via nested error.code",
      error: {
        response: {
          status: 422,
          data: {
            error: { code: "unsupported_delivery_control" },
            pre_dispatch: true,
          },
        },
      },
      expected: {
        status: 422,
        errorCode: "unsupported_delivery_control",
        kind: "governance_rejected",
        i18nKey: "chat.genomeDelivery.errors.unsupportedControl",
      },
    },
    {
      name: "422 forbidden_private_field",
      error: {
        response: {
          status: 422,
          data: {
            error_code: "forbidden_private_field",
            message: "owner_secret",
            pre_dispatch: true,
          },
        },
      },
      expected: {
        status: 422,
        errorCode: "forbidden_private_field",
        kind: "governance_rejected",
        i18nKey: "chat.genomeDelivery.errors.governanceRejected",
      },
    },
  ])("classifies governance error: $name", ({ error, expected }) => {
    const classified = classifyDeliveryGovernanceError(error);
    expect(classified).toEqual(expected);

    const keyParts = expected.i18nKey.split(".");
    const lookup = (bundle: unknown) =>
      keyParts.reduce<unknown>(
        (node, part) =>
          node && typeof node === "object"
            ? (node as Record<string, unknown>)[part]
            : undefined,
        bundle
      );
    const enCopy = lookup(enUS);
    const zhCopy = lookup(zhCN);
    expect(typeof enCopy).toBe("string");
    expect((enCopy as string).length).toBeGreaterThan(0);
    expect(typeof zhCopy).toBe("string");
    expect((zhCopy as string).length).toBeGreaterThan(0);
    expect(zhCopy as string).not.toMatch(/[\u4e00-\u9fff]\s+[\u4e00-\u9fff]/u);
  });

  it.each([
    ["bare 422", { response: { status: 422, data: { pre_dispatch: true } } }],
    [
      "non-allowlisted 422",
      {
        response: {
          status: 422,
          data: {
            error_code: "research_dataset_not_found",
            pre_dispatch: true,
          },
        },
      },
    ],
    [
      "status-mismatched 422",
      {
        response: {
          status: 422,
          data: { error_code: "unsupported_delivery_contract" },
        },
      },
    ],
    [
      "prototype key 422",
      { response: { status: 422, data: { error_code: "constructor" } } },
    ],
    [
      "400 with governance code",
      {
        response: {
          status: 400,
          data: { error_code: "delivery_control_conflict" },
        },
      },
    ],
    [
      "500 with governance code",
      {
        response: {
          status: 500,
          data: { error_code: "unsupported_delivery_contract" },
        },
      },
    ],
    ["plain error", new Error("network")],
    ["null", null],
  ])("returns null for non-governance error: %s", (_label, error) => {
    expect(classifyDeliveryGovernanceError(error)).toBeNull();
  });
});
