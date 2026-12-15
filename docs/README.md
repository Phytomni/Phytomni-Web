# Phytomni-Web documentation

Repo-level documentation for the Phytomni-Web monorepo. Subproject-internal docs
live with their code (see [Where docs live](#where-docs-live) below).

## What is this repo?

The two subprojects have separate build commands. The root Makefile runs
repository-wide checks, including both builds.

| Path           | Stack                                            | Port                   | Role                                                |
| -------------- | ------------------------------------------------ | ---------------------- | --------------------------------------------------- |
| `apps/web/`    | Vue 3 + Vite + TypeScript + Element Plus + Pinia | Vite dev (`VITE_PORT`) | Frontend SPA                                        |
| `apps/server/` | Go 1.23 + Gin + GORM (MySQL) + Viper             | 8080                   | Business/data API (`/api/v1/*`) + chat relay to Bot |

Go serves the business API, relays chat to **Phytomni-Bot**, and is the sole
MySQL writer (`phytomni` database). Uploads use Go for session control and a
browser-reachable Bot origin for data transfer. See the [root README](../README.md)
for build and run instructions.

## Documentation map

| I want to…                                          | Read                                                                                           |
| --------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| **Deploy / upgrade production**                     | [`deployment/README.md`](deployment/README.md) — routes by version                             |
| **Upgrade a `0.1.2` prod to `0.1.3`**               | [`deployment/upgrading.md`](deployment/upgrading.md)                                           |
| **Upgrade a `0.1.3` prod to `0.1.4`**               | [`deployment/history/upgrade-0.1.3-to-0.1.4.md`](deployment/history/upgrade-0.1.3-to-0.1.4.md) |
| See the full release history                        | [`../CHANGELOG.md`](../CHANGELOG.md)                                                           |
| Understand repository quality gates                 | [`../README.md`](../README.md) and [`../CONTRIBUTING.md`](../CONTRIBUTING.md)                  |
| Look up a Go API endpoint                           | [`../apps/server/API_DOC.md`](../apps/server/API_DOC.md)                                       |
| Follow a V2 turn from admission through recovery    | [Execution runtime V2](reference/execution-runtime-v2.md)                                      |
| Understand the parallel-chat frontend state model   | [`../apps/web/docs/parallel-chat-state.md`](../apps/web/docs/parallel-chat-state.md)           |
| Run / write frontend tests                          | [`../apps/web/tests/README.md`](../apps/web/tests/README.md)                                   |
| Maintain the frontend visual system / run visual QA | [`frontend-design-system.md`](frontend-design-system.md)                                       |
| Read a design proposal / ADR                        | [`design/`](design/) — forward-looking, not-yet-implemented work                               |

## Where docs live

This repo places docs by **scope**, not by author:

- **`docs/`** (here) — repo-level, cross-subproject: deployment/ops (which touch
  frontend + backend + DB + nginx together), forward-looking design/ADRs
  ([`design/`](design/)), and this index.
- **`apps/server/`** — Go-API-specific: [`API_DOC.md`](../apps/server/API_DOC.md).
  See [CONTRIBUTING.md](../CONTRIBUTING.md) for development and testing conventions.
- **`apps/web/`** — frontend-specific: [`README.md`](../apps/web/README.md),
  [`docs/parallel-chat-state.md`](../apps/web/docs/parallel-chat-state.md),
  [`docs/pages.md`](../apps/web/docs/pages.md),
  [`tests/README.md`](../apps/web/tests/README.md) — co-located with the code
  they describe.

**Rule of thumb for new docs:** if it spans both subprojects (or is ops-facing),
put it under `docs/`. If it describes one subproject's internals, co-locate it
with that subproject.

Quality-gate policy is public contributor guidance in the repository root. Keep
generated ledgers and local approval packets in their designated working-set
locations; do not add local governance notes under `docs/development/`.
