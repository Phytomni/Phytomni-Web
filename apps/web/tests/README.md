# apps/web tests

## Run

From `apps/web/`, after `npm ci`:

```bash
npm test           # interactive watch mode
npm run test:run   # guarded one-shot run, no coverage threshold
npm run coverage   # G12: guarded run, coverage thresholds and reports
```

The optional `npm run test:ui` script needs `@vitest/ui`, which is not
a project dependency. The gate does not use the UI or the raw scripts.

## Layout

```
tests/
├── setup.ts                  # global stubs (i18n / pinia / element-plus / localStorage + cookies reset)
├── unit/
│   ├── utils/                # pure func unit tests
│   └── api/                  # API client unit tests (axios mock)
└── component/                # Vue component mount tests (@vue/test-utils)
```

## Test discovery and coverage

[Vitest configuration](../vitest.config.mts) controls two separate lists:

- `test.include` collects `*.spec.ts` and `*.test.ts` under `tests/unit/`
  and `tests/component/`. Tests under `src/` are not collected.
- `coverage.include` selects source files for the aggregate thresholds:
  80% for lines, functions and statements, 75% for branches. These are
  neither per-file minimums nor a measurement of the entire application.

For example, [chat API tests](unit/api/chat.spec.ts) exercise routing,
cancellation, reactions and retries even though `src/api/chat.ts` is not
in the coverage list.

## Adding a test

1. Put unit/API tests in `tests/unit/<category>/` and mounted component
   tests in `tests/component/`. Use the naming patterns above.
2. Run `npm run test:run` and confirm the new spec is collected.
3. Run `npm run coverage`. If changing the measured source set, review the
   coverage report and explain the change in the PR.
