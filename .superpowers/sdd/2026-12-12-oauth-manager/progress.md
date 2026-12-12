# SDD ledger — plan: docs/superpowers/plans/2026-12-12-oauth-manager.md

Pre-flight: no shared interfaces. Baseline commit 27b21d2 is the complete pre-existing workspace on branch 2026-12-12-oauth-manager. Existing Corvo and Commander interfaces are declared in the approved contract specifications.

Ruling: use `@redocly/cli` in minimal lint mode with errors as the failure threshold — the inherited OpenAPI is valid OAS 3.1, while Redocly's broader recommended style rules require descriptions the API specification does not require and produce repository-wide stylistic warnings; its OAS parser still performs contract validation.
Task 1: complete (commits 27b21d2..a48423c, tests: bash -lc 'npm run format:check && npm test && npm run validate:openapi && npm run build --workspace @deploy-commander/oauth-manager-installer && npm run build --workspace @deploy-commander/oauth-manager-interface' → exit 0 — ✓ built in 815ms (log: task-1-tests.log))
