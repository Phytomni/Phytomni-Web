import { spawnSync } from "node:child_process";
import {
  chmodSync,
  closeSync,
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  symlinkSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, delimiter, resolve } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import {
  CONTRACT_DEEP_GENOME_MARKDOWN,
  CONTRACT_DEEP_GENOME_RESOURCES,
  REAL_DEEP_GENOME_MARKDOWN,
  REAL_DEEP_GENOME_REFERENCES,
  REAL_DEEP_GENOME_RESOURCES,
  SCIENTIFIC_FORMATTING_MARKDOWN,
  SCIENTIFIC_FORMATTING_REFERENCES,
} from "../../visual/research/fixture-data";

const WEB_ROOT = resolve(__dirname, "../../..");
const VIEW_SOURCE = readFileSync(
  resolve(WEB_ROOT, "src/views/deep-genome-agent/DeepGenomeAgentView.vue"),
  "utf8"
);
const VISUAL_FIXTURE_SOURCE = readFileSync(
  resolve(
    WEB_ROOT,
    "tests/visual/research/DeepGenomeArtifactVisualFixtureApp.vue"
  ),
  "utf8"
);
const FIXTURE_DATA_SOURCE = readFileSync(
  resolve(WEB_ROOT, "tests/visual/research/fixture-data.ts"),
  "utf8"
);
const FIXTURE_ENTRY_SOURCE = readFileSync(
  resolve(WEB_ROOT, "tests/visual/research/main.ts"),
  "utf8"
);
const CIF_READINESS_SOURCE = readFileSync(
  resolve(WEB_ROOT, "tests/visual/research/cif-readiness.ts"),
  "utf8"
);
const CAPTURE_RUNNER_PATH = resolve(
  WEB_ROOT,
  "tests/visual/research/capture-contract.sh"
);
const CAPTURE_RUNNER_SOURCE = readFileSync(CAPTURE_RUNNER_PATH, "utf8");
const CAPTURE_AGENT_BROWSER_HARNESS_PATH = resolve(
  WEB_ROOT,
  "tests/visual/research/capture-contract-agent-browser.mjs"
);
const SCIENTIFIC_CIF_SOURCE = readFileSync(
  resolve(WEB_ROOT, "src/components/scientific/ScientificCifViewer.vue"),
  "utf8"
);
const MARKDOWN_CSS_SOURCE = readFileSync(
  resolve(WEB_ROOT, "src/styles/markdown.css"),
  "utf8"
);

describe("Scientific formatting fixture host", () => {
  it("uses the original authorized CIF for the focused viewer lane", () => {
    expect(VISUAL_FIXTURE_SOURCE).toContain('params.get("case") === "cif"');
    expect(VISUAL_FIXTURE_SOURCE).toContain('resource.kind === "cif"');
    expect(VISUAL_FIXTURE_SOURCE).toContain(
      'DEEP_GENOME_CASE_MARKDOWN.split("\\n")'
    );
    expect(VISUAL_FIXTURE_SOURCE).toContain('kind: "cif-text"');
    expect(VISUAL_FIXTURE_SOURCE).toContain(
      'artifactRef.value?.download("pdf")'
    );
    expect(FIXTURE_ENTRY_SOURCE).toContain('fixtureCase === "cif"');
  });

  it("supplies the bounded artifact height required by the production shell", () => {
    expect(VISUAL_FIXTURE_SOURCE).toMatch(
      /\.deep-genome-visual-fixture > :deep\(\.deep-genome-artifact\)\s*\{\s*height: 100%;/
    );
  });

  it("allows the actual theme store to follow emulated system appearance", () => {
    expect(FIXTURE_ENTRY_SOURCE).toContain('params.get("theme") === "system"');
    expect(FIXTURE_ENTRY_SOURCE).toContain('"system"');
    expect(FIXTURE_ENTRY_SOURCE).toContain("useThemeStore().setTheme(theme)");
  });
});

const EXPECTED_MEDIA = [
  "Os01g0177400_tree.png",
  "LOC_Os01g08220_tissues.png",
  "LOC_Os01g08220_cultivars.png",
  "LOC_Os01g08220_treatments.png",
  "LOC_Os01g08220_genotypes.png",
  "Os01g0177400_umap.png",
  "Os01g0177400_violin_plot.png",
  "Os01g0177400_promoter_hap.png",
  "motif_all_logo.png",
  "Os01g0177400_6mA_smep.png",
  "Os01g0177400_smoc.png",
  "Os01t0177400-01_seed_101_sample_0.cif",
  "promoter_design.png",
  "psap_scores.png",
].sort();

const caseMediaPaths = Array.from(
  REAL_DEEP_GENOME_MARKDOWN.matchAll(
    /!\[[^\]]*\]\((\.\/\.out\/[^)]+\.(?:png|cif))\)/g
  ),
  (match) => match[1]
);

type CaptureHarnessOracleMode =
  "absent" | "non-function" | "failed-result" | "pass";

const captureHarnessRoots: string[] = [];

function gitBashPath(path: string): string {
  if (process.platform !== "win32") return path;
  const normalized = path.replaceAll("\\", "/");
  return normalized.replace(
    /^([A-Za-z]):/,
    (_, drive: string) => `/${drive.toLowerCase()}`
  );
}

function runCaptureHarness(oracleMode: CaptureHarnessOracleMode) {
  const harnessParent =
    process.platform === "win32"
      ? resolve(WEB_ROOT, ".codex-test-cache")
      : tmpdir();
  mkdirSync(harnessParent, { recursive: true });
  const harnessRoot = mkdtempSync(
    resolve(harnessParent, "phytomni-research-capture-")
  );
  captureHarnessRoots.push(harnessRoot);

  const binDir = resolve(harnessRoot, "bin");
  const visualDir = resolve(harnessRoot, "apps/web/tests/visual");
  const runner = resolve(visualDir, "research/capture-contract.sh");
  const matrix = resolve(
    harnessRoot,
    ".codex/evidence/frontend-v2/research-contract"
  );
  mkdirSync(resolve(visualDir, "research"), { recursive: true });
  copyFileSync(CAPTURE_RUNNER_PATH, runner);
  copyFileSync(
    resolve(WEB_ROOT, "tests/visual/new-evidence-run.sh"),
    resolve(visualDir, "new-evidence-run.sh")
  );
  mkdirSync(binDir);
  const harnessPath = resolve(binDir, "agent-browser");
  try {
    symlinkSync(CAPTURE_AGENT_BROWSER_HARNESS_PATH, harnessPath);
  } catch (error) {
    const code = (error as NodeJS.ErrnoException).code;
    if (process.platform !== "win32" || code !== "EPERM") throw error;
    copyFileSync(CAPTURE_AGENT_BROWSER_HARNESS_PATH, harnessPath);
    chmodSync(harnessPath, 0o755);
  }

  const stdoutPath = resolve(harnessRoot, "runner.stdout");
  const stderrPath = resolve(harnessRoot, "runner.stderr");
  const stdoutFd = openSync(stdoutPath, "w");
  const stderrFd = openSync(stderrPath, "w");
  const gitBash = resolve(
    process.env.ProgramFiles ?? "C:\\Program Files",
    "Git/bin/bash.exe"
  );
  const bashExecutable =
    process.platform === "win32" && existsSync(gitBash) ? gitBash : "bash";
  const result = spawnSync(bashExecutable, [gitBashPath(runner)], {
    cwd: harnessRoot,
    env: {
      PATH: `${binDir}${delimiter}${process.env.PATH ?? ""}`,
      PHYTOMNI_CAPTURE_HARNESS_ORACLE: oracleMode,
      PHYTOMNI_VISUAL_BASE_URL: "http://fixture.invalid/",
    },
    stdio: ["ignore", stdoutFd, stderrFd],
  });
  closeSync(stdoutFd);
  closeSync(stderrFd);
  if (result.status === null) {
    throw result.error ?? new Error("capture harness process did not exit");
  }

  const runs = readdirSync(matrix);
  expect(runs).toEqual([expect.stringMatching(/^run-[a-zA-Z0-9]{8}$/)]);
  const outputDir = resolve(matrix, runs[0]);
  const [announcement, ...errors] = readFileSync(stderrPath, "utf8").split(
    "\n"
  );
  expect(announcement).toBe(`Evidence directory: ${gitBashPath(outputDir)}`);
  return {
    status: result.status,
    stdout: readFileSync(stdoutPath, "utf8"),
    stderr: errors.join("\n"),
    screenshots: readdirSync(outputDir)
      .filter((name) => name.endsWith(".png"))
      .sort(),
  };
}

afterEach(() => {
  for (const harnessRoot of captureHarnessRoots.splice(0)) {
    rmSync(harnessRoot, { recursive: true, force: true });
  }
});

describe("Deep Genome real-content visual fixture", () => {
  it("uses the Os01g0177400 report body without a duplicated Reference section", () => {
    expect(REAL_DEEP_GENOME_MARKDOWN).toContain(
      "# Deep Genome Analysis of Os01g0177400"
    );
    expect(REAL_DEEP_GENOME_MARKDOWN).toContain("[document:5]");
    expect(REAL_DEEP_GENOME_MARKDOWN.match(/\[document:\d+\]/g)).toHaveLength(
      94
    );
    expect(REAL_DEEP_GENOME_MARKDOWN).not.toContain("## Reference:");
    expect(REAL_DEEP_GENOME_MARKDOWN).not.toContain(
      "[256] Physiological and Transcriptome Analyses"
    );
    expect(REAL_DEEP_GENOME_MARKDOWN).not.toContain("{{Promoter_");
    expect(REAL_DEEP_GENOME_MARKDOWN).not.toContain("/logo.png");
  });

  it("retains every original image and CIF marker", () => {
    expect(caseMediaPaths.map((path) => basename(path)).sort()).toEqual(
      EXPECTED_MEDIA
    );
    expect(caseMediaPaths.filter((path) => path.endsWith(".png"))).toHaveLength(
      13
    );
    expect(caseMediaPaths.filter((path) => path.endsWith(".cif"))).toHaveLength(
      1
    );
  });

  it("ships every referenced case asset as a non-empty public attachment", () => {
    for (const mediaPath of caseMediaPaths) {
      const publicPath = resolve(
        WEB_ROOT,
        "public/attachments",
        mediaPath.replace(/^\.\/\.out\//, "")
      );
      expect(existsSync(publicPath), publicPath).toBe(true);
      expect(statSync(publicPath).size, publicPath).toBeGreaterThan(10_000);
    }
  });

  it("derives all 256 evidence entries from the complete report", () => {
    expect(REAL_DEEP_GENOME_REFERENCES).toHaveLength(256);
    expect(
      REAL_DEEP_GENOME_REFERENCES.every(
        (reference) =>
          reference.citation?.runs.some((run) => run.text.trim()) === true
      )
    ).toBe(true);
    expect(
      REAL_DEEP_GENOME_REFERENCES.some((reference) => "file_id" in reference)
    ).toBe(false);
    expect(
      REAL_DEEP_GENOME_REFERENCES.at(-1)
        ?.citation?.runs.map((run) => run.text)
        .join("")
    ).toContain("Physiological and Transcriptome Analyses");
  });

  it("authorizes the real-case figures from public attachments", () => {
    expect(REAL_DEEP_GENOME_RESOURCES).toHaveLength(15);
    const media = REAL_DEEP_GENOME_RESOURCES.filter(
      (resource) => resource.kind !== "markdown"
    );
    expect(media).toHaveLength(14);
    expect(
      media.every(
        (resource) =>
          typeof resource.displayUrl === "string" &&
          resource.displayUrl.startsWith("/attachments/Os01g0177400/")
      )
    ).toBe(true);
    expect(
      REAL_DEEP_GENOME_RESOURCES.filter(
        (resource) => resource.kind === "markdown"
      )
    ).toEqual([
      {
        id: "deep-genome-case-protocol",
        name: "Os01g0177400_result-experiments.md",
        kind: "markdown",
        markdownHref: "./Os01g0177400_result-experiments.md",
      },
    ]);
    expect(VISUAL_FIXTURE_SOURCE).toContain("DEEP_GENOME_CASE_RESOURCES");
  });

  it("shares one production case source with the route and visual fixture", () => {
    expect(VIEW_SOURCE).toContain('from "./deep-genome-case"');
    expect(VIEW_SOURCE).not.toContain("const deepGenomeAgentResponse = `");
    expect(VISUAL_FIXTURE_SOURCE).toContain(
      'from "@/views/deep-genome-agent/deep-genome-case"'
    );
    expect(FIXTURE_DATA_SOURCE).toContain(
      'from "@/views/deep-genome-agent/deep-genome-case"'
    );
  });

  it("provides the deterministic shared-renderer contract fixture", () => {
    expect(CONTRACT_DEEP_GENOME_MARKDOWN).toContain("| Escaped pipe |");
    expect(CONTRACT_DEEP_GENOME_MARKDOWN).toContain("$$E = mc^2$$");
    expect(CONTRACT_DEEP_GENOME_MARKDOWN).toContain("<sup>[1-2]</sup>");
    expect(CONTRACT_DEEP_GENOME_MARKDOWN).toContain(
      "![Missing result](.out/missing-result.png)"
    );
    expect(CONTRACT_DEEP_GENOME_RESOURCES).toHaveLength(2);
    expect(VISUAL_FIXTURE_SOURCE).toContain('get("case") === "contract"');
    expect(VISUAL_FIXTURE_SOURCE).toContain(':resources="resources"');
  });

  it("exposes the shared scientific source and Go-normalized references only in the fixture", () => {
    expect(SCIENTIFIC_FORMATTING_MARKDOWN).toContain(
      "This is synthetic layout evidence, not a scientific report."
    );
    expect(SCIENTIFIC_FORMATTING_MARKDOWN).toContain("<sup>[2]</sup>");
    expect(SCIENTIFIC_FORMATTING_REFERENCES).toHaveLength(2);
    expect(
      SCIENTIFIC_FORMATTING_REFERENCES.map((row) =>
        row.citation?.runs
          .filter((run) => run.vertical)
          .map((run) => run.vertical)
      )
    ).toEqual([["subscript"], ["superscript"]]);
    expect(VISUAL_FIXTURE_SOURCE).toContain('get("case") === "scientific"');
    expect(VISUAL_FIXTURE_SOURCE).toContain(':references="references"');
    expect(FIXTURE_ENTRY_SOURCE).toContain('fixtureCase === "scientific"');
  });

  it("serves the authorized visual fixture image from a browser-safe URL", () => {
    const figure = CONTRACT_DEEP_GENOME_RESOURCES.find(
      ({ kind }) => kind === "image"
    );
    expect(figure?.displayUrl).toContain("authorized-figure.svg");
    expect(figure?.displayUrl).not.toMatch(/^data:/);
  });

  it("locks the bounded visual oracle and capture matrix", () => {
    expect(FIXTURE_ENTRY_SOURCE).toContain(
      "assertScientificMarkdownVisualContract"
    );
    expect(FIXTURE_ENTRY_SOURCE).toContain("getComputedStyle(paragraph).color");
    expect(FIXTURE_ENTRY_SOURCE).toContain("--phy-color-fill-subtle");
    expect(FIXTURE_ENTRY_SOURCE).toContain("--phy-color-bg-elevated");
    expect(FIXTURE_ENTRY_SOURCE).toContain("contrastRatio");
    expect(FIXTURE_ENTRY_SOURCE).toContain("opaqueBackground");
    expect(FIXTURE_ENTRY_SOURCE).toContain(
      "__scientificMarkdownHostileImageExecuted"
    );
    expect(FIXTURE_ENTRY_SOURCE).toContain("VISUAL_READINESS_TIMEOUT_MS");
    expect(FIXTURE_ENTRY_SOURCE).toContain("hasReadyCifViewers(");
    expect(CIF_READINESS_SOURCE).toContain("scientificCifReady");
    expect(SCIENTIFIC_CIF_SOURCE).toContain("data-scientific-cif-ready");
    expect(FIXTURE_ENTRY_SOURCE).toContain("canvas.offsetParent !== viewer");
    expect(FIXTURE_ENTRY_SOURCE).toContain(
      "imageUrl.origin !== window.location.origin"
    );
    expect(FIXTURE_ENTRY_SOURCE).toContain(
      "document.documentElement.scrollWidth"
    );
    expect(CAPTURE_RUNNER_SOURCE).toContain("1440 900");
    expect(CAPTURE_RUNNER_SOURCE).toContain("390 844");
    expect(CAPTURE_RUNNER_SOURCE).toContain("for theme in light dark");
    expect(CAPTURE_RUNNER_SOURCE).toContain("dataset.fixtureReady === 'true'");
    expect(CAPTURE_RUNNER_SOURCE).toContain("new-evidence-run.sh");
  });

  describe("capture runner fail-closed behavior", () => {
    it.each([
      ["absent", "scientific Markdown visual contract: oracle unavailable"],
      [
        "non-function",
        "scientific Markdown visual contract: oracle unavailable",
      ],
      [
        "failed-result",
        "scientific Markdown visual contract: oracle did not pass",
      ],
    ] as const)(
      "rejects the %s oracle before screenshot capture",
      (oracleMode, expectedError) => {
        const result = runCaptureHarness(oracleMode);

        expect(result.status).toBe(1);
        expect(result.stdout).toBe("");
        expect(result.stderr).toBe(`Evaluation error: ${expectedError}\n`);
        expect(result.screenshots).toEqual([]);
      }
    );

    it("records screenshots after an explicit passing oracle", () => {
      const result = runCaptureHarness("pass");

      expect(result.status).toBe(0);
      expect(result.stderr).toBe("");
      expect(result.screenshots).toEqual([
        "research-contract__1440x900__dark.png",
        "research-contract__1440x900__light.png",
        "research-contract__390x844__dark.png",
        "research-contract__390x844__light.png",
      ]);
    }, 20_000);
  });

  it("keeps XMarkdown foreground in the shared skin and CIF geometry in its component", () => {
    const xMarkdownBlock = MARKDOWN_CSS_SOURCE.match(
      /\.phy-markdown \.elx-xmarkdown-container\s*\{([^}]*)\}/
    )?.[1];
    const cifBlock = SCIENTIFIC_CIF_SOURCE.match(
      /\.scientific-cif-block__host :deep\(\.scientific-cif-viewer\)\s*\{([^}]*)\}/
    )?.[1];
    expect(xMarkdownBlock).toContain("color: inherit;");
    expect(cifBlock).toContain("position: relative;");
    expect(cifBlock).toContain(
      "height: clamp(min(280px, 60dvh), 62cqi, min(920px, 76dvh));"
    );
    expect(MARKDOWN_CSS_SOURCE).not.toContain(".scientific-cif-viewer");
    expect(MARKDOWN_CSS_SOURCE).toMatch(
      /\.elx-xmarkdown-container tbody tr:nth-child\(2n\)\s*\{[^}]*background-color: var\(--phy-color-bg-elevated\);/
    );
    expect(SCIENTIFIC_CIF_SOURCE).toMatch(
      /\.scientific-cif-viewer > canvas\)\s*\{[^}]*max-width: 100%;[^}]*max-height: 100%;/
    );
  });
});
