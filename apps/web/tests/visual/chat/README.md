# Chat visual fixtures

Test-only Vite harness for deterministic Chat transient states. Production source
must never import or register this tree. Authenticated `/chat` remains the
integration authority for login, route guards, and real sidebar flows.

Harness URL shape:

```text
/tests/visual/chat/?state=<key>&locale=<locale>&theme=<theme>
```

[fixture-registry.ts](fixture-registry.ts) defines the accepted dimensions:

- `state`: `CHAT_VISUAL_FIXTURE_KEYS` covers home, sidebar, history, routing,
  attachments, streaming, reports, logs and progress. The separate
  `AGENT_LIFECYCLE_VISUAL_FIXTURE_KEYS` covers task and delivery states.
- `locale` and `theme`: see `CHAT_VISUAL_LOCALES` and `CHAT_VISUAL_THEMES`.
  This harness exercises light and dark explicitly; system-following needs
  separate browser verification.

Unknown state/locale/theme render a fixture error and make evidence invalid —
there is no silent default.

Harness evidence label: `fixture_source=tests/visual/chat`  
Authenticated evidence label: `fixture_source=authenticated-route`

Never label harness captures end-to-end. jsdom/Vitest never substitutes for the
browser geometry check below.

## Evidence directories

Run the matrix scripts from `apps/web/` after starting Terminal A below.
Each script calls [new-evidence-run.sh](../new-evidence-run.sh) to create a
private `.codex/evidence/frontend-v2/<matrix>/run-XXXXXXXX/` and prints its
absolute path to stderr. Counts, paired files and review records apply to
**that run only**. Failed runs remain incomplete. Never merge their files with
another run, clear a previous directory or overwrite a human review.

The helper rejects symlinked path components and both obsolete overrides,
`PHYTOMNI_VISUAL_EVIDENCE_DIR` and `PHYTOMNI_VISUAL_OUTPUT_DIR`. Unset them;
do not redirect captures to another directory. Keep evidence out of Git.
Use the [shared QA rules](../../../../../docs/frontend-design-system.md#visual-qa-runbook)
for the baseline matrix and result labels.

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
comes from `data-chat-mode` on the single root. Missing, empty and unknown
values fail the measurement; do not infer a mode. `evidence.fixtureSource` is
`authenticated-route` for `chat-root` and `tests/visual/chat` for
`chat-visual-root`. The label identifies the rendered surface, not proof of
authentication. Verify path and identity redaction separately.

New conversations default to Expert. Use `expert-auto-empty` to exercise its
quick-select row and `instant-empty` to check that the row is absent. Generic
`empty` is an Instant fixture, not the live default.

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
checks only the new run and fails unless both
exact file counts and every PNG/geometry pair are present.

Evidence filename matrix:

```text
chat__<state>__<W>x<H>__<locale>__<theme>.png
chat__<state>__<W>x<H>__<locale>__<theme>.geometry.json
```

Closed and open mobile are different exact states — never infer one from the other
(`sidebar-mobile-closed` / `sidebar-mobile-open`).

The complete matrix can be captured in one deterministic run. Outputs are
ignored under `.codex/evidence/frontend-v2/responsive-continuity/run-XXXXXXXX/` and retain
the evidence label `fixture_source=tests/visual/chat`:

```bash
./tests/visual/chat/capture-home-matrix.sh
```

Inspect all 232 responsive-continuity PNGs individually and record
one filename/result row in the ignored `visual-review-ledger.md`. Check locale,
theme, one title/header, controls inside the viewport, Footer clearance, Cases
reachability, Agent order/labels, available workflow media and intentional text-only previews, no horizontal overflow,
compact disclosure containment, and each history title-only/loading/empty/error
state. Use `Needs Verification` for unsupported browser modalities; never claim
authenticated or production acceptance from synthetic captures.

## Focused interaction refinement matrix

`./tests/visual/chat/capture-refinement-matrix.sh` writes a separate run under
`chat-home-visual-refinement/refinement/`. It captures 390x844, 1440x900 and
2560x1440 × light/dark × Start New selected, Explore Agents selected,
Instant selected, autonomous Expert and selected-Agent Expert (30 PNGs).
Each image requires passing geometry/refinement JSON and individual review.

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

Before capture the script checks all of `apps/web/` for staged, unstaged and
non-ignored untracked files, including the Composer, fixture registry and
capture tools. It does not verify ignored inputs, other directories, changes
during capture or which code Vite already loaded. Run Vite from the same
clean checkout and restart it after source changes. The output is under
`.codex/evidence/frontend-v2/unified-attachments/run-XXXXXXXX/`. Before every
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

Each geometry record's `evidence` object includes `fixtureSource`, the Git
`sourceSha`, the geometry/style script hashes and the hash of the test contract
for `unified-attachments-v1`. Compare these with the checkout under review;
an upload-style result alone does not establish geometry.

## Agent lifecycle acceptance matrix

The lifecycle states listed in `AGENT_LIFECYCLE_VISUAL_FIXTURE_KEYS` exercise
preparation, partial and final results, failure, delivery, confirmation and log
handling. They render the production `ChatMessageContent`, `ChatActivity`,
`ChatAnalystLog`, `ResultArchiveDelivery` and `ConfirmWidget`
paths without a network or real task data.

Start the fixed-port Vite server, then run from `apps/web/`:

```bash
./tests/visual/chat/capture-agent-lifecycle-matrix.sh
```

The script captures all 15 states at `390x844` and `1440x900` in light and dark
themes: exactly 60 PNGs, 60 geometry records, and 60 lifecycle-style
records under the ignored
`.codex/evidence/frontend-v2/agent-lifecycle/run-XXXXXXXX/` directory. Geometry and semantic
style assertions must pass before each screenshot. The style contract checks
horizontal containment, unclipped controls, visible status or log semantics,
terminal-only empty copy, and a 24 CSS pixel minimum control target without
locking exact colors. For the artifact fixture, the capture script also waits
for at least one successfully decoded artifact image; other states may contain
no images.

A complete run creates its own `visual-review-ledger.md` with one row per PNG.
Geometry starts at `PASS` because the script asserted it; `manual_review`
starts at `Pending`. Inspect every PNG individually before sharing a review
packet. Record each result and a concise note. Fix failures and recapture in
a new run; never reset an existing ledger.

## Wait-progress matrix

`./tests/visual/chat/capture-wait-cot-matrix.sh` captures eight progress states
at nine viewports in both locales and themes (288 PNGs). It checks readiness
and the progress indicator, not geometry. Its ledger starts with
`n/a-wait-cot` for geometry and `Pending` for manual review. New runs live in
`.codex/evidence/frontend-v2/wait-progress-cot/harness/run-XXXXXXXX/`.
Leave older captures outside this tree in place.

## Accessibility modality evidence

Keyboard, zoom, reduced-motion, and forced-colors checks belong in the
ignored `modality-review-ledger.md` beside the responsive-continuity captures.
Use synthetic fixture URLs here. For a separate authenticated row, follow the
redaction protocol below before every snapshot or evaluation. Each row includes the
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
BROWSER=none ./node_modules/.bin/vite --mode dev --host 127.0.0.1 --port 5174 --strictPort
```

## Terminal B — harness capture

Each example starts at the repository root in a fresh shell. Failure to create
the run directory stops capture. Keep the authenticated session open between examples.

```bash
cd apps/web
set -e
set -o pipefail
run_dir="$(bash tests/visual/new-evidence-run.sh chat-fixture)"
agent-browser --session phy-v2-fixture set viewport 1440 900
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=empty&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture snapshot -i -c
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__empty__1440x900__en-US__light.geometry.json"
test -s "$run_dir/chat__empty__1440x900__en-US__light.geometry.json"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot "$run_dir/chat__empty__1440x900__en-US__light.png"
agent-browser --session phy-v2-fixture close
```

### Deterministic mobile navigation pair

```bash
cd apps/web
set -e
set -o pipefail
run_dir="$(bash tests/visual/new-evidence-run.sh chat-fixture)"
agent-browser --session phy-v2-fixture set viewport 390 844
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-closed&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json"
test -s "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.png"
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-open&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json"
test -s "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-fixture screenshot "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.png"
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
run_dir="$(bash tests/visual/new-evidence-run.sh chat-authenticated)"
agent-browser --session phy-v2-auth set viewport 1440 900
agent-browser --session phy-v2-auth open 'http://127.0.0.1:5174/chat'
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth snapshot -i -c
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__empty__1440x900__en-US__light.geometry.json"
test -s "$run_dir/chat__empty__1440x900__en-US__light.geometry.json"
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot "$run_dir/chat__empty__1440x900__en-US__light.png"
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
```

### Authenticated cited Cases

Use the isolated development account and redaction protocol above. On
`/chat`, open Review or Brief Gene from Cases. After the references load,
run these checks instead of the `/chat`-only assertions:

```bash
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-cited-case.js
```

Only `/cases/review-agent` and `/cases/brief-gene-agent` are accepted.
The check verifies the matching report, reference links, transcript geometry
and CTA, including whether another panel intercepts input at the center of
the transcript or Ask button. Exercise the last reference, keyboard and pointer scrolling, refresh
and Back separately. Back must restore the original draft and case cards.
After Ask, check that Back twice restores the first draft and Forward twice
restores the second one. Selecting a conversation from a case must leave the
case without resetting that conversation's draft.
Redact again immediately before each screenshot. Use a fresh
`authenticated-cases` run and the shared QA matrix; do not capture session data.

#### Report scroll isolation

Check both Review and Brief Gene. Use **real input** between two measurements;
assigning a scroll position can prepare a target but cannot prove the input
worked. From `apps/web/`, after the route, identity and report checks above,
load the probe on each new page. For example, with a visible desktop sidebar:

```bash
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/report-scroll.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval 'window.finishScroll = window.beginReportScrollCheck("history"); true'
```

Wheel down over the visible history list in the same browser. For automation
use a driver that targets the pointer, e.g. Playwright's `page.mouse.move(x, y)`
inside the list followed by `page.mouse.wheel(0, 370)`. In agent-browser 0.27.0
the CLI wheel event landed at (0, 0) even after hover. Do not use it to
verify a nested scroll area. Once motion settles, repeat redaction and
consume the measurement:

```bash
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval 'window.finishScroll()'
```

- At 1440×900, use enough synthetic conversations for the history list to
  overflow. Alternate vertical wheel input over `history` and `report`
  (the transcript). Also swipe the history list with touch input.
- At 390×844 and 320×568, bring the first horizontally overflowing cited
  table into view **before** measuring. For `table`, wheel horizontally
  (e.g. `page.mouse.wheel(400, 0)` over the visible part of the table),
  reverse to the start, then swipe left. Check that the last column is
  reachable. Recheck the last reference and Ask button.
- After scrolling more than 200 px, wait for the Back to top button in
  the header and rerun `assert-cited-case.js` after redaction. Check both
  horizontal table positions. Verify the button clears the report, the
  Ask action and header controls. Click or keyboard-activate it and check
  the transcript returns to zero without moving the sidebar or leaving the
  case. Record overlap independently of scroll reachability.
- For each gesture take a new baseline. The probe rejects no movement,
  replaced containers and movement on other axes or ancestors. Record the
  returned offsets, direction, input type (including emulation), browser,
  viewport and result in the run's modality ledger. A missing input method
  is `Needs Verification`, not a pass. Never record identity or report text.

The [standalone reports](../ui-remediation/README.md) use the same probe with
their own scroll root and no account.

### Authenticated closed/open mobile pair

```bash
cd apps/web
set -e
set -o pipefail
run_dir="$(bash tests/visual/new-evidence-run.sh chat-authenticated)"
agent-browser --session phy-v2-auth set viewport 390 844
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json"
test -s "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.geometry.json"
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot "$run_dir/chat__sidebar-mobile-closed__390x844__en-US__light.png"
agent-browser --session phy-v2-auth reload
agent-browser --session phy-v2-auth wait '[data-testid=chat-root]'
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-chat-path.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth click '[data-testid=chat-sidebar-trigger]'
agent-browser --session phy-v2-auth wait --fn "(() => { const root = document.querySelector('[data-testid=chat-root]'); const action = document.querySelector('[data-testid=chat-primary-action]'); if (!root || !action || root.dataset.sidebarDrawerState !== 'open') return false; const rect = action.getBoundingClientRect(); const style = getComputedStyle(action); const animations = root.getAnimations ? root.getAnimations({ subtree: true }) : []; return rect.left >= 0 && rect.right <= innerWidth && rect.width > 0 && rect.height > 0 && style.display !== 'none' && style.visibility !== 'hidden' && Number(style.opacity) === 1 && animations.every((item) => item.playState === 'finished'); })()"
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json"
test -s "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.geometry.json"
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/assert-geometry.js
agent-browser --session phy-v2-auth eval --stdin < tests/visual/chat/redact-identity.js
agent-browser --session phy-v2-auth screenshot "$run_dir/chat__sidebar-mobile-open__390x844__en-US__light.png"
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

Required boundary pairs and the four baseline viewports:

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
run_dir="$(bash tests/visual/new-evidence-run.sh chat-boundary)"
# Example boundary row (harness). Authenticated rows use phy-v2-auth + redact.
agent-browser --session phy-v2-fixture set viewport 899 900
agent-browser --session phy-v2-fixture set media light
agent-browser --session phy-v2-fixture open 'http://127.0.0.1:5174/tests/visual/chat/?state=sidebar-mobile-closed&locale=en-US&theme=light'
agent-browser --session phy-v2-fixture wait --fn "document.querySelector('[data-testid=chat-visual-root]')?.dataset.fixtureReady === 'true'"
agent-browser --session phy-v2-fixture eval --stdin < tests/visual/chat/measure-geometry.js | tee "$run_dir/chat__sidebar-mobile-closed__899x900__en-US__light.geometry.json"
test -s "$run_dir/chat__sidebar-mobile-closed__899x900__en-US__light.geometry.json"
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
./node_modules/.bin/vue-tsc --noEmit -p tests/visual/chat/tsconfig.json
```
