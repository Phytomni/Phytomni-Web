# Deep Genome Artifact visual fixture

Test-only Vite route for the current Artifact shell. It mounts the real
`DeepGenomeArtifact` component with the complete i18n boot path and a sanitized
copy of the shipped Os01g0177400 demo report, including long headings, a table,
references, and a local image asset.

URL:

```text
/tests/visual/research/?locale=en-US&theme=light
```

Use `locale=zh-CN` and `theme=dark` for the other evidence pairs. This fixture
does not make authenticated API calls and is not a replacement for the live
authenticated `/chat` → Artifact workflow; it is the deterministic real-content
lane for responsive Artifact geometry and copy review.

`case=scientific` mounts the hand-authored scientific-formatting contract from
the Go testdata directory and its Go-normalized reference fixture. It exercises
ordinary scripts, italics, mixed tables and reference titles without a live agent
or remote resource request. Menu actions are recorded, and PDF/Markdown download
actions delegate to the actual artifact's client-side exporter. Authentication,
server-generated files, copy and history acceptance still need the development product.
The fixture supplies the bounded artifact height normally owned by its product
host so the real shell, rather than a hidden overflowing fixture root, owns
scrolling. `theme=system` uses the existing theme store for media emulation checks.

`case=cif` isolates the original report's CIF marker and authorized public resource
without changing either source file. It uses the actual report renderer and native
3Dmol, with a bounded 30-second readiness deadline for SES generation. Optional
parameters exercise `host=chat` (shared inline renderer), `host=nested` (the actual
fullscreen adaptive shell), `narrow=1` (440px host inside a wide viewport), and
`multiple=1` (image and link forms of the same original CIF). `source=reader` uses
the runtime-only CIF text seam with that public fixture resource; it is explicitly
labelled synthetic and does not establish authenticated Database acceptance.

## Responsive viewport matrix

These nine representative viewports and the boundary smoke widths below
supplement the [shared QA baseline and result labels](../../../../../docs/frontend-design-system.md#visual-qa-runbook).
They are not the output of the four-image contract script.

| Category                           | CSS viewport | Device scale factor | Expected physical capture |
| ---------------------------------- | -----------: | ------------------: | ------------------------: |
| Compact phone                      |      320×568 |                   1 |                   320×568 |
| Modern phone                       |      390×844 |                   1 |                   390×844 |
| Large phone / small tablet         |      480×900 |                   1 |                   480×900 |
| Tablet / small desktop             |     768×1024 |                   1 |                  768×1024 |
| Notebook                           |     1024×768 |                   1 |                  1024×768 |
| Notebook upper bound               |     1366×768 |                   1 |                  1366×768 |
| Desktop display                    |     1440×900 |                   1 |                  1440×900 |
| Desktop upper bound                |    1920×1080 |                   1 |                 1920×1080 |
| Ultra-wide / 4K at 150% OS scaling |    2560×1440 |                 1.5 |                 3840×2160 |

The 4K case uses the CSS-equivalent viewport for a 3840×2160 display at 150%
scaling. Record CSS viewport, locale, theme and scale. Verify the 3840×2160
physical PNG dimensions separately with `file` before claiming 4K capture;
a 2560×1440 CSS viewport alone only establishes layout.

Boundary smoke widths (en-US/light) are: 320, 389, 390, 479, 480, 767, 768,
1024, 1199, 1366, 1367, 1920, and 1921px.

At desktop widths above the reading baseline, the Deep Genome canvas scales
fluidly from 1120px toward 1600px and its report column from 760px toward
1040px; ordinary research artifacts keep the shared reading width.

## Scientific Markdown contract smoke

[capture-contract.sh](capture-contract.sh) runs `case=contract` in en-US at
1440×900 and 390×844, light and dark (four PNGs and four assertion records).
The check includes table, inline and display math. Each formula must keep
accessible MathML out of the visible layout and show the typeset version
with the bundled KaTeX fonts.
Each attempt gets a private browser session and a fresh
`.codex/evidence/frontend-v2/research-contract/run-XXXXXXXX/` directory.
The script prints the path to stderr. Leave both `PHYTOMNI_VISUAL_OUTPUT_DIR`
and `PHYTOMNI_VISUAL_EVIDENCE_DIR` unset; the script rejects output overrides.

Start Vite from `apps/web/` in one terminal:

```bash
BROWSER=none ./node_modules/.bin/vite --mode dev --host 127.0.0.1 --port 5176 --strictPort
```

From `apps/web/` in a second terminal, with no base URL override:

```bash
./tests/visual/research/capture-contract.sh
```

Inspect each image separately. This smoke check does not cover the full
responsive matrix, system theme switching or a logged-in report.
