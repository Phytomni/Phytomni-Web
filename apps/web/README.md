# Phytomni Web frontend

This is the Vue 3 frontend for Phytomni Web. The supported build and test
toolchain is Node 26.x/npm 11.x with Vite 8, Vitest 4, TypeScript 6.0.3, and
vue-tsc 3.3.8. Production assets target Chrome/Edge 111, Firefox 114, and
Safari 16.4 or newer.

## Recommended IDE Setup

[VSCode](https://code.visualstudio.com/) + [Volar](https://marketplace.visualstudio.com/items?itemName=Vue.volar) (and disable Vetur) + [TypeScript Vue Plugin (Volar)](https://marketplace.visualstudio.com/items?itemName=Vue.vscode-typescript-vue-plugin).

## Type Support for `.vue` Imports in TS

TypeScript cannot handle type information for `.vue` imports by default, so we replace the `tsc` CLI with `vue-tsc` for type checking. In editors, we need [TypeScript Vue Plugin (Volar)](https://marketplace.visualstudio.com/items?itemName=Vue.vscode-typescript-vue-plugin) to make the TypeScript language service aware of `.vue` types.

If the standalone TypeScript plugin doesn't feel fast enough to you, Volar has also implemented a [Take Over Mode](https://github.com/johnsoncodehk/volar/discussions/471#discussioncomment-1361669) that is more performant. You can enable it by the following steps:

1. Disable the built-in TypeScript Extension
   1. Run `Extensions: Show Built-in Extensions` from VSCode's command palette
   2. Find `TypeScript and JavaScript Language Features`, right click and select `Disable (Workspace)`
2. Reload the VSCode window by running `Developer: Reload Window` from the command palette.

## Customize configuration

See [Vite Configuration Reference](https://vitejs.dev/config/).

## Project Setup

Run these commands from `apps/web/`. Use `npm ci` to install the locked
dependencies for a clean checkout, CI or release build.

### Development

```sh
npm ci
npm run dev -- --host 127.0.0.1
```

Plain `npm run dev` uses dev mode and binds to `0.0.0.0` in
[vite.config.mts](vite.config.mts). `npm run dev:prod` selects production
mode; check the configured API target before using it.

### Build and verification

```sh
npm run build       # application type-check and guarded Vite build into dist/
npm run lint        # read-only ESLint reconciliation
npm run format:check
npm run test:run    # guarded one-shot tests without coverage
npm run coverage    # guarded tests with the G12 thresholds
```

`npm run type-check` runs `vue-tsc --noEmit` for the application. It is
already part of `npm run build` and does not check the visual fixtures.
See [test discovery and coverage](tests/README.md) and the
[Chat fixture instructions](tests/visual/chat/README.md).

The guarded build and test commands fail on the [configured warning patterns](scripts/quality/framework-warning-oracle.mjs)
for Vue, intlify, Sass and Vite, not on every bundler warning.
`build-only:raw`, `test:run:raw`, `coverage:raw` and `lint:raw` are diagnostics,
not release checks. `npm run format:write` rewrites the configured source
and test files; it is not a read-only check.

For the repository gate, follow the [prerequisites](../../README.md#local-checks)
and run `make full` (`./scripts/validate_web_local.sh`) at the repository root.

## Parallel conversations

Choose **Start New** in the sidebar to start a conversation. You can switch to
another dialogue while a reply is in progress. Each dialogue keeps its own
draft, attachments and live transcript while its state is retained.

For implementation and regression tests, see [parallel chat state](docs/parallel-chat-state.md).
