/// <reference types="vitest" />
import { defineConfig } from "vitest/config";
import vue from "@vitejs/plugin-vue";
import vueJsx from "@vitejs/plugin-vue-jsx";
import { fileURLToPath } from "node:url";

// Standalone vitest config — does NOT mergeConfig() vite.config.mts because
// the project's vite.config exports a callback (defineConfig(({mode, command})
// => ...)), which mergeConfig() refuses. We replay the bits tests actually
// need: the vue + vue-jsx plugins (for .vue SFC parsing) and the @/ alias.
// Build-only plugins (auto-import, svg-icon, compression) are intentionally
// omitted — tests should not depend on them.
export default defineConfig({
  plugins: [vue(), vueJsx()],
  test: {
    globals: true,
    environment: "happy-dom",
    // Formula accessibility depends on real styles, not just the rendered markup.
    css: { include: [/\/katex\/dist\/katex\.min\.css$/] },
    setupFiles: ["./tests/setup.ts"],
    include: [
      "tests/unit/**/*.{test,spec}.ts",
      "tests/component/**/*.{test,spec}.ts",
    ],
    coverage: {
      provider: "v8",
      reporter: ["text", "json", "html"],
      // Aggregate thresholds apply to this curated subset, not every spec target.
      // Keep entries in sync with scripts/tests/test_vite_config_contract.py.
      include: [
        "src/utils/auth-redirect.ts",
        "src/utils/auth.ts",
        "src/utils/pending-chat.ts",
        "src/utils/network-error.ts",
        "src/utils/sanitize-markup.ts",
        "src/utils/scientific-markdown/citations.ts",
        "src/utils/scientific-markdown/headings.ts",
        "src/utils/scientific-markdown/resources.ts",
        "src/utils/image-viewer.ts",
        "src/locales/lazy.ts",
        "src/locales/datetime-formats.ts",
        "src/locales/format-display-date.ts",
        "src/components/LangSwitch.vue",
        "src/components/PiiWatermark.vue",
        "src/components/ChatModeSelector.vue",
        "src/components/ScientificMarkdown.vue",
        "src/components/scientific/ScientificRenderBoundary.vue",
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
        "src/views/chat/utils/artifact-chrome.ts",
        "src/components/research/artifact-overflow.ts",
      ],
      thresholds: {
        autoUpdate: false,
        lines: 80,
        functions: 80,
        statements: 80,
        branches: 75,
      },
    },
  },
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  // XMarkdown's installed ESM entry imports package CSS. Keep the package in
  // Vite's SSR transform pipeline instead of handing CSS to Node's loader.
  ssr: {
    noExternal: ["vue-element-plus-x"],
  },
});
