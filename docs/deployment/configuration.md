# Configuration reference (`app.yml` + environment)

This reference describes **the current checkout**, including changes marked
**Unreleased** in the [changelog](../../CHANGELOG.md#unreleased). For a deployed
release, consult the configuration example and reference at its Git tag.
Choose [upgrade instructions](README.md) by the version already running.

The `0.1.4` Research input extension adds `bot.max_query_chars` and requires an
operator-managed storage/proxy preflight. Preserve the existing dark-launch
defaults and use the release-specific upgrade procedure for deployment steps.

Config is loaded by Viper from `apps/server/config/app.yml` (copy from
`app.yml.example`; git-ignored, keep it out of VCS and not world-readable).
Secrets are placeholders — substitute real values out-of-band on the server.

## Target topology & ports

| Component                      | Port               | Role                                                                        |
| ------------------------------ | ------------------ | --------------------------------------------------------------------------- |
| nginx                          | `:443` (TLS)       | TLS termination + reverse proxy by path + serves the SPA                    |
| Go service (`phytomni-server`) | `:8080`            | `/api/v1/*` + retained alias `/query/analyst/update_log`. Sole MySQL writer |
| Bot                            | `:8000` (internal) | Go relays chat here; deployed by the Bot team                               |
| MySQL                          | `:3306`            | `phytomni` database                                                         |
| Redis                          | `:6379`            | Token revocation + rate limit + OBS listing cache (all fail-open)           |

## Secret injection from the environment (optional)

Three secrets can be injected from the environment instead of `app.yml`, for
12-factor / secret-manager delivery. **When the env var is unset or empty, the
`app.yml` value wins** — leaving the environment untouched (or setting an empty
string) keeps file-based config. Only a **non-empty** env value overrides the file.

| Env var                      | Overrides                             | Mechanism                                                               |
| ---------------------------- | ------------------------------------- | ----------------------------------------------------------------------- |
| `PHYTOMNI_JWT_SECRET`        | `jwt.secret_key`                      | explicit non-empty `os.Getenv`                                          |
| `PHYTOMNI_DB_DSN`            | the `db.<key>.dsn`                    | explicit `os.Getenv`                                                    |
| `PHYTOMNI_REDIS_PASSWORD`    | `redis.clients.<name>.password`       | explicit `os.Getenv`                                                    |
| `PHYTOMNI_API_SERVICE_TOKEN` | Web↔Bot V2 execution service identity | explicit non-empty `os.Getenv`; set to the same secret in both services |

## `app.yml` blocks

### `db` — MySQL (critical)

```yaml
db:
  phytomni-server: # connection-registry key (must match)
    dialect: mysql
    dsn: "<DB_USER>:<DB_PASSWORD>@tcp(<PROD_DB_HOST>:3306)/phytomni?charset=utf8mb4&parseTime=True&loc=Local"
```

The `phytomni` database and its unprefixed-plural tables must exist before boot
(created by the `0.1.1` cutover — see [`history/repo-reorg-cutover.md`](history/repo-reorg-cutover.md) §5).

### `jwt` — token signing (critical)

```yaml
jwt:
  secret_key: "<JWT_SECRET>" # e.g. openssl rand -hex 32
```

Verification is pinned to HS256 (`0.1.3`). Keep the secret stable across
deploys so issued tokens stay valid. Overridable via `PHYTOMNI_JWT_SECRET`.

### `document_export.font_dir` — academic cited-report fonts

```yaml
document_export:
  font_dir: "/opt/phytomni/report-fonts"
```

This server-side-only directory supplies the four genuine Times New Roman
faces required by cited PDF exports:

- `times.ttf` — regular
- `timesbd.ttf` — bold
- `timesi.ttf` — italic
- `timesbi.ttf` — bold italic

Operations is responsible for obtaining these files from an authorized source,
retaining the applicable provenance and license records, and keeping the font
binaries outside the repository. The service does not download fonts or
silently substitute Times-Roman, DejaVu, the embedded CJK face, or another
serif font. The existing embedded CJK face remains available only for script
coverage when Times New Roman lacks a glyph.

The directory is read and validated on the first cited PDF request, then its
success or failure is cached until process restart. A missing, malformed,
misidentified, duplicate-role, or non-embeddable face causes that cited PDF
export to fail with a controlled error; it does not block service startup or
ordinary Chat exports. Resource changes therefore require a service restart.
The browser cannot supply or override the directory or font bytes.

For each face, the loader checks embedding rights on the bytes it read, writes
those exact bytes to an owner-only (`0600`) temporary validation snapshot, and
runs the path-only font metadata parser against that snapshot. The loader
closes its snapshot writer before parsing and removes the snapshot pathname on
success, parser error, or parser panic; it never reopens the mutable source path
for metadata parsing. This temporary validation copy is not a bundled or
distributed font resource.

DOCX output specifies Times New Roman by family name and does not embed these
files. Any environment used for Word-compatible visual acceptance must install
the same authorized family separately.

For local Go tests that exercise genuine font loading, point the process-only
test resource variable at an authorized directory:

```bash
PHYTOMNI_REPORT_FONT_DIR=/path/to/authorized/fonts \
  GOCACHE=/tmp/phytomni-review-export-go \
  go test ./common/document_format/mdoc -run 'TestFont' -count=1
```

`PHYTOMNI_REPORT_FONT_DIR` is only a test input; it does not override the
runtime `document_export.font_dir` setting. Genuine-font tests fail when this
resource is absent or invalid rather than skipping or substituting another
font.

The Ubuntu 22.04 `server-runtime` CI job provisions its test fonts through
[`ttf-mscorefonts-installer` version `3.8ubuntu2`](https://packages.ubuntu.com/jammy/ttf-mscorefonts-installer).
The workflow explicitly accepts the accompanying Microsoft TrueType Core Fonts
for the Web EULA before installation. The installer downloads the original
archives and checks their packaged SHA-256 values; the Times archive is
`times32.exe`. Font binaries are not committed or uploaded as CI artifacts.

CI sets `PHYTOMNI_REPORT_FONT_DIR` to
`/usr/share/fonts/truetype/msttcorefonts`, checks that all four required files are
readable, and runs the existing genuine-font identity and glyph-coverage tests
before the complete Go and race suites. These checks are necessary because an
installer package can be present without usable fonts. Download or validation
failure keeps the job failing. This provisioning requires no repository secrets
and also applies to fork pull requests.

To reproduce the CI font edition locally, install the same package under its
applicable EULA and use that directory with the test command above or
`./scripts/validate_web_local.sh` from the repository root. CI font provisioning
does not configure production exports or replace the production font-source
and license responsibilities described above.

### Public registration

`0.1.4` defaults to open registration. It assigns the fixed
role `user` and uses the initial-password-change default for new accounts.

**Unreleased:** Public signup is closed by default. This checkout adds `auth.registration_default_role`
and skips the initial password change for new self-registered accounts.
The example and role policy below apply to this checkout, not to `0.1.4`.

```yaml
auth:
  registration_enabled: false
  registration_default_role: guest
```

Only the boolean `auth.registration_enabled: true` opens public
`POST /api/v1/auth/registrations`. Check existing configuration on upgrade:
an explicit `true` still opens registration. A quoted string, number, or null
does not enable signup. Omit the key from all files or set it to `false` to close
that public route: it returns HTTP 403 with the localized closed-registration
message. `GET /api/v1/auth/capabilities` remains public and reports the
`registration_enabled` boolean for client presentation. The login link and
signup form stay hidden until the server confirms registration is open.

`auth.registration_default_role` accepts only these exact strings:

| Value      | Stored description | Initial chat allowance                     |
| ---------- | ------------------ | ------------------------------------------ |
| `guest`    | `Guest`            | `guest_default_chat_limit`, including zero |
| `user`     | `Regular User`     | Existing non-guest initialization (zero)   |
| `vip_user` | `VIP User`         | Existing non-guest initialization (zero)   |

An absent role defaults to `guest`. This intentionally changes the previous
fixed `user` assignment: operators who want regular-user signup must explicitly
set `user`; `vip_user` is also available. Explicit empty/whitespace strings,
null, non-string values, aliases such as `vip`, case variants, padded values,
administrator roles, and agent-specific roles are invalid. They reject otherwise
valid public registrations with HTTP 503 and the existing localized
service-unavailable message, before password hashing or account creation.
Invalid role settings do not prevent startup or affect login. An explicit
`registration_enabled: false` still wins and returns 403 even with an invalid
role. The capability response continues to report only the switch, not the role.

Guests receive the configured allowance without changing `guest_default_chat_limit`
or `chatlimit.enforce` defaults. Other roles retain their existing quota and
permission semantics. Clients cannot select their role or initial allowance.

Both settings require a Go service restart and affect only future public
registrations. Existing users, roles, quotas, sessions, and first-login behavior
are unchanged; no schema migration or backfill is involved. `POST /api/v1/users`
still requires an administrator token and is independent of both settings,
including when public registration is closed or its role is invalid. To stop new
signups, set `registration_enabled: false` and restart; to restore regular-user
signup, set the role to `user` and restart while keeping registration enabled.
Neither action changes accounts already created.

New public accounts use the password chosen during registration and do not
require an initial password change, regardless of the configured role. Signup
still returns to login rather than signing in automatically. In the same browser
tab, successful signup queues the existing chat tutorial for the next login;
unavailable browser storage does not block registration or login.
Administrator-provisioned accounts still require changing their initial password
before accessing protected APIs. The database default and existing accounts'
password-change states are not modified; no automatic historical backfill runs.
Do not run the historical `migrate up` password-status backfill for this change:
it infers initial passwords from timestamps and would incorrectly require newly
self-registered users to change their passwords again. This change needs no
database migration.

### `redis` — user/product layer (critical; fail-open)

```yaml
redis:
  enabled: true # default true = secure path; false ⇒ all Redis features fail-open
  clients:
    web:
      addrs: ["<REDIS_HOST>:6379"]
      db: 0
      password: <REDIS_PASSWORD> # empty if none; overridable via PHYTOMNI_REDIS_PASSWORD
      type: single-node
      # pool_size: 0             # 0 = go-redis default (10 * CPU cores)
      # min_idle_conns: 0        # 0 = go-redis default
  default: web
```

Backs token revocation, rate limiting, and the OBS listing cache. **Every Redis
feature fail-opens** — a Redis outage degrades those features but never blocks
boot or auth. `/readyz` reports Redis status + the fail-open count.

### `app.trusted_proxies` — client IP resolution (check before upgrading)

```yaml
app:
  trusted_proxies: ["127.0.0.1", "::1"] # code default: nginx on the same host
```

The server reads the client IP from `X-Forwarded-For` only when the request
comes from one of these addresses; otherwise it uses the peer address. Per-IP
rate limits, the registration floor and the operation log's `client_ip` all
use that value.

- nginx on the same host (`proxy_pass http://127.0.0.1:8080`): keep the
  default. nginx must append the peer with
  `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.
- nginx in a container or on another host: list the exact address it connects
  from, such as the Docker bridge gateway `172.17.0.1`. Do not list a subnet:
  any peer inside it can then set its own client IP.

If the list does not include the real proxy, every request shows the proxy's
address. The registration floor then counts all sign-ups together and blocks
registration site-wide after `register.durable_floor.limit` per window.
Earlier releases defaulted to `192.0.0.0/8` and `172.16.0.0/12`. After
upgrading, check that recent `user_operation_logs.client_ip` values are real
client addresses.

### `ratelimit` — anti-abuse (dark-launched OFF)

```yaml
ratelimit:
  enabled: false # master switch; default OFF (dark launch)
  login: { limit: 60, window: 60s } # per-IP on /auth/sessions
  register: { limit: 10, window: 1h } # per-IP on /auth/registrations
  query: { limit: 30, window: 60s } # per-user on /query
```

Leave `false` for zero behavior change. Redis down ⇒ always allow (auth never
degrades). Flip after confirming limits suit your traffic. The durable MySQL
registration floor below is independent of this switch.

### `register.durable_floor` — persistent registration floor

```yaml
register:
  durable_floor:
    limit: 30
    window: 1h
```

This floor counts recent `POST /api/v1/auth/registrations` operation-log rows
for the caller IP. It is always active, independent of the Redis rate limiter,
and rejects an over-limit registration with `429`. A database count error is
fail-closed and returns `503`; an unidentifiable client IP is not throttled.
The default is 30 registrations per hour. Tune it only with observed traffic
and keep the operation-log retention and indexes healthy.

### `obscache` — gene-download listing cache (default ON; fail-open)

```yaml
obscache:
  enabled: true
  ttl: 1h
```

Benign optimization. Cache boundary = security boundary (ownership checked
before the cache; only raw keys cached, never signed URLs; only `SUCCEEDED` +
non-empty results). Set `false` to bypass without affecting revocation/ratelimit.

### `chatlimit` — chat access gate (dark-launched OFF)

```yaml
chatlimit:
  enforce: false # applies the quota check below to chat requests
```

`false` = everyone can chat. With `true`, `admin`/`super_admin`/`vip_user`
bypass the check and every other user needs `chat_limit > 0`; fail-open on DB
error. `chat_limit` is an on/off value, not a message count: nothing decrements
it.

**Unreleased:** `guest_default_chat_limit` (example value 5) sets the initial `chat_limit` for
public registrations with the `guest` role. With the example value,
self-registered guests can chat even when `enforce` is on. To keep them
inactive until an administrator grants access, set
`guest_default_chat_limit: 0`. An explicit zero stays zero. An administrator
creating a guest can set its `chat_limit` in the form; the default applies
only when that field is left empty.

### `bot` — Bot relay (critical)

```yaml
bot:
  base_url: "http://<BOT_HOST>:8000"
  user_api_key: "<PTM_WEB_KEY>" # mint/rotate per operations.md §1–3
  # Fallback for uploads, control calls, and background-Agent submission.
  timeout_seconds: 900
  max_query_chars: 131072
  # Per synchronous Agent execution request; keys are canonical Bot slugs.
  agent_timeout_seconds:
    chat: 3000
    knowledge: 15000
    data: 9000
    review: 30000
    brief_gene: 30000
  proxy_enabled: true
  key_audit_redact: true
  history_dual_read: false # observation path; legacy/projection fallback remains primary
  upload_public_origin: "http://localhost:8000" # exact browser-reachable Bot origin; never derive from base_url
  max_upload_file_bytes: 26214400 # 25 MiB per file (matches Bot /v1/files 413)
  max_upload_file_count: 10
  max_upload_total_bytes: 52428800 # 50 MiB per request
```

`bot.max_query_chars` counts decoded Unicode code points in the current user
message. The default is `131072`; the hard maximum is `1048576`. Missing values
use the default, invalid values fail configuration loading, and accepted input
is never truncated. Conversation-history entries retain their independent
bound.

Research input compatibility is negotiated through
`research_input_resolution_v1` version `1`. The Bot-advertised attachment
default is `64`; the hard maximum is `256`. The effective request limit is the
compatible advertised value within that bound, not multipart concurrency or a
storage quota. The pasted dataset-path default is `64`; the hard maximum is
`256`. The combined-reference default is `128`; the hard maximum is `256`.
Missing or incompatible Research metadata fails submission closed. This
extension adds no second feature flag or cohort: every user who is already
authorized for Research receives the same negotiated contract.

`agent_timeout_seconds` overrides the compiled defaults entry by entry for one
Web Go-to-Bot synchronous Agent request. Instant uses `chat`; forced Expert
uses the selected Agent; autonomous Expert uses the maximum configured value
among the server-resolved allowed synchronous Agents. Uploads, run polling,
A2UI, interop, OBS relay, and background-Agent submission use
`timeout_seconds`. These settings do not change Bot-internal dependency
timeouts.

Upload enablement is negotiated from the Bot catalog. The browser upload
contract is `enabled` only when Bot advertises protocol `obs-multipart-v2`
version 2 and `upload_public_origin` is a valid scheme-plus-host origin with
no credentials, query, fragment, or path. Per-agent attachment channels are
copied from the Bot descriptor (`document_context` / `datasets`) and are not
gated by a Web-side feature flag. The origin is deliberately separate from the
internal `base_url`: it is the browser-reachable Bot upload origin, not an OBS
endpoint.

The Bot upload origin must allow only the deployed Web origin, the documented
`HEAD`/`PUT`/`POST`/`DELETE` upload methods, and the capability plus checksum
headers required by `obs-multipart-v2`; it must expose only documented
`Upload-*` response headers and must not enable credentialed cross-origin
requests. CORS is a Bot deployment setting, not a reason to place cloud
credentials in Web configuration.

When enabled after the coordinated acceptance, the browser uses `/api/v1/files`
only for bounded JSON create/renew control calls and sends parts directly to
Bot. Huawei AK/SK, account credentials, OBS upload IDs, object keys, and full
file bodies remain outside both the browser and Web Go. The Bot contract owns
the 10 GiB inclusive file limit, part sizing, concurrency, persistence, cleanup,
and Agent resolution; there is no separate small-file API.

The `max_upload_file_bytes`, `max_upload_file_count`, and
`max_upload_total_bytes` keys are legacy synchronous `/query` body limits while
the old relay is still present in this checkout. They do not enable resumable
biological uploads and must not be raised as a substitute for the breaking
protocol cutover. Once the cutover is accepted, the legacy body relay and these
keys are removed together.

The current legacy relay key `ptm_<web>` must carry the `agents` and `relay:obs`
scopes; the Bot must run with `RELAY_ENABLED=true` or relay downloads 404. For
the breaking upload cutover, the Web service principal additionally needs the
Bot-owned `files:delegate` scope for JSON create/renew calls; the browser's
short-lived upload capability is a separate data-plane credential. See
[`operations.md`](operations.md).

Expert routing, AG-UI streaming, A2UI actions, interop discovery,
conversation-context v1, Research, Analyst, Design, and Network are locally
always enabled. Admission still requires the matching Bot contract, the
caller's role grant, and ownership checks. Interop output stays allowlisted,
owner-scoped, bounded, and redacted. There is no Web-side `VITE_STREAM_ENABLED`
switch; the browser streams when Bot advertises a stream-capable agent.

`history_dual_read` is also false by default. When enabled by an authorized
operator, it is an observation/compatibility read path layered on top of the
sanitized projection and legacy fallback; it does not replace the projection
migration or permit older revisions to overwrite visible reports. Keep it false
until the RC-WEB-007 and RC-LIVE-001 acceptance rows are complete.

### `gene_obsfs_path` — gene-example serving

```yaml
gene_obsfs_path: "" # obsfs FUSE mount root; empty ⇒ Bot relay fallback
```

Set to the mount root (e.g. `/obs/<bucket>/.../gene-examples`) to serve gene
list/detail/images from obsfs (`0.1.3`); empty falls back to the Bot relay.

### Other keys

- `bcrypt_cost: 10` — allowed range `[10,31]`; the server refuses to boot outside
  it. Do not raise without measuring login p99 on production hardware.
- `http.{gzip,maintenance,switch}`, `cron.switch`,
  `log.outputs`, `debug` — operational tuning; defaults are safe.

### Orphan blocks — `email:` and `huawei:` (no consumer; safe to delete)

As of `0.1.3` **neither block has a live consumer**:

- **`email:`** — the SMTP package (`common/email/`) was removed in `0.1.1` (zero
  importers). The block is dead config.
- **`huawei:`** — the Web side no longer talks to Huawei IAM/EIHealth directly
  (async reconciliation goes through the Bot). Dead config on the Web side. (The
  Bot still holds Huawei OBS credentials — unchanged.)

Both are **safe to leave** (nothing reads them) or delete for a clean config. No
behavioral impact either way.

### Unified execution runtime V2 environment flags

The canonical message path always uses transactional V2 admission and the Web
dispatcher/projector. Web therefore requires `PHYTOMNI_API_SERVICE_TOKEN` at
startup and refuses to open its HTTP listener when the value is absent. Bot
must receive the exact same value under `PHYTOMNI_API_SERVICE_TOKEN`. For
compatibility Web also reads `PHYTOMNI_BOT_SERVICE_TOKEN`, but deployments
SHOULD use the canonical name on both processes so a restart cannot silently
split their identities. The value remains process-environment secret material:
never put it in `app.yml`, frontend variables, logs, or source control.

`VITE_EXECUTION_V2_ENABLED` and `VITE_EXECUTION_WORKBENCH_ENABLED` affect only
frontend presentation. They do not restore a second message or execution path.
The enriched Activity defaults, measured event volume, Bot-before-Web release
order, and independent rollback sequence are documented in
[`../reference/execution-runtime-v2.md`](../reference/execution-runtime-v2.md#execution-activity-detail-production-defaults).
