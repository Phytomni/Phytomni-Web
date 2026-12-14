# Chat visual fixtures

Test-only Vite harness for deterministic Chat transient states. Production source
must never import or register this tree. Authenticated `/chat` remains the
integration authority for login, route guards, and real sidebar flows.

Harness URL shape:

```text
/tests/visual/chat/?state=<key>&locale=<locale>&theme=<theme>
```

Accepted dimensions:

- `state`: `empty` | `empty-cases` | `populated` | `attachment` | `sending` | `picker-open` |
  `picker-search` | `picker-selected` | `sidebar-expanded` | `sidebar-compact` |
  `sidebar-mobile-closed` | `sidebar-mobile-open` | `agent-preview` |
  `sidebar-compact-explore-open` | `history-title-only` | `history-loading` |
  `history-empty` | `history-error`
- `locale`: `en-US` | `zh-CN`
- `theme`: `light` | `dark`

Unknown state/locale/theme render a fixture error and make evidence invalid —
there is no silent default.

Harness evidence label: `fixture_source=tests/visual/chat`  
Authenticated evidence label: `fixture_source=authenticated-route`

Never label harness captures end-to-end. jsdom/Vitest never substitutes for the
browser geometry check below.

## Geometry protocol (two-eval)

`agent-browser eval` cannot both preserve a returned JSON object and throw with
that same stdout. Always:

1. `measure-geometry.js` — selects and scrolls the state-appropriate owner,
   awaits two animation
   frames, stores `window.__PHY_CHAT_GEOMETRY_RESULT__`, returns the object, and
   does **not** throw solely for `pass=false`.
2. Save that JSON (`tee` + `test -s`).
3. `assert-geometry.js` — reads the stored object and returns `{ "pass": true }`
   only when it exists and passes; otherwise throws (nonzero exit).
4. Screenshot only after assertion exit 0.

### Expected geometry JSON top-level fields

`viewport`, `document`, `root`, `transcript`, `contentStack`, `scrollOwner`,
`emptyScrollPosition`, `primaryAction`, `navigationTrigger`, `composer`,
`headerPreferences`, `quickSelectCount`, `caseRegionCount`, `caseLinkCount`, `lastCase`,
`lastMessage`, `state`, `chatMode`, `pass`

`transcript` includes `scrollTop`, `scrollHeight`, `clientHeight`, `clientWidth`,
`scrollWidth`, and `atBottom`. `scrollOwner` reports the state-selected owner,
including `kind`, `scrollTop`, `scrollHeight`, `clientHeight`, `clientWidth`,
`scrollWidth`, `atTop`, and `atBottom`. Rect records include measured edges.
`lastMessage.present=false` is permitted only when `state="empty"`. `chatMode`
reports the fixture mode (`instant` or `expert`).

### Safe script return shapes

- `redact-identity.js` → `{ "count": 1, "pass": true }` (only permitted
  identity-related terminal output)
- `assert-chat-path.js` → `{ "path_ok": true }` (pathname only; never full URL)
- `assert-geometry.js` → `{ "pass": true }`

### PASS/FAIL recording fields

For each evidence row record at least: viewport, locale, theme, state key,
`fixture_source`, `identity_redaction` (`not-needed-synthetic` for harness;
`dom-only` for authenticated after redaction), geometry `pass`, and screenshot
path. Harness rows do not need live identity redaction when the visible identity
is already exact `Synthetic user`.

## Responsive continuity capture matrix

| Category                     | CSS viewport | Review identity                               |
| ---------------------------- | -----------: | --------------------------------------------- |
| Compact phone                |    `320x568` | iPhone SE / older Android lower bound         |
| Modern phone                 |    `390x844` | current iPhone / Android                      |
| Large phone or small tablet  |    `480x800` | unfolded phone / small tablet                 |
| Tablet                       |   `768x1024` | iPad-class portrait                           |
| Small desktop boundary below |    `899x768` | compact/mobile boundary below 900px           |
| Small desktop boundary above |    `900x768` | compact desktop boundary                      |
| Compact laptop               |   `1024x768` | compact desktop rail                          |
| Large compact boundary below |   `1199x768` | fluid compact desktop                         |
| Large compact boundary above |   `1279x768` | compact desktop boundary below 1280px         |
| Expanded desktop boundary    |   `1280x768` | expanded desktop rail                         |
| Mainstream laptop            |   `1366x768` | office notebook                               |
| Large desktop                |  `1920x1080` | full-HD monitor                               |
| 4K at 150% scaling           |  `2560x1440` | 4K physical display represented in CSS pixels |

The synthetic responsive-continuity matrix is exact and uses only the fixture
URL above:

- `empty` and `empty-cases`: all 13 listed viewports × 2 locales × 2 themes =
  104 PNGs and 104 geometry JSON files.
- `populated`: `320x568`, `768x1024`, `1024x768`, `1440x900`, and `2560x1440`
  × 2 locales × 2 themes = 20 PNGs and 20 geometry JSON files.
- `sidebar-mobile-closed` and `sidebar-mobile-open`: `390x844` × 2 locales ×
  2 themes = 8 PNGs and 8 geometry JSON files.
- `agent-preview`: `390x844`, `1440x900`, and `2560x1440` × 2 locales × 2
  themes = 12 PNGs and 12 geometry JSON files.
- `sidebar-compact-explore-open`: `1024x768` and `1279x768` × 2 locales × 2
  themes = 8 PNGs and 8 geometry JSON files.
- `history-title-only`, `history-loading`, `history-empty`, and
  `history-error`: `390x844`, `768x1024`, `1024x768`, `1920x1080`, and
  `2560x1440` × 2 locales × 2 themes × 4 states = 80 PNGs and 80 geometry JSON
  files.
- Total synthetic review set: exactly 232 PNG files and 232 matching geometry
  JSON files.

`2560x1440` is the agreed 4K-at-150%-scaling review in CSS pixels; do not
substitute a `3840x2160` CSS viewport. `empty` proves the top composition and
visible Composer. `empty-cases` runs the same page at the bottom of the
empty-state scroll owner and proves the eighth case is reachable. A screenshot
is invalid unless its geometry JSON passes before capture. The capture script
cleans the current evidence directory before each run and fails unless both
exact file counts and every PNG/geometry pair are present.

Evidence filename matrix:

```text
chat__<state>__<W>x<H>__<locale>__<theme>.png
chat__<state>__<W>x<H>__<locale>__<theme>.geometry.json
```

Closed and open mobile are different exact states — never infer one from the other
(`sidebar-mobile-closed` / `sidebar-mobile-open`).

The complete matrix can be captured in one deterministic run. Outputs are
ignored under `.codex/evidence/frontend-v2/responsive-continuity/` and retain
the evidence label `fixture_source=tests/visual/chat`:

```bash
./tests/visual/chat/capture-home-matrix.sh
```

## Focused interaction refinement matrix

The focused capture script in tests/visual/chat remains an additional interaction
refinement set; it is separate from the 232-file responsive-continuity matrix.

The focused set is 390x844, 1440x900, and 2560x1440 × light/dark × Start New
selected, Explore Agents selected, Instant selected, autonomous Expert, and
selected-Agent Expert = 30 PNGs. Every PNG requires matching passing
geometry/refinement JSON first.

Inspect all 232 responsive-continuity PNGs individually and record
one filename/result row in the ignored `visual-review-ledger.md`. Check locale,
theme, one title/header, controls inside the viewport, Footer clearance, Cases
reachability, Agent order/labels, available workflow media and intentional text-only previews, no horizontal overflow,
compact disclosure containment, and each history title-only/loading/empty/error
state. Use `Needs Verification` for unsupported browser modalities; never claim
authenticated or production acceptance from synthetic captures.

## Unified attachment visual matrix

The attachment harness uses the production `AttachmentChipStrip` component with
sanitized, non-uploading `ResumableUploadItem` records. It captures these five
states: `empty` (no attachment), `uploading-detail-open`,
`mixed-ready-failed-expired`, `ten-files-overflow`, and
`incompatible-agent-blocked`. Each state is captured at exactly these CSS
viewport widths in both light and dark themes:

```text
320 390 480 768 1024 1366 1920 2560 CSS px
```

The `2560x1440` case is the agreed 4K physical display represented at 150%
browser scaling in CSS pixels; do not substitute a `3840x2160` CSS viewport.
The matrix therefore produces exactly 80 PNGs and matching automated geometry
and attachment-style records.

Start the fixed-port Vite server from Terminal A, then run from `apps/web/`:

```bash
./tests/visual/chat/capture-upload-matrix.sh
```

The capture exits before opening a browser if any tracked attachment-audit
source is dirty or staged; ignored `.codex/evidence` output does not block it.
The script writes only to the ignored
`.codex/evidence/frontend-v2/unified-attachments/` directory. Before every
`screenshot`, `measure-geometry.js` writes an independent geometry record and
`assert-geometry.js` gates it. `assert-upload-styles.js` then checks page
overflow, the non-wrapping chip strip, visible editor, detail/editor
containment and separation, bounded controls, effective focus-ring semantics,
real (non-fake) progress, and the incompatible-Agent blocked send state.
Stable selectors are the shared
`attachment-chip-strip` / `attachment-chip` / `attachment-chip-detail`
test IDs plus the Composer editor surface (`.chat-composer-body` or its
textarea/contenteditable child). The script returns automated evidence only; it
does not claim visual approval. Inspect each PNG individually before adding a
human review row. The synthetic matrix is not evidence of a live Bot upload or
10 GiB behavior.

Each geometry record also carries `fixtureSource=tests/visual/chat`, the current
Git `sourceSha`, the geometry/style script SHA-256 values, and the
`unified-attachments-v1` `contractSha256`. This provenance makes a geometry
record auditable against the source that produced it and prevents an upload-style
JSON copy from masquerading as geometry evidence.

## Agent lifecycle acceptance matrix

The lifecycle harness registers 15 finite, sanitized states separately from the
long-lived base fixture list: `agent-preparing`, `agent-running-partial`,
`agent-succeeded-artifacts`, `agent-succeeded-empty`, `agent-failed`,
`agent-delivery-pending`, `agent-delivery-ready`,
`agent-delivery-retryable`, `agent-delivery-nonretryable`,
`review-confirm-fallback`, `analyst-log-pending`, `analyst-log-available`,
`deep-genome-preparing`, `deep-genome-running-partial`, and
`deep-genome-succeeded`. They render the production `ChatMessageContent`,
`ChatActivity`, `ChatAnalystLog`, `ResultArchiveDelivery`, and `ConfirmWidget`
paths without a network or real task data.

Start the fixed-port Vite server, then run from `apps/web/`:

```bash
./tests/visual/chat/capture-agent-lifecycle-matrix.sh
```

The script captures all 15 states at `390x844` and `1440x900` in light and dark
themes: exactly 60 PNGs, 60 geometry records, and 60 lifecycle-style
records under the ignored
`.codex/evidence/frontend-v2/agent-lifecycle/` directory. Geometry and semantic
style assertions must pass before each screenshot. The style contract checks
horizontal containment, unclipped controls, visible status or log semantics,
terminal-only empty copy, and a 24 CSS pixel minimum control target without
locking exact colors. For the artifact fixture, the capture script also waits
for at least one successfully decoded artifact image; other states may contain
no images.

After a successful 60/60/60 capture, the script deterministically regenerates
the ignored `visual-review-ledger.md` with one schema-complete row per PNG.
Its geometry result is `PASS` because the script asserted it, while every
`manual_review` starts as `Pending`; rerunning the matrix deliberately resets
those human findings. Inspect every final PNG individually before offering any
human review packet, then update each row to PASS, FAIL, or Needs Verification
with a concise note. Any FAIL requires a fixture or production-style fix and a
complete recapture; file counts and automated assertions alone are not visual
acceptance.

## Accessibility modality evidence

Keyboard, zoom, reduced-motion, and forced-colors checks belong in the
ignored `modality-review-ledger.md` beside the responsive-continuity captures.
Use synthetic fixture URLs only; an authenticated row requires the redaction
protocol above before every snapshot or evaluation. Every row includes the
fixture, CSS viewport, modality, locale/theme, result (`PASS`, `FAIL`, or
`Needs Verification`), and an evidence path or exact unsupported boundary.

The focus contract distinguishes keyboard dismissal from pointer dismissal:

- Focusing an Agent preview trigger opens its non-modal dialog. `Escape` and the
  dialog close button close it and restore focus to that trigger.
- A pointer outside the trigger and panel closes the preview without stealing
  focus from the control the user clicked.
- Opening the mobile drawer moves focus into the drawer. `Escape` or the scrim
  emits close; once the owner closes the drawer, focus returns to the opener.

For 200% zoom and forced-colors, report `Needs Verification` when the browser
does not expose a supported zoom or media-emulation API. CSS source inspection
alone is not a browser pass. Reduced-motion may record a browser `PASS` only
when the synthetic fixture was loaded with the emulated media preference and
the capture shows no new layout dependency; otherwise record the boundary as
`Needs Verification`.

## Terminal A — fixed Vite (hard stop on strict-port failure)

```bash
cd apps/web
npm run dev -- --host 127.0.0.1 --port 5174 --strictPort
```

## Terminal B — harness capture (mkdir hard stop)

Terminal B creates the ignored evidence directories first; inability to create or
verify them is a hard stop. It then captures one deterministic fixture.

```bash
cd apps/web
set -e
set -o pipefail
mkdir -p ../../.codex/evidence/frontend-v2/3A.8 ../../.codex/evidence/frontend-v2/3A.10
test -d ../../.codex/evidence/frontend-v2/3A.8
test -d ../../.codex/evidence/frontend-v2/3A.10
agent-browser --session phy-v2-fixture set viewport 1440 900
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=empty&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture snapshot -i -c
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.8/chat__empty__1440x900__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.8/chat__empty__1440x900__en-US__light.geometry.json
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot ../../.codex/evidence/frontend-v2/3A.8/chat__empty__1440x900__en-US__light.png
agent-browser --session phy-v2-fixture close
```

### Deterministic mobile navigation pair

```bash
cd apps/web
set -e
set -o pipefail
mkdir -p ../../.codex/evidence/frontend-v2/3A.8
test -d ../../.codex/evidence/frontend-v2/3A.8
agent-browser --session phy-v2-fixture set viewport 390 844
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-closed&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-closed__390x844__en-US__light.png
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-open&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot ../../.codex/evidence/frontend-v2/3A.8/chat__sidebar-mobile-open__390x844__en-US__light.png
agent-browser --session phy-v2-fixture close
```

## Authenticated `/chat` capture

Uses an already-authenticated isolated session prepared outside the repository —
never credentials or a repo state file. Keep `phy-v2-auth` open until the complete
authenticated matrix finishes; `--session` alone is not a persisted auth profile
after `close`. If the browser must restart, stop until the session owner restores
an approved repository-external profile/state through a private command; do not
place that path/state in this README or evidence. After `open`, redact first and
use the path-only script — never `get url`. Run redaction again after **every**
click, locale/theme change, route change, reload, or other possible render, and
immediately before every snapshot, eval, or screenshot. No raw capture is
permitted.

```bash
cd apps/web
set -e
set -o pipefail
mkdir -p ../../.codex/evidence/frontend-v2/3A.10
test -d ../../.codex/evidence/frontend-v2/3A.10
agent-browser --session phy-v2-auth set viewport 1440 900
agent-browser --session phy-v2-auth open 'http://127.0.0.1:5174/chat'
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth snapshot -i -c
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.10/chat__empty__1440x900__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.10/chat__empty__1440x900__en-US__light.geometry.json
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot ../../.codex/evidence/frontend-v2/3A.10/chat__empty__1440x900__en-US__light.png
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
```

### Authenticated closed/open mobile pair

```bash
cd apps/web
set -e
set -o pipefail
mkdir -p ../../.codex/evidence/frontend-v2/3A.10
test -d ../../.codex/evidence/frontend-v2/3A.10
agent-browser --session phy-v2-auth set viewport 390 844
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-closed__390x844__en-US__light.png
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth click '[data-testid=chat-sidebar-trigger]'
agent-browser --session phy-v2-auth wait --fn "(() => { const root = document.querySelector('[data-testid=chat-root]'); const action = document.querySelector('[data-testid=chat-primary-action]'); if (!root || !action || root.dataset.sidebarDrawerState !== 'open') return false; const rect = action.getBoundingClientRect(); const style = getComputedStyle(action); const animations = root.getAnimations ? root.getAnimations({ subtree: true }) : []; return rect.left >= 0 && rect.right <= innerWidth && rect.width > 0 && rect.height > 0 && style.display !== 'none' && style.visibility !== 'hidden' && Number(style.opacity) === 1 && animations.every((item) => item.playState === 'finished'); })()"
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot ../../.codex/evidence/frontend-v2/3A.10/chat__sidebar-mobile-open__390x844__en-US__light.png
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
```

After any visible Language/Theme interaction, wait for the expected safe
`documentElement.lang`/`data-theme`, run redaction again, and restart the exact
snapshot→measure/save→assert→screenshot sequence. Reload and redact after each
image. Only after the entire authenticated matrix and ledger are complete may QA
run:

```bash
agent-browser --session phy-v2-auth close
```

## Boundary geometry matrix (closure)

Run the canonical `measure-geometry.js` → save JSON → `assert-geometry.js`
sequence at every row below. jsdom/Vitest responsive contracts deliberately make
**no** browser geometry claim — only this live two-eval sequence proves overflow,
primary-action visibility, viewport escape, and last-message clearance.

Required viewport pairs (plus the four canonical viewports above):

| Viewport   | Route / fixture                       | Expectation                                                 |
| ---------- | ------------------------------------- | ----------------------------------------------------------- |
| `599x900`  | auth `/chat` + harness when transient | mobile: closed trigger visible; open drawer primary visible |
| `600x900`  | auth `/chat` + harness when transient | same as 599 (still `< 900`)                                 |
| `899x900`  | auth `/chat` + harness when transient | mobile boundary below 900                                   |
| `900x900`  | auth `/chat` + harness when transient | compact desktop; primary action visible                     |
| `1279x900` | auth `/chat` + harness when transient | compact desktop; primary action visible                     |
| `1280x900` | auth `/chat` + harness when transient | expanded desktop; primary action visible                    |
| `1440x900` | canonical                             | desktop                                                     |
| `1024x768` | canonical                             | compact                                                     |
| `768x1024` | canonical                             | mobile pair (closed + open)                                 |
| `390x844`  | canonical                             | mobile pair (closed + open)                                 |

Every PASS row must prove:

- document and transcript `scrollWidth <= clientWidth`
- Composer rect inside the viewport
- `lastMessage.bottom <= composer.top` when a last message exists
- desktop/compact: primary action visible
- closed-mobile: sidebar trigger visible; paired open-drawer: primary visible

### Boundary capture sketch

```bash
cd apps/web
set -e
set -o pipefail
mkdir -p ../../.codex/evidence/frontend-v2/3C.8
test -d ../../.codex/evidence/frontend-v2/3C.8
# Example boundary row (harness). Authenticated rows use phy-v2-auth + redact.
agent-browser --session phy-v2-fixture set viewport 899 900
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-closed&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee ../../.codex/evidence/frontend-v2/3C.8/chat__sidebar-mobile-closed__899x900__en-US__light.geometry.json
test -s ../../.codex/evidence/frontend-v2/3C.8/chat__sidebar-mobile-closed__899x900__en-US__light.geometry.json
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
```

### Result-recording table

Record one row per capture. Geometry PASS requires saved measurement JSON plus
`assert-geometry.js` exit 0; Blocked/Not Captured leave the wave FAIL (never a
waiver).

| viewport | locale | theme | state                        | fixture_source                          | geometry                             | identity_redaction              | screenshot | notes         |
| -------- | ------ | ----- | ---------------------------- | --------------------------------------- | ------------------------------------ | ------------------------------- | ---------- | ------------- |
| 599x900  | en-US  | light | empty                        | authenticated-route / tests/visual/chat | PASS / FAIL / Blocked / Not Captured | dom-only / not-needed-synthetic | path or —  |               |
| 600x900  | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 899x900  | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 900x900  | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 1279x900 | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 1280x900 | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 1440x900 | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 1024x768 | …      | …     | …                            | …                                       | …                                    | …                               | …          |               |
| 768x1024 | …      | …     | sidebar-mobile-closed / open | …                                       | …                                    | …                               | …          | pair required |
| 390x844  | …      | …     | sidebar-mobile-closed / open | …                                       | …                                    | …                               | …          | pair required |

Manual assistive / zoom / touch rows (human):

| check                          | result                     | notes |
| ------------------------------ | -------------------------- | ----- |
| 200% zoom                      | PASS / FAIL / Not Captured |       |
| prefers-reduced-motion         | PASS / FAIL / Not Captured |       |
| forced colors                  | PASS / FAIL / Not Captured |       |
| keyboard-only operation        | PASS / FAIL / Not Captured |       |
| screen-reader announcements    | PASS / FAIL / Not Captured |       |
| touch actions                  | PASS / FAIL / Not Captured |       |
| mobile soft-keyboard safe area | PASS / FAIL / Not Captured |       |

When Vite/Go/Bot are unavailable, mark live geometry and authenticated rows
`Blocked: services unavailable` / `Not Captured`. Do not invent PASS.

## Dedicated typecheck

From `apps/web/`, `npm run type-check` checks the application, not the Chat fixtures. Also run the fixture type-check from `apps/web/`:

```bash
npx vue-tsc --noEmit -p tests/visual/chat/tsconfig.json
```
