# OAuth Manager HTTP API specification

The [OpenAPI contract](2026-12-12-oauth-manager.openapi.yaml) specifies request schemas, response schemas, and operation ownership by listener. This document specifies authentication, behavior, and state transitions that the schema alone cannot express. All hosts below are deployment examples.

## Listener map

| Listener | Port setting and default | Client | Routes |
| --- | --- | --- | --- |
| Manager | `OAUTH_MANAGER_PORT=8080` | Installed UI through Deploy Commander | `GET /`, static assets, `GET /healthz`, and `/api/v1/oauth/*`. |
| Extension | `OAUTH_EXTENSION_PORT=8082` | Deploy Commander's extension bridge | `POST /commander/extensions/oauth`. |
| Callback | `OAUTH_CALLBACK_PORT=8081` | Browser and health probe through Corvo | `GET /oauth/callback`, `GET /oauth/callback/start/{launch_token}`, and `GET /oauth/callback/return/{binding}`. |

Validate that all three configured ports are distinct integers from 1 to 65535. Each `http.Server` receives its own mux and middleware. Routes absent from that listener return `404`. The manager's static asset and SPA handlers must preserve `404` for API and OAuth namespaces they do not own. Corvo reaches only the callback listener, Deploy Commander's manager redirect targets only the manager listener, and the registered extension URL targets only the extension listener.

## Manager UI API

The installed UI uses the interface helper's `Caller.generateTokenManager()` and attaches an in-memory `Authorization: Bearer <manager-token>` to same-origin requests. The manager listener sends the token to the trusted Commander `/api/v1/auth/inspect` endpoint using the address from the approved Commander connection. Validate the returned manager ID and a verified human ID in the same namespace as extension `user.id`. An unverified, expired, mismatched, or user-less bearer receives `401`. Inspection outages or an unsupported mapping receive `503`. The existing guide documents an optional `subject` without specifying its equality to extension `user.id`. Confirm the contract on the target Commander version before using the claim to authorize access. [Manager Tokens](../../integrations/MANAGER_INTERFACE_GUIDE.md#manager-tokens) · [Token inspection](../../integrations/COMMANDER_MANAGER_INTEGRATION_GUIDE.md#database-inspection-and-administration)

| Request | Success | Behavior |
| --- | --- | --- |
| `GET /api/v1/oauth/config` | `200 {"callback_base_url":"https://oauth.example.com/oauth/callback"}` | Return the approved callback base URL for display. |
| `GET /api/v1/oauth/authorization-attempts/{authorization_id}?calling_manager_id={uuid}` | `200 {"authorization_id":"…","status":"succeeded","expires_at":"…"}` | Scope to the verified user, calling manager, and attempt. Return only the attempt ID, terminal or pending status, and expiry. Return `404` for missing or foreign attempts. |
| `GET /api/v1/oauth/authorizations?limit=50&cursor=…` | `200 AuthorizationPage` | List the verified user's authorizations across their calling managers. Order by `(calling_manager_id, token_name)`. |
| `DELETE /api/v1/oauth/authorizations/{authorization_id}` | `200 RemovalResult` | Scope lookup to the verified user and require the same current generation under the identity lock. Return `404` for another user, a stale generation, or an absent authorization. |
| `GET /healthz` | `204` or `503` | Credential-free readiness for the private deployment health check. |

Management responses contain summaries only. The private manager UI presents the calling manager ID when the SDK cannot resolve a display name. Display the actual `callback_url` on each authorization and the callback base URL in manager settings.

## Extension API

Callers discover `kind: oauth` through the Deploy Commander SDK and invoke the owning manager with `callExtension(ownerManagerId, metadata)`. Backend callers with a human-bound manager bearer use the corresponding Commander extension API. The port accepts the bridge POST with HMAC-SHA256 of the exact request bytes in `X-Commander-Extension-Signature: sha256=<hex>`. It checks the recipient, verifies the timestamp is within 60 seconds, and inserts a unique replay claim before dispatch. A verified human `user.id` is mandatory. Commander forwards the returned status, content type, and standard base64 body. The bridge has a 10-second deadline and a 1 MiB request and response limit. [Commander extension contract](../../integrations/COMMANDER_MANAGER_INTEGRATION_GUIDE.md#commander-extensions)

All metadata objects contain one `operation` and the fields for that operation. Unknown metadata fields, including caller or user identity fields, return `400`. The scope comes from the signed `(user.id, calling_manager_id)` for all six operations. Consumer authorization lists order by `token_name` within that scope.

| `operation` | Request fields besides `operation` | Success | Domain errors |
| --- | --- | --- | --- |
| `get_authorization_url` | `AuthorizationInput` | `200 AuthorizationStart` | `400` for invalid provider or token-name input. |
| `get_token` | `token_name` | `200 AccessToken` | `404` for missing token, `409` when reauthorization is required, `503` for a retryable refresh failure. |
| `get_token_status` | `token_name` | `200 AuthorizationStatus` | `404` for missing token. An expired token still has a status. |
| `list_tokens` | Optional `limit`, `cursor` | `200 AuthorizationPage` | `400` for invalid pagination. |
| `cancel_authorization` | `authorization_id` from initiation | `200 {"cancelled":true}` | `404` for a missing or foreign attempt, `410` for an expired attempt, `409` if the attempt already settled as succeeded, failed, or superseded. Repeat cancellation of the same live retained attempt returns `200`. |
| `remove_token` | `token_name` | `200 RemovalResult` | `404` when neither a token nor a live pending attempt exists. Removing a pending attempt invalidates it even when no active token exists. |

### Authorization input

| Field | Type | Required and validation |
| --- | --- | --- |
| `token_name` | String | Required. Case-sensitive, 1–128 UTF-8 bytes, without control characters or surrounding whitespace. |
| `client_id` | String | Required, 1–1024 UTF-8 bytes. |
| `client_secret` | String | Required for `client_secret_basic` and `client_secret_post`, maximum 4096 UTF-8 bytes. Omit for `none`. |
| `authorization_url` | HTTPS URL | Required. Browser destination, with reserved OAuth query names checked. |
| `token_url` | HTTPS URL | Required. Subject to the outbound SSRF policy. |
| `revocation_url` | HTTPS URL | Optional. Subject to the same outbound policy. |
| `issuer` | HTTPS URL | Optional. Requires an exact matching callback `iss` whenever supplied. |
| `scopes` | String array | Optional, defaults to `[]`. Deduplicate while preserving order. A scope token cannot contain whitespace or control characters. |
| `authorization_parameters` | Object of string values | Optional, defaults to `{}`. Reject reserved keys in this object and in the fixed authorization URL query, including `client_id`, `client_secret`, `redirect_uri`, `response_type`, `response_mode`, `scope`, `state`, `code_challenge`, `code_challenge_method`, `code_verifier`, `request`, and `request_uri`. |
| `client_authentication_method` | Enum | Required. `client_secret_basic`, `client_secret_post`, or `none`. |
| `return_url` | String | Optional and deprecated. Accepted but ignored for compatibility with earlier callers. |
| `automatic_refresh` | Boolean | Optional, defaults to `false`. Controls recurring jobs. Get Token may refresh on demand independently. |

Require absolute HTTPS URLs without userinfo, fragments, or opaque URI syntax. Authorization, token, and revocation endpoints use external addresses. Server-side provider traffic resolves and validates DNS at dial time, blocks nonpublic and special-use networks, pins the verified IP while retaining TLS verification for the original hostname, and rejects redirects. Isolate provider transport from the separately configured trusted Commander inspection client. [OWASP SSRF Prevention Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)

### Initiation response example

```json
{
  "authorization_id": "8d4f97cc-fc54-4dba-92bf-1686fad23b45",
  "authorization_url": "https://oauth.example.com/oauth/callback/start/7c5_Zh6RpkKzH6akvF9xDfj3nfG5YK4QorOLrfwY3gA",
  "callback_url": "https://oauth.example.com/oauth/callback/return/v1-OB2uHqNw7nD0QG0yZwbT7n7hrY44q0oTEddpPlw-_DE",
  "expires_at": "2026-12-12T17:45:00Z"
}
```

The calling manager registers `callback_url` with the OAuth provider before opening `authorization_url` in the user's browser. A callback binding is versioned and stable across attempts and deployments for the same Corvo origin, signed calling manager, canonical authorization and token endpoint pair, client ID, and optional issuer. Use an unambiguous encoding followed by SHA-256 and unpadded base64url. It contains no credential or attempt data. Changing the hostname or binding inputs changes the exact provider registration URI. [OAuth mix-up defense](https://www.rfc-editor.org/rfc/rfc9700.html#section-4.4.2)

### Shared types and errors

| Type | Fields |
| --- | --- |
| `AuthorizationStatus` | `authorization_id` UUID, `calling_manager_id` UUID, `token_name` string, `status` (`authorized`, `expired`, `reauthorization_required`), `token_type` string, `granted_scopes` string array, `expires_at` nullable RFC 3339 timestamp, `automatic_refresh` boolean, `next_refresh_at` nullable RFC 3339 timestamp, `last_refresh_at` nullable RFC 3339 timestamp, `last_refresh_error` nullable `RefreshError`, `callback_url` HTTPS URL, `created_at` and `updated_at` RFC 3339 timestamps. |
| `AuthorizationPage` | `items` array of `AuthorizationStatus`, `next_cursor` string or null. The default page size is 50 and the maximum is 100. A page may be shorter to honor the bridge response size limit. The cursor encodes the last row's ordering key and carries no credentials. Reapply the verified scope on every page. |
| `AccessToken` | `access_token` string, `token_type` string, `granted_scopes` string array, `expires_at` nullable RFC 3339 timestamp. Use returned access credentials only for the requested manager's work. |
| `RemovalResult` | `removed` boolean, `pending_authorization_cancelled` boolean, `revocation` (`revoked`, `unsupported`, `unavailable`, `not_applicable`). Local removal succeeds even when the provider cannot confirm revocation. |
| `RefreshError` | `network_error`, `rate_limited`, `provider_unavailable`, `invalid_grant`, `invalid_client`, `invalid_response`, or `missing_refresh_token`. Use fixed display text for each value. |
| `ErrorResponse` | `{"error":{"code":"<stable-code>","message":"<safe-message>"}}`. Never serialize a raw provider body, error, or request. |

| Status | Common error code |
| --- | --- |
| `400` | `invalid_request` |
| `401` | `unauthenticated` |
| `403` | `human_identity_required` for a valid signed extension envelope with `user:null` |
| `404` | `not_found` |
| `409` | `request_replayed`, `authorization_not_pending`, or `reauthorization_required` |
| `410` | `authorization_expired` |
| `413` | `payload_too_large` |
| `415` | `unsupported_media_type` |
| `500` | `internal_error` |
| `503` | `unavailable` or `refresh_retryable`, optionally with `Retry-After` seconds |

Use `application/json` for private API request bodies and JSON responses. Apply `Cache-Control: no-store` to API responses carrying tokens, launch links or authorization status. Private APIs never return client secrets, refresh tokens, raw state, or provider payloads.

## Public browser API

| Request | Success | Failure |
| --- | --- | --- |
| `GET /oauth/callback` | `204` and `X-OAuth-Manager-ID` for deployment verification. | `503` if callback readiness is unavailable. |
| `GET /oauth/callback/start/{launch_token}` | `200 text/html` with a user-activated provider authorization link. Bind an independent `Secure`, `HttpOnly`, `SameSite=Lax` cookie to the attempt. Use a cryptographically random 32-byte launch token encoded as unpadded base64url. | `404` for unknown or invalid token. `410` for a known expired attempt. No redirect on invalid requests. |
| `GET /oauth/callback/return/{binding}?state=…&code=…` | `200 text/html` completion page after success or accepted provider denial. The provider may supply `error` in place of `code`. Check a configured `issuer` against `iss`. The page clears consumed query parameters with `history.replaceState`. | `400` for malformed query, invalid browser or callback binding, or issuer mismatch. `410` for a known expired or already handled attempt. `502 text/html` generic completion page for code exchange failure. No `Location` header on completed callbacks. |

Validate exactly one `state` and exactly one of `code` or `error`, with at most one `iss`. Check state, cookie, callback binding, phase, expiry, and issuer before any OAuth code exchange. Support the authorization code query response mode. Store only digests for browser and state values. Use `Cache-Control: no-store` and `Referrer-Policy: no-referrer` on browser responses. App and Corvo logging must omit OAuth paths containing launch tokens and callback query strings. The callback origin serves only the routes in this table.
