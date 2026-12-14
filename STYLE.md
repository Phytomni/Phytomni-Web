# Phytomni-Web Style Guide

This guide defines the shared style for code, tests and documentation.
Use [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow and
[SECURITY.md](SECURITY.md) for security guidance. Local agent instructions
supplement these tracked guides; contributors do not need them to run checks.

## Languages and formatting

- **`apps/web`** — TypeScript and Vue SFCs under `apps/web/src/`. Keep `@/`
  imports (`@/` maps to `apps/web/src/`). Let ESLint + Prettier normalize
  formatting; do not hand-format.
- **`apps/server`** — Go 1.23. Format with `gofmt` (gate check G5). Keep package
  names short and lowercase; the package log alias is `rxLog` (`rxLog.Sugar()`).
- **Python** (scripts) — PEP 8, `snake_case`.

## Single-language policy

Comments, string literals, console/log output, tests, docs, and config/CI/script
text are **English**. Chinese is confined to approved localized content and
documented exceptions:

- `apps/web/src/locales/langs/zh-CN.ts` and
  `apps/server/common/i18n/locales/zh-CN.toml` **values** (the localized UI copy).
- Chinese legal bodies in `apps/web/src/legal/*.zh-CN.md`.
- The ICP filing identifier, the `中文` language label and agent display names
  in `constants/agents.ts`.
- Existing demo and bibliographic content, the historical attachment marker
  in [message parsing](apps/web/src/views/chat/utils/message-parse.ts),
  [localized UI assertions](apps/web/tests/component/ForgotPassword.spec.ts)
  and the [UTF-8 decoding fixture](scripts/tests/test_scan_secrets.py).

Route Vue display copy through i18n. [G13](scripts/check_i18n.py) checks
selected CJK and message patterns in frontend Vue/TypeScript and Go
`gin.H` message literals against allowlists. It does not scan Markdown or
enforce the entire language policy. Review other copy manually.

## Naming

- Vue components: `PascalCase.vue`. Composables: `useThing.ts`. Views live under
  `apps/web/src/views/<feature>/`.
- Go: exported identifiers `PascalCase`, unexported `camelCase`; error sentinels
  are `ErrThing` wrapped with `fmt.Errorf("%w …", …)` so callers can `errors.Is`.
- Tests: `*.spec.ts` / `*.test.ts` (frontend), `*_test.go` (Go).

## Adding a Go endpoint

Follow the existing layering top-to-bottom: `http/router` → `http/handler` →
`service/api_service` → `model` (GORM tables) / external integrations. Define the
model in `model/`, business logic in `service/`, the handler in `http/handler/`,
and wire the route in `http/router/`. Cross-cutting code lives in `middleware/`,
`common/`, and `utils/`.

## Adding per-chat UI state

The chat surface keeps every dialogue's state in a single `chatStates` map keyed
by `dialogueId`. **Never add a top-level `ref` for per-chat state** — add a field
to the `chatStates` record and expose it through a `computed` proxy. See
[`apps/web/docs/parallel-chat-state.md`](apps/web/docs/parallel-chat-state.md).

## Commit convention

Subjects are `<emoji> Category: Capitalized imperative` with a **required** `- `
bullet body — first bullet the gap/why, then what changed. English only, **no**
`Co-Authored-By` trailer, **no** local plan/phase/task tokens in messages or
source comments.

| Emoji | Category | Use for                                      |
| ----- | -------- | -------------------------------------------- |
| ✨    | `Add`    | New capability                               |
| 🐛    | `Fix`    | Bug fix                                      |
| 📝    | `Docs`   | Documentation                                |
| 🧪    | `Tests`  | Test-only changes                            |
| ♻️    | `Reorg`  | Behavior-preserving rename/move/refactor     |
| 🎨    | `Style`  | Formatting / re-wrap with no behavior change |

See [CONTRIBUTING.md](CONTRIBUTING.md) for the setup and gate, and the
[CHANGELOG](CHANGELOG.md) for how commits are grouped into releases.

## Quality-gate and suppression policy

- Use the Makefile entrypoint that matches the scope of the change; the
  complete gate is `make full`, and the pre-push hook defaults to it.
- A native mechanism (an inline directive, config exclusion, or tool flag) is
  not approval. Every live mechanism must have one exact registry and ledger
  identity; family-wide or directory-wide allowances are not acceptable.
- Remove a mechanism when doing so is non-degrading. Retain it only when the
  reverse probe demonstrates a concrete quality, security, correctness, or
  resource-safety regression and the exact target remains under human review.
- Coverage is the independent G12 threshold and is unchanged by static-analysis
  governance. Bot, operations, and deployment code are outside this scope.

## Change discipline

Prefer the smallest viable change; do not perform unrelated refactors or
reformat adjacent code. Every changed line should trace to the task. Only remove
dead code your change orphans. Judge the risk level before starting: auth,
user-data, DB-schema, audit, and production-config changes are high-risk and
require a plan, explicit approval and a test strategy before editing.
See [security-sensitive changes](CONTRIBUTING.md#security-sensitive-changes).
