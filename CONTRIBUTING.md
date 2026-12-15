# Contributing to Phytomni-Web

This guide covers local checks, testing, commits and dependency policy.
See the [README](README.md) for setup and the [docs index](docs/README.md)
for architecture and deployment references.

## Repository shape

A polyglot monorepo with **two independently-runnable subprojects** and no
top-level application manifest. Run Go and npm commands in their respective
subprojects and `make` targets at the repository root.

| Path           | Stack                                    | Role                             |
| -------------- | ---------------------------------------- | -------------------------------- |
| `apps/web/`    | Vue 3 + Vite + TypeScript + Element Plus | Frontend SPA                     |
| `apps/server/` | Go 1.23 + Gin + GORM (MySQL) + Viper     | Business API + chat relay to Bot |

## The local gate

Follow the [setup and gate prerequisites](README.md#local-checks), including
`npm ci` in `apps/web/` and the [report fonts](docs/deployment/configuration.md#report-font-tests).
Run the following from the repository root:

```bash
./scripts/install_git_hooks.sh   # once per clone: enable pre-commit and pre-push
make precommit                    # checks selected by staged paths
make scoped                       # local iteration over the changed range
make prepush                      # same scope as make scoped
make full                         # complete gate: ./scripts/validate_web_local.sh
```

- **Pre-commit:** the hook scans staged content with
  `python3 scripts/scan_secrets.py --staged`, then runs `make precommit`.
  The latter selects staged paths, but tools can read the working tree.
  Review partially staged files separately.
- **Range checks:** `make scoped` and `make prepush` compare HEAD with
  `@{upstream}`, falling back to the merge base with `main` or `origin/main`.
  They also consider staged, unstaged and non-ignored untracked files.
  Staged and range checks select added, copied, modified and renamed paths;
  a deletion-only diff can be skipped. Policy changes can trigger the full gate.
- **Pre-push:** the installed hook runs `make full` when the override is unset
  or empty. `PHYTOMNI_SCOPED_GATE=1` selects `make prepush` for local iteration
  only. Other nonempty values fail. Never use the override for a release.
  `make push` invokes `git push` with SSH keepalive. It does not install hooks,
  create a release or deploy the application.

The [full gate](scripts/validate_web_local.sh) runs these
[checks](scripts/gates/) in six groups. G8–G10 are unused.

| Check   | What it enforces                                                           |
| ------- | -------------------------------------------------------------------------- |
| `G-1`   | Changed and untracked files, full-tree and main-to-HEAD range secret scans |
| `G0`    | Unstaged and staged `git diff --check`                                     |
| `G-0`   | Static-analysis registry and ledger reconciliation                         |
| `G1`    | TypeScript diagnostic reconciliation                                       |
| `G2.1`  | Read-only Prettier check (`npm run format:check`)                          |
| `G2`    | ESLint diagnostic reconciliation (`npm run lint`)                          |
| `G3`    | `npm run build`: application type-check and guarded Vite build             |
| `G4.1`  | Go directive and configuration reconciliation                              |
| `G4`    | `go mod verify` and `go mod tidy`; no unstaged module-file diff            |
| `G5`    | `gofmt -l .` must print no paths                                           |
| `G6`    | `go vet ./...`                                                             |
| `G7`    | Build the Go service and run Staticcheck                                   |
| `G7.5`  | `go test ./...` and `go test -race ./...` in the full gate and CI          |
| `G11`   | `SET_LOGIN_STATUS` definition and caller restrictions                      |
| `G12`   | `npm run coverage`: guarded Vitest run and coverage thresholds             |
| `G13`   | Selected i18n patterns checked against the allowlist                       |
| `G14`   | Static frontend visual contract, not a browser or human review             |
| `G15`   | A2UI activation-readiness contract                                         |
| `G16`   | Offline Bot/Web compatibility contract                                     |
| `G16.1` | Pinned public-agent catalog drift check                                    |
| `G17`   | Offline activation evidence matrix                                         |

The full gate also checks repository files, shell scripts, hooks and workflows.
G4 can rewrite `go.mod` and `go.sum`. Inspect any diff before retrying.
Raw frontend scripts are diagnostic only; `npm run format:write` rewrites
files. A local pass cannot confirm remote checks, branch-protection settings,
Bot-owner acceptance, staging/live behavior or operations sign-off.

### CI job names and required-check recommendation

[CI](.github/workflows/ci.yml) runs on pull requests and pushes to `main`
and `release/**`. Each status name corresponds to one gate group:

| Job status         | Gate group                                                  |
| ------------------ | ----------------------------------------------------------- |
| `hygiene`          | repository hygiene and secret scanning                      |
| `frontend-static`  | TypeScript, formatting, and ESLint reconciliation           |
| `frontend-runtime` | frontend build, tests, and coverage                         |
| `server-static`    | Go module, format, vet, and build checks                    |
| `server-runtime`   | Go tests, including the race-enabled path                   |
| `contracts`        | repository, i18n, visual, A2UI, and compatibility contracts |

When branch protection is configured, the recommended required checks are all
six exact status names above. This checkout does not assert that GitHub branch
protection, required-check settings, or CODEOWNERS rules are currently active;
verify those external settings separately.

### Tool versions, cache, and rollback

The supported local and CI baselines are Python 3.12, Node 26, and Go 1.23.
Frontend dependencies are installed with `npm ci`; Go dependencies are verified
by the server gate. Repository-downloaded quality tools are pinned and checksum
verified: ShellCheck `0.10.0`, shfmt `v3.10.0`, actionlint `v1.7.4`, and
Staticcheck `2025.1.1`.

The runner cache defaults to `.cache/phytomni/<tool>-<version>/<platform>` and
can be relocated with `QUALITY_RUNNER_CACHE_ROOT`. `QUALITY_RUNNER_OFFLINE=1`
fails closed when an exact PATH or cache binary is unavailable; a mismatched
PATH or cached version is never silently accepted. A tool upgrade must change
the pinned metadata, asset checksum, contract tests, and this documentation in
one review. If the upgraded gate is not acceptable, restore the prior pinned
runner metadata and cache key instead of substituting an unpinned binary.

The normal static-analysis gate is the exact reconciliation check. The dormant
final-audit mode is opt-in and intentionally stricter:
`python3 scripts/check_static_analysis_exemptions.py --closure`. It evaluates
all six candidate collectors, requires an explicitly disabled temporary-policy
flag, and accepts only non-empty exact structural authorizations with no stale,
unregistered, duplicate, expired, or pending candidate records. When present,
`.codex/specs/static-analysis-approval-candidates.md` is treated as pending
evidence until its decisions are resolved; this mode is expected to remain
blocked while the current approval packet and temporary records are open.

## Testing

- **`apps/web`** uses **vitest**. `npm run coverage` is the enforcing gate (G12);
  a green `npm run test:run` does **not** enforce thresholds. Name specs
  `*.spec.ts` or `*.test.ts` under `apps/web/tests/unit/` or
  `apps/web/tests/component/`. [Vitest](apps/web/vitest.config.mts) does not
  collect specs placed alongside modules in `src/`.
- **`apps/server`** uses `go test ./...` (gated as G7.5). Name tests `*_test.go`.
  DB tests run on **in-memory SQLite**, never MySQL — open `glebarez/sqlite` and
  hand-write a minimal `CREATE TABLE` (do **not** `AutoMigrate` the GORM models;
  their `type:enum` tags break SQLite AutoMigrate). Mirror the `setupTestDB`
  helpers already in `service/api_service/`.

## Commit convention

Subjects follow the `<emoji> Category: Capitalized imperative` form with a
**required** `- ` bullet body (first bullet = the gap/why, then what the change
does). English only; **no** `Co-Authored-By` trailer; **no** local plan/phase
tokens in commit messages or source.

```text
📝 Docs: Add contributing, security, and style guides

- The team-level conventions lived only in the gitignored CLAUDE.md, so
  contributors and CI could not see them.
- Extract the shareable subset into tracked CONTRIBUTING/SECURITY/STYLE files.
```

Common categories: `✨ Add`, `🐛 Fix`, `📝 Docs`, `🧪 Tests`, `♻️ Reorg`,
`🎨 Style`. See [STYLE.md](STYLE.md) for the full vocabulary and the
single-language policy, and the [CHANGELOG](CHANGELOG.md) for how releases are
grouped.

## Pull requests

Describe the changed area, list the verification commands you ran, link issues,
and attach screenshots for UI changes. Report local and remote CI results
separately.

## Dependency policy

Before adding a dependency, explain in the PR why it is needed, whether an
existing alternative exists, its license, maintenance activity, security risk,
and its size/performance impact. Do not add large dependencies casually.

## Security-sensitive changes

Auth, permissions, user-data read/write, DB schema, audit logging, and external
integrations are high-risk. Follow [SECURITY.md](SECURITY.md) and never weaken
a test to pass the gate. Report vulnerabilities privately, not as a public issue.
