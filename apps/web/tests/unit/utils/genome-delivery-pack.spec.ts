import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
  GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS,
  decodeGenomeDeliveryView,
  mentionsForbiddenGenomeDeliveryKey,
} from "@/utils/genome-delivery";

const HEAD_DIR = resolve(
  __dirname,
  "../../../../server/external/bot/testdata/head"
);
const PACK_DIR = resolve(HEAD_DIR, "genome-delivery/v1");
const LOCK_PATH = resolve(HEAD_DIR, "genome-delivery-v1.lock.json");
const SOURCE_PATH = resolve(HEAD_DIR, "genome-delivery-v1.SOURCE");
const PINNED_DEF_SHA = "6e101fed2e440a1e54badf4f6257000bbbdcdf3e";
const PINNED_MANIFEST_SHA256 =
  "bdf3daeae19ba60351b42d52dfa830db3b9bbeed3c4e5ab7191860e0befd2959";
const PINNED_EMPIRICAL_PROBE_DIGEST =
  "06930f267f56d5afd1717dae5a22ea0eae246f71ad56414cd00a9a60036c5c06";
const PINNED_LIVE_ACCEPTANCE_DIGEST =
  "5bff8556640ce7a4ae9e134c7dd57114c1cb6fcd46e4c98da575c99152512cef";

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

  it("locks delivery.json deployment_profiles contract invariants for full_hard_isolated and three_repo_enforced", () => {
    const doc = JSON.parse(
      readFileSync(resolve(PACK_DIR, "delivery.json"), "utf8")
    ) as {
      sign_off_status: Record<string, string>;
      deployment_profiles: {
        default_profile: string;
        supported_profiles: string[];
        full_hard_isolated: {
          a20_hard_isolation_status: string;
          platform_enforcement: string;
          full_hard_isolated_release_allowed: boolean;
          requires_signoffs: string[];
        };
        three_repo_enforced: {
          a20_hard_isolation_status: string;
          a20_three_repo_delivery_status: string;
          full_hard_isolated_release_allowed: boolean;
          three_repo_release_allowed: boolean;
          platform_enforcement: string;
          empirical_probe_digest: string;
          live_acceptance_digest: string;
          continuation_strategy: string;
          analysis_time_unit: string;
          stop_reserve_seconds_min: number;
          residual_risks_acknowledged: boolean;
          residual_risks: string[];
          sign_off_status: Record<string, string>;
          requires_signoffs: string[];
        };
      };
    };

    const keys = collectObjectKeys(doc);
    for (const forbidden of GENOME_DELIVERY_FORBIDDEN_PRIVATE_KEYS) {
      expect(keys.has(forbidden), `delivery.json leaked ${forbidden}`).toBe(
        false
      );
    }

    expect(doc.sign_off_status).toEqual({
      web_consumer: "signed",
      manuscript_consumer: "signed",
      platform_enforcement: "unverified",
      release_owner: "pending_signoff",
    });

    const profiles = doc.deployment_profiles;
    expect(profiles.default_profile).toBe("legacy");
    expect(profiles.supported_profiles).toEqual([
      "legacy",
      "three_repo_enforced",
      "full_hard_isolated",
    ]);

    // full_hard_isolated stays strictly unverified and closed.
    expect(profiles.full_hard_isolated).toEqual({
      a20_hard_isolation_status: "unverified",
      platform_enforcement: "unverified",
      full_hard_isolated_release_allowed: false,
      requires_signoffs: [
        "web_consumer",
        "manuscript_consumer",
        "ops_owner",
        "platform_owner",
      ],
    });

    // three_repo_enforced pins probe and live acceptance digests, records
    // three-party signoff, and never falsifies hard isolation.
    const threeRepo = profiles.three_repo_enforced;
    expect(threeRepo.a20_hard_isolation_status).toBe("unverified");
    expect(threeRepo.a20_three_repo_delivery_status).toBe("verified");
    expect(threeRepo.full_hard_isolated_release_allowed).toBe(false);
    expect(threeRepo.three_repo_release_allowed).toBe(true);
    expect(threeRepo.platform_enforcement).toBe("empirically_probed_partial");
    expect(threeRepo.empirical_probe_digest).toBe(
      PINNED_EMPIRICAL_PROBE_DIGEST
    );
    expect(threeRepo.live_acceptance_digest).toBe(
      PINNED_LIVE_ACCEPTANCE_DIGEST
    );
    expect(threeRepo.continuation_strategy).toBe("fresh_start_artifact_seeded");
    expect(threeRepo.analysis_time_unit).toBe("minutes");
    expect(threeRepo.stop_reserve_seconds_min).toBe(60);
    expect(threeRepo.residual_risks_acknowledged).toBe(true);
    expect(threeRepo.sign_off_status).toEqual({
      web_consumer: "signed",
      manuscript_consumer: "signed",
      release_owner: "signed",
    });
    expect(threeRepo.requires_signoffs).toEqual([
      "web_consumer",
      "manuscript_consumer",
      "release_owner",
    ]);
    expect(threeRepo.residual_risks).toEqual(
      expect.arrayContaining([
        "logical_subdir_shared_pvc",
        "unsupported_frozen_ga_load_round",
        "platform_backfill_10s_window",
        "pfs_no_worm",
      ])
    );
    for (const risk of threeRepo.residual_risks) {
      expect(mentionsForbiddenGenomeDeliveryKey(risk), risk).toBe(false);
    }

    const ownerFixture = JSON.parse(
      readFileSync(
        resolve(PACK_DIR, "fixtures/partial_formal_with_late_supplement.json"),
        "utf8"
      )
    ) as Record<string, unknown>;
    const decoded = decodeGenomeDeliveryView({
      ...ownerFixture,
      deployment_profile: "three_repo_enforced",
      residual_risks: threeRepo.residual_risks,
    });
    expect(decoded.ok, decoded.ok ? "" : decoded.reason).toBe(true);
    if (decoded.ok && decoded.value.contract_mode === "v2") {
      expect(decoded.value.deployment_profile).toBe("three_repo_enforced");
      expect(decoded.value.residual_risks).toEqual(threeRepo.residual_risks);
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
      expect(
        decodeGenomeDeliveryView({
          ...outsider,
          deployment_profile: "three_repo_enforced",
          residual_risks: ["logical_subdir_shared_pvc"],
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
