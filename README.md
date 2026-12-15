# Phytomni-Web

Phytomni-Web pairs a Vue 3 frontend (`apps/web/`) with a Go gateway
(`apps/server/`). The browser uses [the Go API](apps/server/API_DOC.md) under
`/api/v1`, including `/api/v1/auth` for login and registration.

- Chat sends go to `POST /api/v1/conversations/:id/messages`. Go persists
  each accepted turn and dispatches it to Phytomni-Bot. The browser follows
  [execution events](docs/reference/execution-runtime-v2.md#public-web-api)
  through Go, including after a reconnect.
- Resumable uploads use `/api/v1/files` for control requests. The browser
  transfers parts directly to the negotiated Bot upload origin using a
  short-lived capability. Neither Web Go nor the browser needs cloud keys.

## Prerequisites

### apps/server (Go API gateway)

- Go 1.23+ installed
- Port 8080 available

### apps/web (frontend)

- Node 26.x and npm 11.x
- Vite 8 browser floor: Chrome/Edge 111, Firefox 114, or Safari 16.4+

### Local checks

The full gate needs Python 3.12, ripgrep (`rg`), frontend dependencies and
a local `main` or `origin/main` reference for the range scan. Before running
`go test ./...` in `apps/server` or `make full` at the repository root, set
`PHYTOMNI_REPORT_FONT_DIR` to an authorized directory containing readable
`times.ttf`, `timesbd.ttf`, `timesi.ttf` and `timesbi.ttf`. See the
[font setup and test command](docs/deployment/configuration.md#report-font-tests).
Genuine-font tests require all four faces even though runtime PDF exports
can fall back when a face is unavailable.

## Installation & Setup

### Go gateway (apps/server)

Before starting Go, copy [the configuration example](apps/server/config/app.yml.example)
to `apps/server/config/app.yml` if it does not already exist. Set up the
development MySQL database and JWT secret, then review Redis and cron.
Configure `bot.base_url` and start a matching development Bot first. Web
checks the [V2 schema](docs/reference/execution-runtime-v2.md#required-web-schema-preflight)
and authenticates to Bot with the shared `PHYTOMNI_API_SERVICE_TOKEN`
before listening, even when the catalog check is disabled. On a **fresh
development database only**, initialize the tables with `go run main.go migrate all`
from `apps/server/`. For live Chat, configure the separate `bot.user_api_key`
and enable `bot.proxy_enabled`. Keep local credentials out of Git. See the
[configuration reference](docs/deployment/configuration.md).

```bash
cd apps/server
go run main.go          # serve (default action) — :8080
```

### Frontend (apps/web)

```bash
cd apps/web
npm ci
npm run dev -- --host 127.0.0.1
```

Without the host override, `npm run dev` binds to `0.0.0.0`.
See the [frontend guide](apps/web/README.md) for build and test commands.

The Vite dev server proxies only `/api/v1` to Go. Its target defaults to
`http://localhost:8080`; use `VITE_DEV_PROXY_API` in `apps/web/.env.dev` to
select a different development gateway.

## Port Configuration

| Service         | Port   | Description                           |
| :-------------- | :----- | :------------------------------------ |
| Go API gateway  | 8080   | Business API and chat under `/api/v1` |
| Vite dev server | varies | Frontend (`VITE_PORT`)                |

## Development

- In `apps/server/`, `gofmt -l .` must print **no paths**. Use `go vet ./...`,
  `go build` and `go test ./...` for focused Go checks.
- In `apps/web/`, `npm run build` includes type-checking. `npm run test:run`
  is a guarded one-shot run; `npm run coverage` also enforces thresholds.
  Raw scripts are diagnostics only.

### Local checks and Git hooks

Run these commands at the repository root. After cloning, opt into **both**
hooks with `./scripts/install_git_hooks.sh`. It sets `core.hooksPath` to
`.githooks` for this clone.

| Command          | Scope                                                                         |
| ---------------- | ----------------------------------------------------------------------------- |
| `make precommit` | Checks selected by staged paths, after the hook's separate staged secret scan |
| `make scoped`    | Local iteration: branch changes and working tree                              |
| `make prepush`   | Same scope as `make scoped`; not a release check                              |
| `make full`      | All six local gate groups (`./scripts/validate_web_local.sh`)                 |
| `make push`      | Runs `git push` with SSH keepalive; uses the hooks already configured         |

The installed pre-push hook runs `make full` by default. Only use
`PHYTOMNI_SCOPED_GATE=1` for local iteration, never for a release push.
The hook does not check the branch name; leave the override unset for releases.
Staged paths select checks, but tools can read unstaged edits. A deletion-only
diff can skip scoped checks.
See [gate details](CONTRIBUTING.md#the-local-gate) for scope and prerequisites.

[CI](.github/workflows/ci.yml) runs on pull requests and pushes to `main`
and `release/**`. A local pass does not prove remote CI, branch-protection
settings, Bot acceptance or deployment. For release-specific steps, see the
[deployment guide](docs/deployment/README.md).

## Troubleshooting

### Port already in use

```bash
# Find the process using port 8080
lsof -i :8080
# Or on Windows:
netstat -ano | findstr :8080
```

### Go dependency issues

Run `go mod verify` in `apps/server/` first. If module files need updating,
review any `go mod tidy` changes to `go.mod` and `go.sum` before committing.
