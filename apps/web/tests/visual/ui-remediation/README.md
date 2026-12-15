# UI remediation visual fixtures

This isolated harness serves `/tests/visual/ui-remediation/?state=<key>&locale=<locale>`. States are `change-password`, `markdown`, `review`, `brief-gene`, `cases`, `review-preview`, and `brief-gene-preview`; locales are `en-US` and `zh-CN`. Missing or invalid parameters render a visible error and never become ready.

The harness imports production components but has a sanitized, synthetic fixture boundary: it starts a fresh Pinia, uses `researcher@example.test`, has no production guards or runtime plugins, and is not imported by production source.

From `apps/web/`, start the fixture server with
`BROWSER=none ./node_modules/.bin/vite --mode dev --host 127.0.0.1 --port 5175 --strictPort`.
Run `./tests/visual/ui-remediation/capture-matrix.sh` from the same directory
in another terminal. Leave `PHYTOMNI_VISUAL_OUTPUT_DIR` and
`PHYTOMNI_VISUAL_EVIDENCE_DIR` unset. Each attempt has a separate browser
session and writes to the fresh directory printed on stderr:
`.codex/evidence/frontend-v2/ui-remediation/run-XXXXXXXX/`.

The script defines 16 rows. Each saves a PNG, contract JSON, browser errors
and console output. Keep the review ledger in the same run directory.
Follow the [shared QA rules](../../../../../docs/frontend-design-system.md#visual-qa-runbook)
for result labels and the baseline matrix.

Change Password, Review and Brief Gene reserve a row for the fixture label.
Check the entire password Footer fits at both capture sizes. For the long
reports, only the demo shell scrolls. These standalone views do not represent
the authenticated [Cases routes](../chat/README.md#authenticated-cited-cases).

After `assert-contracts.js` passes, use the [scroll isolation probe](../chat/README.md#report-scroll-isolation)
with owner `report` on both reports at 1190×903 and 390×844. Use a separate
fixture session and omit the authenticated redaction steps. Tab to Back,
press PageDown and Home, then wheel and swipe vertically over the report.
Repeat the wheel check midway. Press End with focus inside the shell and
verify the final reference and Footer are fully visible. Check each input
separately and record offsets and any unsupported modalities.

Inspect every PNG personally and record `filename | result (PASS/FAIL/Needs Verification) | notes` in the ignored review ledger. Only images marked `PASS` in that ledger may be offered for human review. Capturing evidence does not itself record PASS. The BriefGene fixture is the admitted `Os01g0177400` result; visual acceptance still requires the browser capture and self-review steps.
