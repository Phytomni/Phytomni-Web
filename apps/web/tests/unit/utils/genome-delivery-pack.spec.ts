import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
  GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS,
  decodeGenomeDeliveryView,
} from "@/utils/genome-delivery";

const HEAD_DIR = resolve(
  __dirname,
  "../../../../server/external/bot/testdata/head"
);
const PACK_DIR = resolve(HEAD_DIR, "genome-delivery/v1");
const LOCK_PATH = resolve(HEAD_DIR, "genome-delivery-v1.lock.json");
const SOURCE_PATH = resolve(HEAD_DIR, "genome-delivery-v1.SOURCE");
const PINNED_DEF_SHA = "64d70e03808ee2e2666337cbd6fe3b8d1647efa0";
const PINNED_MANIFEST_SHA256 =
  "08463121fb3f4542856463bd22464dfd207271f11f6f31404bb59c14b843be33";

function sha256Hex(buf: Buffer): string {
  return createHash("sha256").update(buf).digest("hex");
}

function collectObjectKeys(
  value: unknown,
  out = new Set<string>()
): Set<string> {
  if (Array.isArray(value)) {
    for (const item of value) collectObjectKeys(item, out);
    return out;
  }
  if (value && typeof value === "object") {
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      out.add(k);
      collectObjectKeys(v, out);
    }
  }
  return out;
}

describe("vendored genome-delivery/v1 contract pack", () => {
  it("matches pinned Bot commit SHA, lock file, SOURCE, and MANIFEST.sha256 (11/11)", () => {
    const lock = JSON.parse(readFileSync(LOCK_PATH, "utf8")) as {
      repo: string;
      pack_path: string;
      def_sha: string;
      manifest_sha256: string;
    };
    expect(lock).toEqual({
      repo: "Phytomni-Bot",
      pack_path: "docs/contracts/genome-delivery/v1",
      def_sha: PINNED_DEF_SHA,
      manifest_sha256: PINNED_MANIFEST_SHA256,
    });

    const source = readFileSync(SOURCE_PATH, "utf8");
    expect(source).toContain(`def_sha: ${PINNED_DEF_SHA}`);
    expect(source).toContain(`manifest_sha256: ${PINNED_MANIFEST_SHA256}`);

    const manifestBuf = readFileSync(resolve(PACK_DIR, "MANIFEST.sha256"));
    expect(sha256Hex(manifestBuf)).toBe(PINNED_MANIFEST_SHA256);

    const lines = manifestBuf.toString("utf8").trim().split(/\r?\n/u);
    expect(lines).toHaveLength(11);
    for (const line of lines) {
      const [wantHash, relPath] = line.trim().split(/\s+/u);
      const fileBuf = readFileSync(resolve(PACK_DIR, relPath));
      expect(sha256Hex(fileBuf), relPath).toBe(wantHash);
    }
  });

  it.each([
    {
      file: "outsider_denied.json",
      mode: "v2",
      authorized: false,
      complete: false,
      reusable: false,
      canControl: false,
    },
    {
      file: "delegated_file_only.json",
      mode: "v2",
      authorized: true,
      complete: false,
      reusable: false,
      canControl: false,
    },
    {
      file: "bot_ready_not_web_success.json",
      mode: "v2",
      authorized: true,
      complete: false,
      reusable: false,
      canControl: true,
    },
    {
      file: "partial_formal_with_late_supplement.json",
      mode: "v2",
      authorized: true,
      complete: false,
      reusable: false,
      canControl: true,
    },
    {
      file: "post_delivery_key_evidence_correction.json",
      mode: "v2",
      authorized: true,
      complete: true,
      reusable: false,
      canControl: true,
    },
    {
      file: "legacy_pre_isolation_readonly.json",
      mode: "v2",
      authorized: true,
      complete: true,
      reusable: false,
      canControl: true,
    },
    {
      file: "unconfirmed_consumer_downgraded.json",
      mode: "legacy_readonly",
      authorized: true,
      complete: false,
      reusable: false,
      canControl: false,
    },
  ])(
    "decodes canonical fixture $file with zero forbidden private keys",
    ({ file, mode, authorized, complete, reusable, canControl }) => {
      const parsed: unknown = JSON.parse(
        readFileSync(resolve(PACK_DIR, "fixtures", file), "utf8")
      );
      const keys = collectObjectKeys(parsed);
      for (const forbidden of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
        expect(keys.has(forbidden), `${file} leaked ${forbidden}`).toBe(false);
      }

      const decoded = decodeGenomeDeliveryView(parsed);
      expect(decoded.ok, decoded.ok ? "" : decoded.reason).toBe(true);
      if (!decoded.ok) return;
      expect(decoded.value.contract_mode).toBe(mode);
      expect(decoded.value.authorized).toBe(authorized);
      expect(decoded.value.complete).toBe(complete);
      expect(decoded.value.reusable).toBe(reusable);
      if (decoded.value.contract_mode === "v2") {
        expect(decoded.value.can_control).toBe(canControl);
      }
    }
  );

  it("decodes dual_cutoff_replay pre_cutoff and post_cutoff views cleanly", () => {
    const replay = JSON.parse(
      readFileSync(
        resolve(PACK_DIR, "fixtures/dual_cutoff_replay.json"),
        "utf8"
      )
    ) as { pre_cutoff: unknown[]; post_cutoff: unknown[] };
    expect(replay.pre_cutoff.length).toBeGreaterThan(0);
    expect(replay.post_cutoff.length).toBeGreaterThan(0);
    for (const view of [...replay.pre_cutoff, ...replay.post_cutoff]) {
      const decoded = decodeGenomeDeliveryView(view);
      expect(decoded.ok, decoded.ok ? "" : decoded.reason).toBe(true);
    }
  });

  it("replays all 11 R5xR6 cross-scenarios and every companion view", () => {
    const suite = JSON.parse(
      readFileSync(resolve(PACK_DIR, "fixtures/r5_r6_cross_cases.json"), "utf8")
    ) as {
      scenario_count: number;
      scenarios: Array<{
        id: string;
        delivery_view: unknown;
        companions: Record<string, unknown>;
        expected: Record<string, unknown>;
      }>;
    };

    expect(suite.scenario_count).toBe(11);
    expect(suite.scenarios).toHaveLength(11);

    const allKeys = collectObjectKeys(suite);
    for (const forbidden of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
      expect(allKeys.has(forbidden), `r5_r6 leaked ${forbidden}`).toBe(false);
    }

    for (const scenario of suite.scenarios) {
      const primary = decodeGenomeDeliveryView(scenario.delivery_view);
      expect(
        primary.ok,
        `${scenario.id} primary: ${primary.ok ? "" : primary.reason}`
      ).toBe(true);
      if (!primary.ok || primary.value.contract_mode !== "v2") continue;

      if (typeof scenario.expected.primary_complete === "boolean") {
        expect(primary.value.complete, scenario.id).toBe(
          scenario.expected.primary_complete
        );
      }
      if (typeof scenario.expected.primary_reusable === "boolean") {
        expect(primary.value.reusable, scenario.id).toBe(
          scenario.expected.primary_reusable
        );
      }
      if (typeof scenario.expected.primary_delivery_axis === "string") {
        expect(primary.value.axes.delivery, scenario.id).toBe(
          scenario.expected.primary_delivery_axis
        );
      }
      if (typeof scenario.expected.primary_service_axis === "string") {
        expect(primary.value.axes.service, scenario.id).toBe(
          scenario.expected.primary_service_axis
        );
      }
      if (typeof scenario.expected.primary_reuse_axis === "string") {
        expect(primary.value.axes.reuse, scenario.id).toBe(
          scenario.expected.primary_reuse_axis
        );
      }

      for (const [compName, compView] of Object.entries(scenario.companions)) {
        const compDecoded = decodeGenomeDeliveryView(compView);
        expect(
          compDecoded.ok,
          `${scenario.id}/${compName}: ${compDecoded.ok ? "" : compDecoded.reason}`
        ).toBe(true);
      }
    }
  });

  it.each(["polling", "stream", "reconnect", "download"] as const)(
    "enforces outsider and delegated_file boundaries on %s surface",
    (surface) => {
      const outsider = JSON.parse(
        readFileSync(resolve(PACK_DIR, "fixtures/outsider_denied.json"), "utf8")
      ) as Record<string, unknown>;
      outsider.surface = surface;
      expect(decodeGenomeDeliveryView(outsider).ok).toBe(true);
      expect(
        decodeGenomeDeliveryView({
          ...outsider,
          can_control: true,
        }).ok
      ).toBe(false);

      const delegated = JSON.parse(
        readFileSync(
          resolve(PACK_DIR, "fixtures/delegated_file_only.json"),
          "utf8"
        )
      ) as Record<string, unknown>;
      delegated.surface = surface;
      expect(decodeGenomeDeliveryView(delegated).ok).toBe(true);
      expect(
        decodeGenomeDeliveryView({
          ...delegated,
          can_control: true,
        }).ok
      ).toBe(false);
    }
  );
});
