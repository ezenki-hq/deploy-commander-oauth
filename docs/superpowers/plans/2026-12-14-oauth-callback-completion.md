# OAuth Callback Completion Implementation Plan

> **For agentic workers**
> Use `superpowers:executing-plans` in Luna. Record verified progress in this plan and compare the final change with all tasks before reporting completion.

**Goal** — Finish authorization on the existing Corvo callback, return a result to a live Commander calling manager, and remove the installer's return URL field.

**Architecture** — The Go callback renders the outcome it commits. A Commander child interface checks the stored attempt via the authenticated manager listener and returns the outcome through the SDK.

**Tech stack** — Go, PostgreSQL, React, TypeScript, Deploy Commander Interface SDK, Corvo.

**Design** — [OAuth callback completion](../specs/2026-12-14-oauth-callback-completion-design.md)

## Global constraints

- Preserve the Corvo host, route prefixes, browser and state validation, PKCE, token exchange, and signed credential-retrieval path.
- Keep the public callback, private manager API, and private extension listeners separate.
- Keep OAuth credentials, upstream error payloads, and raw state out of completion HTML and SDK results.
- Preserve pending attempts created by an earlier release and existing installer edits. Use an isolated implementation worktree if needed to keep the current uncommitted installer changes independent.

## Task 1. Complete authorization on Corvo

**Files** — `internal/oauth/authorization.go`, `internal/oauth/provider.go`, `internal/httpserver/public.go`, `cmd/server/main.go`, `ent/schema/oauthstate.go`, generated Ent files, and the corresponding storage, OAuth, and HTTP tests.

- [ ] Replace the callback's URL result with a typed outcome. Use `succeeded`, `denied`, and `failed` for validated provider results. Add `denied` to the Ent phase enumeration and verify the existing migration path upgrades a populated database. Retain `failed` for exchange failures and previously stored failures. Settle denial and exchange failure before showing completion, and detect races with cancellation or supersession. Preserve the existing atomic claim, expiry, and token finalization checks.
- [ ] Render a final HTML page on the registered callback endpoint. Show success on `200`, provider denial on `200`, and a generic provider exchange failure on `502`. Keep existing invalid, expired, and replay errors. Preserve `Cache-Control: no-store` and `Referrer-Policy: no-referrer`. After a handled callback, clear consumed callback query parameters from the address bar with `history.replaceState` on the same page. The final response carries no `Location` header.
- [ ] Make `return_url` optional and deprecated in initiation input. Decode and ignore it even if an earlier client sends it. Remove return URL validation, field use in encrypted flow data, and runtime parsing of `OAUTH_ALLOWED_RETURN_URLS`. Confirm older encrypted flows with an extra legacy field still decode and finish.
- [ ] Verify unchanged provider callback URLs, successful and denied flows without a `Location` header, query cleanup, expiry and replay behavior, and no callback secrets or provider diagnostic text in completion HTML.

## Task 2. Return the result to the calling manager

**Files** — `internal/oauth/authorization.go`, `internal/httpserver/manager.go`, `web/manager/src/main.tsx`, `web/manager/src/api.ts`, the authorization child view, and related tests.

- [ ] Add private `GET /api/v1/oauth/authorization-attempts/{authorization_id}?calling_manager_id={uuid}`. Reuse the manager listener's verified human authentication. Scope lookup to verified `user_id`, `calling_manager_id`, and attempt ID. Return only `authorization_id`, `status`, and `expires_at`. Use `pending` for live pre-completion phases, distinguish `succeeded`, `denied`, `failed`, `cancelled`, `superseded`, and `expired`, and return `404` for missing or foreign IDs. Handle attempts purged at expiry by ending the child wait at its known expiry. Use the current persisted phase to avoid treating a previous token for the same name as success.
- [ ] Enter the child view only when `getCallingManager()` reports a parent and `getMetadata()` contains `purpose: "oauth-authorization"` plus the initiation response's `authorization_id`, `authorization_url`, and `expires_at`. Validate the UUID and deadline, verify the attempt using the authenticated endpoint, and require the launch URL's origin and path to match the configured callback base and its `/start/{launch_token}` route.
- [ ] Open consent in a new top-level window from an explicit click. Keep a handle where supported, clear the popup's opener before navigating to Corvo, and show a usable launch action if the browser blocks or detaches the popup. Poll the private status endpoint while the child is active, using the current SDK manager token, bounded retries and an abort on teardown.
- [ ] On a verified terminal result, close the popup if the handle still permits it and call `wire.close({ manager: managerId, ok: true, result: { authorization_id, status } })` once. Use failed RPC responses for handoff failures. Keep the result visible on direct callback visits and where the browser detaches the window. Use existing authenticated `get_token` for token retrieval.
- [ ] Verify a real or stubbed Commander parent receives the exact attempt result on success and denial. Verify foreign user and manager attempts, concurrent attempts, expiry, blocked popups, and detached window handles. Confirm the regular OAuth Manager view still opens without child metadata.

## Task 3. Remove installer input and document the new flow

**Files** — `web/installer/src/App.tsx`, `web/installer/src/deployment.ts`, `tests/installer.test.ts`, `OAUTH_EXTENSION_GUIDE.md`, `README.md`, and the OAuth Manager API, storage, and OpenAPI specifications.

- [ ] Remove the textarea, its state, `DeploySettings.allowedReturnURLs`, and `OAUTH_ALLOWED_RETURN_URLS` from new deployment environments. Keep the state lifetime validation and exercise deployment without a return URL. Coordinate the updated installer with the corresponding server image.
- [ ] Update the published contract and calling-manager example with `wire.startInterface`, child metadata, `child.close`, and `get_token`. Explain the standalone completion page, legacy request field behavior, and caller migration from the previous redirect.
- [ ] Run Go package and PostgreSQL integration checks, npm tests, typecheck, formatting, OpenAPI validation, both workspace builds, and `git diff --check`. Verify browser completion in both standalone and child flows and report any Commander or provider behavior that could only be checked with a stub.
