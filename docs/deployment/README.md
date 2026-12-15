# Phytomni Web — deployment & operations docs

## Choose the upgrade by the running version

Verify the deployed version, SHA and schema before choosing a procedure.
A branch name or an entry under `Unreleased` in the
[changelog](../../CHANGELOG.md) is not a deployed version.

| Running → target   | Procedure                                                                                                 |
| ------------------ | --------------------------------------------------------------------------------------------------------- |
| `0.1.2` → `0.1.3`  | [Upgrade runbook](upgrading.md), including the projection migration                                       |
| `0.1.3` → `0.1.4`  | [Upgrade addendum](history/upgrade-0.1.3-to-0.1.4.md), including Bot, storage and proxy preflight         |
| Already on `0.1.4` | Do not replay earlier migrations. Use the target release's reviewed instructions for any further upgrade. |

Older cutovers and rollback notes are listed below. If a prerequisite is
missing, stop and review the matching earlier procedure with operations.
Use the [configuration reference](configuration.md) and [operations runbook](operations.md)
at the deployed tag for release-specific behavior.

For the **unreleased V2 runtime**, review the [schema preflight](../reference/execution-runtime-v2.md#required-web-schema-preflight)
and [deployment order](operations.md#13-unified-execution-runtime-v2).
The earlier upgrade procedures do not provision V2.

## Build and release checks

From a clean checkout of the reviewed SHA, follow the
[local prerequisites](../../README.md#local-checks). For `0.1.4`, run
`npm ci` in `apps/web/`, then `make full` at the repository root. The full
gate includes `npm run build` and tests both subprojects. Its temporary
Go build is a check, not a release binary.

Use a Go binary and complete frontend `dist/` from the **same reviewed SHA**.
Publish the frontend atomically as described in the [addendum](history/upgrade-0.1.3-to-0.1.4.md#deploy-and-smoke).
`make push` only pushes Git refs. Neither a push nor a local pass replaces
CI, Bot readiness, operator approval or live smoke checks.

## Release → cutover map

| Version     | Date       | Headline                                                                                                                     | Cutover doc                                                                      |
| ----------- | ---------- | ---------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| **`0.1.4`** | 2026-09-25 | Research input, report delivery, citation/document rendering, Chat cases, compatibility hardening, and G13–G17 release gates | [`history/upgrade-0.1.3-to-0.1.4.md`](history/upgrade-0.1.3-to-0.1.4.md)         |
| **`0.1.3`** | 2026-07-18 | Web experience convergence, A2UI lifecycle, Bot projection compatibility, interop controls, G14–G17 gates                    | [`upgrading.md`](upgrading.md)                                                   |
| **`0.1.2`** | 2026-07-06 | i18n, Instant/Expert (dark), SSE streaming (dark), gene obsfs, backend hardening                                             | [`history/upgrade-0.1.1-to-0.1.2.md`](history/upgrade-0.1.1-to-0.1.2.md)         |
| **`0.1.1`** | 2026-06-27 | `apps/` layout, `/api/v1`, Redis subsystem, auth hardening                                                                   | [`history/repo-reorg-cutover.md`](history/repo-reorg-cutover.md) _(applied)_     |
| baseline    | earlier    | Python→Go/Bot migration, bcrypt, first-login gate                                                                            | [`history/python-to-go-cutover.md`](history/python-to-go-cutover.md) _(applied)_ |

## Conventions (all deployment docs)

- **Secrets are placeholders** (`<JWT_SECRET>`, `<DB_PASSWORD>`, …) — substituted
  out-of-band on the server. Never commit or paste real values.
- **(verify on-server)** marks facts that live only on the production host
  (`/root/...` paths, DB host, TLS cert paths) — confirm in place.
- Destructive steps (DDL, flag flips, service teardown) are **operator-only** and
  run by ops on the production host, never from the repo or by an agent.
