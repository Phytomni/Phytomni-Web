# Bot & operations runbook

Use sections 1–5, 9 and 11–13 for ongoing operations. The original Python-to-Go
cutover, ETL trigger and cleanup in sections 6–8 and 10 are **historical only**;
see the [cutover record](history/python-to-go-cutover.md). Never paste real
keys, tokens or DSNs into these instructions or commits.

The Bot gateway requires `bot.proxy_enabled=true`. Follow the
[Go API reference](../../apps/server/API_DOC.md) for current routes.
The V2 dispatcher and projector use the [execution service API](../reference/execution-runtime-v2.md).

## 1. Bot service token (ops-only)

The Bot **service token** mints/revokes user keys and authenticates Web's V2
execution dispatcher/projector. It is ops-only: it never enters `app.yml`, the
browser, source, or git. Deliver the same secret to both the Bot and Web Go
processes as `PHYTOMNI_API_SERVICE_TOKEN`. Web also holds the separately scoped
`bot.user_api_key` used by legacy/user-principal relay calls; the two
credentials are not interchangeable.

Web now fails startup before opening the HTTP listener if the execution service
token is absent. This is intentional: accepting messages while the dispatcher
cannot authenticate would create outbox dead letters and misleading execution
state. After rotating the token, restart Bot first and verify health, then
restart Web with the matching value. A mismatch is detected by cross-service
smoke/capability checks and must be treated as a failed deployment.

## 2. First deploy — mint the `ptm_<web>` user key

One Web app = one Bot principal (`user_id="web"`). Mint once at deploy:

```bash
curl -X POST <bot-base-url>/v1/api-keys \
  -H "Authorization: Bearer <SERVICE_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"user_id":"web","name":"chat-ai-web-app"}'
```

Take the one-time `api_key` from the response and write it to production
`app.yml` `bot.user_api_key` (secure config delivery, not git). Set
`bot.base_url` to the internal Bot URL (e.g. `http://bot.internal:8000`).

The key MUST carry the `relay:obs` scope — Bot's relay routes deny
scope-less keys (this is intentional; legacy keys do not auto-gain relay
access). Grant it at mint time per the Bot-side key-issuing procedure, or
re-issue the key with the scope if the current one lacks it. The Bot
deployment itself must run with `RELAY_ENABLED=true`, otherwise every
`/v1/relay/*` route 404s and gene/analyst result downloads fail.

## 3. 90-day key rotation (ops procedure, not a Web Go cron)

1. Mint a new `ptm_<web>` key via the curl in §2.
2. Write it to production `app.yml`.
3. Rolling-restart Web Go (no downtime).
4. Revoke the old key once in-flight requests drain:

```bash
curl -X DELETE <bot-base-url>/v1/api-keys/<old-prefix> \
  -H "Authorization: Bearer <SERVICE_TOKEN>"
```

Logs must redact the key to its prefix only (`bot.key_audit_redact=true`).

## 4. Topology constraint

The browser sends chat to Go at `POST /api/v1/conversations/:id/messages`.
Keep the Bot service URL private. Only the resumable upload data plane needs
a browser-reachable Bot origin (see §11.7). Go handles upload creation and
capability renewal under `/api/v1/files`.

## 5. Real-user isolation (must stay covered)

Web derives the owner from the authenticated session. Web checks ownership
on each read and operation, including history, events and artifact access.
The service identity is separate from the execution owner. Never accept an
owner, role or tenant supplied by the browser as authorization.

## 6. Cutover sequence (Push #2 — gated, STAGED)

**Operator-only.** Every step in this section is run by ops on the
production host, and ONLY after the gateway code is complete, reviewed,
and three-party signed off. Nothing here is executed from the Web repo or
by an AI agent — the repo's job ends at "code ready + this doc correct."
Production stays untouched until that gate passes.

Preconditions: gateway code complete + reviewed; Bot deploy URL provided;
the `ptm_<web>` user key already issued and held by ops (§2 documents the
mint/rotate procedure); Bot e2e green; `timeout_seconds` set above the
slowest SYNC agent (prod observed chat ~140s / knowledge ~198s /
review >300s → use ≥900s); three-party sign-off.

NOTE — the production Bot was already smoke-verified end-to-end against the
live deploy (2026-06-11): chat/knowledge/data returned correctly shaped
answers (`{content,doc_list}` / `{headers,rows}`) through the gateway, and
deep_genome `species_code` is Bot-fixed. The Bot team's ongoing dev-branch
graph work is NOT a precondition — it does not touch the production deploy.

Stage the cutover so the REVERSIBLE flip precedes the IRREVERSIBLE delete,
keeping an instant rollback live throughout verification:

1. Deploy Web Go with the gateway code (dormant, `proxy_enabled=false`).
2. **Reversible flip** (instant-rollback-able — do NOT delete Python yet):
   - set `app.yml` `bot.base_url` / `user_api_key` / `timeout_seconds`,
     flip `bot.proxy_enabled` to `true`
   - route production `/query` to Web Go — ops choice: flip the nginx
     upstream, OR deploy Web Go into the slot the Python service occupies
     so the existing route resolves to the gateway (no nginx edit). This
     routing change, not the flag, is what actually moves traffic; it is
     the only production-facing edit, made here at cutover and reversible
     (§8)
   - run `go run main.go migrate add-bot-run-id` against prod once
     (idempotent) if the `bot_run_id` column is missing
   - leave the Python service RUNNING on its port
3. **Production smoke** through the live gateway (every agent × immediate +
   history replay). On any failure → §8 rollback (flag + repoint, no git).
4. **Soak window** (hours / a day) with the flip live and Python standing by.
5. **Only after smoke green + soak — the irreversible acts:**
   - remove the Python systemd unit on the production host (ops); the
     in-repo `nky_client_python/` is already gone (deleted in the cutover
     commit, now in `main` history), so no repo `git rm` remains here — only
     the host-side service teardown
   - retire the decommissioned Python's OBS credentials in the Huawei
     console. NOTE — Web `/query` uploads already relay through Bot
     (`/v1/files`), and gene/analyst result downloads now go through
     Bot's OBS relay (`/v1/relay/obs/*`), so the gateway holds NO Huawei
     OBS credentials at all: the `huawei.obs.*` keys are gone from
     `app.yml` and any leftover Web-side OBS ak/sk can be retired in the
     Huawei console together with the Python ones. Preconditions for the
     download path: Bot deploy sets `RELAY_ENABLED=true` and the
     `ptm_<web>` key carries the `relay:obs` scope (§2). Downloads whose
     stored path predates the cutover (legacy EIHealth prefixes/buckets
     outside Bot's output root) are rejected by Bot and surface to users
     as "historical data is no longer available for download" — expected, forward-only policy.

## 7. Phase 6 ETL trigger (Option Y only — currently deferred)

Historical-row backfill is deferred (Option X). If/when Option Y is
chosen: three-party sign-off → Web provides a read-only production MySQL
DSN over a secure channel → Bot ops runs a dry-run + reconciliation →
production ETL → Web runs the `bot_run_id` backfill. Not required for
cutover; old rows read MySQL legacy fields via the B-5 fallback.

## 8. Rollback

Two windows, matching the staged §6:

1. **Before the §6-step-5 delete (the safe window):** flip `app.yml`
   `bot.proxy_enabled` back to `false` AND route `/query` back to the
   still-running Python service (reverse whichever method §6 step 2 used —
   nginx upstream or slot swap). Instantly restored — no git changes, no
   redeploy. This is exactly why §6 keeps Python standing until after smoke
   - soak.
2. **After the production decommission:** the in-repo Python service was
   already removed in the cutover commit (in `main` history), so restore it
   with `git revert` of that commit, redeploy it, repoint `/query` at the
   Python port, restart. The `bot_run_id` column stays (harmless, nullable).
3. `ApiAnswerCheck` serves MySQL legacy fields while the gateway is off, so
   history replay keeps working in either window.

## 9. Degraded mode (Bot unavailable)

- Startup: with `proxy_enabled=true`, Web Go fails fast if Bot `/v1/agents`
  is unreachable or missing a required slug. With `proxy_enabled=false`,
  only the catalog check is skipped. In either mode the execution workers
  require a complete V2 schema and successful service authentication with
  Bot before Web opens the listener (see §13).
- Runtime: check `POST /api/v1/conversations/:id/messages` for send errors.
  For streaming requests inspect the terminal event as well as the HTTP
  status. Check persisted history separately with
  `GET /api/v1/conversations/:id/messages`. A successful read does not
  establish that a new Bot request can complete.

## 10. Post-deploy: remove dead Huawei config (operator)

- Delete the `huawei.*` block from the live `config/app.yml` (the Go service no
  longer reads it).
- Optional one-time cleanup: any RUNNING `question_agent_logs` row that predates
  the Bot cutover (has a `task_id` but no `bot_run_id`) can no longer be
  reconciled and can be marked failed, e.g.
  `UPDATE question_agent_logs SET status='FAILED' WHERE status='RUNNING' AND (bot_run_id IS NULL OR bot_run_id='') AND created_at < '<cutover-date>';`
  Run only after confirming such rows exist and are genuinely stale.

## 11. Web and Bot deployment checks

The [0.1.3 runbook](upgrading.md) describes its default-off switches.
The [0.1.4 addendum](history/upgrade-0.1.3-to-0.1.4.md#configuration-and-flags)
lists the switches removed in that upgrade. Do not rely on obsolete keys to
hold features back. Verify Bot capabilities and grants before deployment.
History observation retains its separate switch. Extended Research input
requires the storage and proxy checks in section 12.

### 11.1 Expert routing, streaming, A2UI, interop, and remote products

- **Web state:** these surfaces are locally always enabled. There is no
  `bot.expert_enabled`, `bot.stream_enabled`, `bot.a2ui_actions_enabled`,
  `bot.interop_enabled`, `bot.multiturn_v1_enabled`, `bot.analyst_enabled`,
  `bot.design_enabled`, `bot.network_enabled`, or `VITE_STREAM_ENABLED` switch.
- **Remaining gates:** Bot advertisements, role grants, ownership checks, and
  the dedicated-page `live` registry. V2 progress uses the execution event
  stream independently of per-agent token streaming. Research still
  requires a compatible `research_input_resolution_v1` contract.
- **Rollback:** there is no Web flag to flip. Roll back by redeploying a prior
  Web release if the Bot contract is not ready.

### 11.6 History dual-read (`bot.history_dual_read`)

- **Web state:** the projection-first history path and legacy fallback are
  always available. `history_dual_read=false` keeps the optional Bot history
  observation path dormant.
- **Preconditions:** compare projection, legacy, and Bot history for synthetic
  owner-scoped rows; verify monotonic report revisions, non-empty report
  precedence, artifact retention, and flag rollback. RC-WEB-007 and RC-LIVE-001
  must be reviewed before enabling.
- **Activation order:** ops enables the flag for observation only and records
  the comparison window; it must not change user ownership or write raw Bot
  history into MySQL. Rollback = set it back to `false`; do not drop
  `bot_projection_json`, `bot_report_revision`, or their index.

### 11.7 Resumable biological uploads (Bot `obs-multipart-v2`)

- **Web state:** there is no Web-side upload feature flag. The control/data-plane
  client and five-state UI follow the Bot catalog: per-agent attachment
  channels come from the Bot descriptor, and `upload.enabled` is true only
  when Bot advertises `obs-multipart-v2` v2 and `upload_public_origin` is a
  valid browser-reachable origin. Run `python3 scripts/check_resumable_upload_boundary.py`
  from the repository root to check that Web does not relay file bodies.
  This source check does not establish live upload acceptance.
- **Bot preconditions:** the Bot owner must return a clean SHA and receipt for
  `obs-multipart-v2` v2, durable upload state, Huawei OBS ownership, bounded
  part streaming, cleanup, owner-scoped AssetResolver/Agent wiring, capability
  revocation, redaction, and no Web/Go cloud credentials. The receipt must
  separately identify development, staging, and production evidence; an
  unexecuted 10 GiB case is `Needs Verification`.
- **Web preconditions:** the Web full gate passes; capability negotiation
  returns `upload.enabled=false` until the Bot protocol and public origin
  agree; the browser matrix covers queued, uploading, paused, failed, and
  completed at `320`, `390`, `480`, `768`, `1024`, `1366`, `1920`, and `2560`
  CSS pixels in both themes. Synthetic screenshots are not live storage
  acceptance.
- **Activation order:** (1) deploy the accepted Bot data plane; (2) deploy Web
  with the exact browser-reachable `upload_public_origin`; (3) verify
  `/api/v1/bot/capabilities` exposes only the bounded manifest and no
  credentials, with `upload.enabled=true` and attachment purposes matching
  Bot; (4) smoke one small file and generated biological fixtures, then
  exercise interruption/resume, capability renewal, cancel, cross-user
  denial, and Agent resolution.
- **Rollback:** unset or invalidate `upload_public_origin`, or stop advertising
  `obs-multipart-v2` on Bot, then restart Web and preserve the failed
  evidence. Do not silently fall back to a body relay after the breaking
  cutover; a full release rollback is a separately reviewed operation and must
  retain additive Bot persistence. Never delete completed assets as part of a
  rollback.

### 11.8 Shared evidence and deployment boundary

The [0.1.2 to 0.1.3 upgrade](upgrading.md#42-mandatory-additive-projection-migration)
requires the projection migration. On a later upgrade, verify the schema
against the target release's preflight. Do not rerun migrations as a routine
activation step.

Run `make full` at the repository root for local evidence. Passing G13–G17
does not replace Bot-owner review, operations sign-off or staging/live
acceptance. Treat unreviewed external evidence as **External Pending**.

### 11.9 Canonical agent names and local verification

The Bot `/v1/agents` registry is the source of truth for the English tool names
used by `tool_names`, Web Go, persisted projections, and the frontend. The
current registry is:

| Slug          | Canonical tool name     |
| ------------- | ----------------------- |
| `chat`        | `ChatAgent`             |
| `knowledge`   | `KnowledgeAgent`        |
| `data`        | `DataAgent`             |
| `review`      | `ReviewAgent`           |
| `brief_gene`  | `BriefGeneAgent`        |
| `analyst`     | `AnalystAgent`          |
| `deep_genome` | `DeepGenomeAgent`       |
| `research`    | `InSilicoResearchAgent` |
| `design`      | `DigitalDesignAgent`    |
| `network`     | `GeneNetworkAgent`      |

For an approved one-time conversion from legacy tool names, operators run
the following from `apps/server/` before switching the binary and frontend
together. Do not include them in routine verification.

```bash
go run main.go migrate rename-tool-names
go run main.go migrate backfill-agent-tool-names
```

Before a development smoke test, inspect rather than blindly re-seed the local
database. It must contain one row for each canonical name and no legacy alias;
the `user_tool_names` grants remain an explicit product permission decision and
must not be bulk-granted merely to satisfy this check. The product defaults
are guest = Chat/Knowledge/Data, user = those plus Review/BriefGene, and
vip_user = all ten agents (`go run main.go migrate seed-default-role-tools`). Production operators
must run the migrations against a verified backup and follow the rollback
procedure for the deployed release. Never apply these statements to production
from a developer workstation.

## 12. Extended Research input rollout

This rollout does not add a hidden switch, cohort, path field, or description
field. Every user already authorized for Research uses the same ordinary query
and Attach action. Protocol compatibility is the mixed-version safety boundary.

After the operator storage/proxy preflight completes, Bot deployment must
complete before Web deployment. The Bot must advertise
`research_input_resolution_v1` version `1` with compatible query, attachment,
path, reference, and scientific-format limits. Web then consumes that contract
and fails Research closed when it is absent or incompatible; it never silently
falls back to a smaller query limit.

Production widening of `question_agent_logs.query` and
`question_agent_logs.answer` to `MEDIUMTEXT`, plus any reverse-proxy request-body
adjustment, follows the separately transferred operator handoff. Operators own
the backup, lock/performance assessment, execution, verification, rollout
observation, and rollback. Repository code and local gates do not execute or
prove those production actions.

Deploy and smoke in this order:

1. Verify the widened columns and proxy allowance using sanitized evidence.
2. Deploy Bot and verify the versioned capability without exposing private
   paths, document text, credentials, or resolver internals.
3. Deploy Web and exercise the supported Research submission forms with a
   non-production account.
4. Record Bot, Web, staging, and operations results independently; a local Web
   pass is not paired-runtime or production acceptance.

On rollback, revert Web before Bot so the active Web never depends on a missing
protocol. Keep both widened columns and the larger safe proxy allowance; do not
delete uploads, Research runs, or user history.

## 13. Unified execution runtime V2

Architecture, API, flags, metrics, safe recovery actions, alert thresholds,
retention, and rollback are documented in
[`../reference/execution-runtime-v2.md`](../reference/execution-runtime-v2.md).
Production activation is Bot-first and requires a recorded canary plus explicit
human business-parity approval. Repository tests do not substitute for that
approval.
