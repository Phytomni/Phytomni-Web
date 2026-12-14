"""Characterize the production Vite configuration before typing its plugins."""

from __future__ import annotations

import json
import re
from pathlib import Path

import pytest

pytestmark = pytest.mark.unit

REPO_ROOT = Path(__file__).resolve().parents[2]
WEB_ROOT = REPO_ROOT / "apps" / "web"
PLUGIN_ROOT = WEB_ROOT / "vite" / "plugins"
CHECKPOINT = (
    REPO_ROOT
    / ".codex"
    / "specs"
    / "2026-07-24-frontend-toolchain-vite5-checkpoint.md"
)


def _read(path: Path) -> str:
    return path.read_text(encoding="utf-8")


def test_vite_plugin_modules_are_typed_and_keep_the_ordered_pipeline() -> None:
    plugin_index = _read(PLUGIN_ROOT / "index.ts")

    assert "import vue from \"@vitejs/plugin-vue\";" in plugin_index
    assert "import vueJsx from \"@vitejs/plugin-vue-jsx\";" in plugin_index
    assert "createAutoImport" in plugin_index
    assert "createCompression" in plugin_index
    assert re.search(
        r"vue\(\).*vueJsx\(\).*createAutoImport\(\)",
        plugin_index,
        flags=re.DOTALL,
    )
    assert "if (isBuild) vitePlugins.push(...createCompression(viteEnv));" in plugin_index


def test_plugin_factories_preserve_runtime_contracts() -> None:
    package = json.loads((WEB_ROOT / "package.json").read_text(encoding="utf-8"))
    auto_import = _read(PLUGIN_ROOT / "auto-import.ts")
    compression = _read(PLUGIN_ROOT / "compression.ts")

    assert package["devDependencies"]["npm-run-all2"] == "9.0.2"
    assert "npm-run-all" not in package["devDependencies"]
    assert package["devDependencies"]["unplugin-auto-import"] == "21.0.0"
    assert package["scripts"]["build"] == "run-p type-check build-only"
    assert package["scripts"]["build-only:raw"] == "vite build --mode production"
    assert (
        package["scripts"]["build-only"]
        == "node scripts/quality/run-with-warning-oracle.mjs build"
    )
    assert package["scripts"]["test:run:raw"] == "vitest run"
    assert (
        package["scripts"]["test:run"]
        == "npm run test:warning-oracle && node scripts/quality/run-with-warning-oracle.mjs test"
    )
    assert package["scripts"]["coverage:raw"] == "vitest run --coverage"
    assert (
        package["scripts"]["coverage"]
        == "npm run test:warning-oracle && node scripts/quality/run-with-warning-oracle.mjs coverage"
    )
    assert (
        package["scripts"]["test:warning-oracle"]
        == "node --test --test-isolation=none scripts/quality/framework-warning-oracle.test.mjs"
    )
    assert 'imports: ["vue", "vue-router", "pinia"]' in auto_import
    assert "dts: false" in auto_import
    assert "PluginOption" in auto_import
    assert "as Plugin" not in auto_import
    assert package["devDependencies"]["vite-plugin-compression2"] == "2.5.3"
    assert "vite-plugin-compression" not in package["devDependencies"]
    assert 'import { compression } from "vite-plugin-compression2";' in compression
    assert "export function parseCompressionAlgorithms" in compression
    assert '(value ?? "")' in compression
    assert '.split(",")' in compression
    assert 'requested.has("gzip")' in compression
    assert 'requested.has("brotli")' in compression
    assert "deleteOriginalAssets: false" in compression


def test_unused_vite_plugins_and_fake_scss_package_are_absent() -> None:
    package = json.loads((WEB_ROOT / "package.json").read_text(encoding="utf-8"))
    plugin_index = _read(PLUGIN_ROOT / "index.ts")

    assert "createSetupExtend" not in plugin_index
    assert "createSvgIcon" not in plugin_index
    assert "vite-plugin-vue-setup-extend" not in package["devDependencies"]
    assert "vite-plugin-svg-icons" not in package["devDependencies"]
    assert "scss" not in package["devDependencies"]
    assert not (PLUGIN_ROOT / "setup-extend.ts").exists()
    assert not (PLUGIN_ROOT / "svg-icon.ts").exists()


def test_vite_config_keeps_proxy_alias_and_chunk_contracts() -> None:
    config = _read(WEB_ROOT / "vite.config.mts")

    assert 'import createVitePlugins from "./vite/plugins";' in config
    assert 'const devProxyApi = env.VITE_DEV_PROXY_API || "http://localhost:8080";' in config
    assert '"/api/v1"' in config
    assert 'includes("text/event-stream")' in config
    assert "setNoDelay" in config
    assert '"@": fileURLToPath(new URL("./src", import.meta.url))' in config
    assert "rolldownOptions:" in config
    assert "codeSplitting:" in config
    assert 'name: "vue-i18n"' in config


def test_vite8_toolchain_keeps_supported_versions_without_legacy_sass_api() -> None:
    package = json.loads((WEB_ROOT / "package.json").read_text(encoding="utf-8"))
    vite_config = _read(WEB_ROOT / "vite.config.mts")

    expected_versions = {
        "vite": "8.1.5",
        "vitest": "4.1.10",
        "@vitest/coverage-v8": "4.1.10",
        "@vue/test-utils": "2.4.11",
        "happy-dom": "20.11.1",
        "@vitejs/plugin-vue": "6.0.8",
        "@vitejs/plugin-vue-jsx": "5.1.6",
        "sass": "1.101.7",
    }
    for name, version in expected_versions.items():
        assert package["devDependencies"][name] == version
    assert "preprocessorOptions" not in vite_config
    assert 'api: "modern"' not in vite_config


def test_vitest_coverage_contract_is_explicit_and_thresholds_are_stable() -> None:
    config = _read(WEB_ROOT / "vitest.config.mts")
    coverage = config[config.index("coverage: {") : config.index("thresholds:")]
    thresholds_start = config.index("thresholds: {")
    thresholds_end = config.index("\n      },", thresholds_start)
    thresholds = config[thresholds_start:thresholds_end]

    expected_include = {
        "src/utils/auth-redirect.ts",
        "src/utils/auth.ts",
        "src/utils/pending-chat.ts",
        "src/utils/network-error.ts",
        "src/utils/sanitize-markup.ts",
        "src/utils/image-viewer.ts",
        "src/locales/lazy.ts",
        "src/locales/datetime-formats.ts",
        "src/locales/format-display-date.ts",
        "src/components/LangSwitch.vue",
        "src/components/PiiWatermark.vue",
        "src/components/ChatModeSelector.vue",
        "src/permission.ts",
        "src/views/forgot-password/ForgotPasswordView.vue",
        "src/utils/citation-presentation.ts",
        "src/utils/scientific-markdown/inline-formatting.ts",
        "src/utils/reference-renderer.ts",
        "src/views/chat/utils/message-parse.ts",
        "src/views/chat/composables/useChatHistoryGroups.ts",
        "src/views/chat/composables/useSidebarResponsive.ts",
        "src/views/chat/composables/useReactions.ts",
        "src/views/chat/composables/useAgentImages.ts",
        "src/views/chat/composables/useComposer.ts",
        "src/views/chat/utils/agentProgress.ts",
        "src/views/chat/streaming/aguiEvents.ts",
        "src/views/chat/streaming/eventReducer.ts",
        "src/views/chat/components/blocks/MarkdownBlock.vue",
        "src/views/chat/streaming/blockRegistry.ts",
        "src/views/chat/streaming/a2uiParse.ts",
        "src/views/chat/streaming/a2uiAction.ts",
        "src/views/chat/streaming/sendBranch.ts",
        "src/views/chat/composables/useStreamMessage.ts",
        "src/stores/actionObserver.ts",
        "src/styles/tokens.ts",
        "src/router/webHistory.ts",
        "src/components/ScientificMarkdown.vue",
        "src/components/scientific/ScientificRenderBoundary.vue",
        "src/utils/scientific-markdown/citations.ts",
        "src/utils/scientific-markdown/headings.ts",
        "src/utils/scientific-markdown/resources.ts",
        "src/components/research/artifact-overflow.ts",
        "src/views/chat/utils/artifact-chrome.ts",
    }
    configured = set(re.findall(r'"(src/[^"\n]+)"', coverage))
    missing = sorted(path for path in configured if not (WEB_ROOT / path).is_file())
    assert not missing, f"Missing coverage targets: {missing}"
    assert configured == expected_include
    assert "thresholdAutoUpdate" not in config
    assert "autoUpdate: false" in thresholds
    assert "lines: 80" in config
    assert "functions: 80" in config
    assert "statements: 80" in config
    assert "branches: 75" in config


def test_compiler_projects_use_bundler_resolution_without_suppression() -> None:
    package = json.loads((WEB_ROOT / "package.json").read_text(encoding="utf-8"))
    application = json.loads((WEB_ROOT / "tsconfig.json").read_text(encoding="utf-8"))
    config = json.loads(
        (WEB_ROOT / "tsconfig.config.json").read_text(encoding="utf-8")
    )

    expected_versions = {
        "typescript": "6.0.3",
        "vue-tsc": "3.3.8",
        "@types/node": "26.1.1",
        "@vue/tsconfig": "0.9.1",
        "@types/babel__core": "7.20.5",
    }
    for name, version in expected_versions.items():
        assert package["devDependencies"][name] == version

    for project in (application, config):
        options = project["compilerOptions"]
        assert options["moduleResolution"] == "Bundler"
        assert "baseUrl" not in options
        assert "ignoreDeprecations" not in options
    assert application["compilerOptions"]["paths"] == {"@/*": ["./src/*"]}
    assert config["compilerOptions"]["composite"] is True
    assert config["compilerOptions"]["incremental"] is True


def test_vite8_checkpoint_is_explicitly_diagnostic_and_evidence_backed() -> None:
    checkpoint = _read(CHECKPOINT)

    assert "Diagnostic only — not releasable" in checkpoint
    assert "Vite | `8.1.5`" in checkpoint
    assert "Vite 8.1.5 transformed 2,410 modules" in checkpoint
    assert "all 35 configured coverage files" in checkpoint
    assert "VITE_BUILD_COMPRESS=gzip,brotli npm run build" in checkpoint
    assert "3dmol" in checkpoint


def test_application_typecheck_uses_the_target_esnext_library() -> None:
    config = json.loads(
        (WEB_ROOT / "tsconfig.json").read_text(encoding="utf-8")
    )
    config_project = json.loads(
        (WEB_ROOT / "tsconfig.config.json").read_text(encoding="utf-8")
    )

    assert "ESNext" in config["compilerOptions"]["lib"]
    assert "vite" not in config["include"]
    assert "vite/**/*.ts" in config_project["include"]


def test_vite8_config_uses_direct_vite_and_supported_code_splitting() -> None:
    package = json.loads((WEB_ROOT / "package.json").read_text(encoding="utf-8"))
    lock = json.loads((WEB_ROOT / "package-lock.json").read_text(encoding="utf-8"))
    config = _read(WEB_ROOT / "vite.config.mts")

    assert package["devDependencies"]["vite"] == "8.1.5"
    assert "overrides" not in package
    vite_lock = lock["packages"]["node_modules/vite"]
    assert vite_lock.get("name", "vite") == "vite"
    assert vite_lock["version"] == "8.1.5"
    assert "node_modules/rolldown-vite" not in lock["packages"]
    assert 'target: ["chrome111", "edge111", "firefox114", "safari16.4"]' in config
    assert "rolldownOptions:" in config
    assert "codeSplitting:" in config
    assert "advancedChunks" not in config
    assert "manualChunks" not in config
    assert "rollupOptions" not in config
    assert 'name: "vue-i18n"' in config
    assert "preprocessorOptions" not in config
    assert 'api: "modern"' not in config
