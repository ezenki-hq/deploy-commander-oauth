# OAuth extension guide for agents

Use the Deploy Commander OAuth extension to connect a human user's provider account and retrieve access tokens for work they authorize. Call it through Deploy Commander from the manager doing that work. Keep the same calling manager and human user throughout the flow because their identity pair scopes every authorization and token.

## Discover and call the extension

1. In the calling manager's authenticated session, discover extensions with `kind: "oauth"`. Select the configured OAuth Manager and use its `manager_id` as the destination. If several instances are available and none is configured, have the operator identify the intended instance before sending provider credentials.
2. Invoke one operation per call. Pass `operation` and its fields in `metadata`. Commander supplies the verified caller and user identities. Unknown metadata fields, including `user_id` and `calling_manager_id`, are rejected.
3. Use a session with a verified human identity. A manager Basic login or a bearer token without a verified human identity cannot perform OAuth operations. The backend returns `403 human_identity_required` for an authenticated Commander request without a human identity.

In a Commander interface, use the SDK with its existing authenticated `wire`:

```ts
import { createExtensionActions } from "@ezenki/deploy-commander-manager-sdk-core";

const oauth = createExtensionActions(wire);
const page = await oauth.getExtensions({ kind: "oauth", limit: 25, offset: 0 });
// Find the configured owner in page.items, fetching more pages if needed.
const response = await oauth.callExtension(oauthManagerId, {
  operation: "list_tokens",
  limit: 10,
});
const body = JSON.parse(
  new TextDecoder().decode(Uint8Array.from(atob(response.body_base64), (c) => c.charCodeAt(0))),
);
// Use response.status to distinguish success from an extension error.
```

A backend agent can use the following Commander API routes with `Authorization: Bearer <human-bound manager token>` and `Content-Type: application/json` for the POST:

| Purpose | Commander API route |
| --- | --- |
| Discover OAuth instances | `GET /api/v1/extensions?kind=oauth&limit=25&offset=0` |
| Look up a configured instance | `GET /api/v1/extensions/{oauthManagerId}` |
| Invoke an operation | `POST /api/v1/extensions/{oauthManagerId}/call` with `{"metadata":{"operation":"list_tokens","limit":10}}` |

Check Commander transport and authentication errors first. A completed invocation returns the extension's `status`, `content_type`, and `body_base64`. When the content type is JSON, decode the standard base64 body as UTF-8 and parse it. Apply the extension status to that decoded body. The private `/commander/extensions/oauth` route is Commander's signed bridge endpoint. [Commander extension contract](docs/integrations/COMMANDER_MANAGER_INTEGRATION_GUIDE.md#commander-extensions)

## Connect a provider account

1. Use a stable, case-sensitive `token_name` for the integration. Keep it to 1–128 UTF-8 bytes without surrounding whitespace or control characters. Obtain the provider's OAuth client configuration.
2. Call `get_authorization_url` with the provider details. The example uses a public OAuth client that supports authorization code flow with PKCE. Use the provider's configured authentication method for a confidential client and supply `client_secret` through the caller's secure credential store.

   ```json
   {
     "operation": "get_authorization_url",
     "token_name": "example-calendar",
     "client_id": "your-registered-client-id",
     "client_authentication_method": "none",
     "authorization_url": "https://provider.example.com/oauth/authorize",
     "token_url": "https://provider.example.com/oauth/token",
     "scopes": ["calendar.read"],
     "automatic_refresh": false
   }
   ```

3. Save the returned `authorization_id` and `expires_at` for the pending attempt. Register the exact returned `callback_url` as the redirect URI on the provider's OAuth client. This is the `/oauth/callback/return/…` URL. Reuse its registration while it stays the same and update the provider whenever it changes.
4. Start OAuth Manager as a Commander child interface with metadata `purpose: "oauth-authorization"` and the initiation response's `authorization_id`, `authorization_url`, and `expires_at`. The child asks the user to continue in a top-level window, where the OAuth Manager `/oauth/callback/start/…` page opens and they complete consent. The registered Corvo callback finishes on its own page, and the child verifies the stored attempt before it closes with the result. For a standalone browser launch, the callback page displays the completion result instead.
5. Handle the child's `authorization_id` and terminal `status` (`succeeded`, `denied`, `failed`, `cancelled`, `superseded`, or `expired`). On success, use the existing authenticated `get_token` operation when the requested work needs an access token. `get_token_status` remains useful for token state, but an older token with the same name does not prove that this attempt succeeded.

The legacy `return_url` initiation field is accepted and ignored during rollout. Older callers that expected OAuth Manager to redirect to their own completion URL should start an OAuth Manager child interface and consume its close result instead.

```ts
const initiation = await callExtension(oauthManagerId, {
  operation: "get_authorization_url",
  ...providerInput,
});

const child = await wire.startInterface({
  manager: oauthManagerId,
  metadata: {
    purpose: "oauth-authorization",
    authorization_id: initiation.authorization_id,
    authorization_url: initiation.authorization_url,
    expires_at: initiation.expires_at,
  },
});
const handoff = await child.close;
if (!handoff.ok) throw new Error(handoff.error?.message ?? "Authorization failed");
const result = handoff.result as { authorization_id: string; status: string };
if (result.status === "succeeded") {
  const token = await callExtension(oauthManagerId, {
    operation: "get_token",
    token_name: "example-calendar",
  });
  // Use token.access_token only for the requested provider operation.
}
```

Use `client_secret_basic` or `client_secret_post` with `client_secret` if the provider requires one. Omit `client_secret` with `none`. Optional inputs include `revocation_url`, `issuer`, `authorization_parameters`, `scopes`, and `automatic_refresh`. When you set `issuer`, the provider must send the exact value as `iss` in the callback. Provider endpoints must use public HTTPS addresses. Supply only provider-specific extras in `authorization_parameters` and let the extension manage OAuth parameters such as `state`, `redirect_uri`, `scope`, and PKCE. [Authorization input and validation](docs/superpowers/specs/2026-12-12-oauth-manager-api.md#authorization-input)

## Operations

The fields below go alongside `operation` in `metadata`. Successful calls return extension status `200`.

| Operation | Fields | Result and when to use it |
| --- | --- | --- |
| `get_authorization_url` | Provider and client fields shown above | `authorization_id`, `authorization_url`, `callback_url`, and `expires_at`. Starts a pending attempt and supersedes any earlier pending attempt for the same `token_name`. |
| `get_token_status` | `token_name` | Credential-free authorization details, including `authorization_id`, `status`, `granted_scopes`, and `expires_at`. Status is `authorized`, `expired`, or `reauthorization_required`. |
| `get_token` | `token_name` | `access_token`, `token_type`, `granted_scopes`, and nullable `expires_at`. May refresh on demand even when `automatic_refresh` is `false`. |
| `list_tokens` | Optional `limit` and `cursor` | `{ "items": [...], "next_cursor": ... }` with credential-free status records. Default page size is 50 and maximum is 100. Pass `next_cursor` as returned and stop when it is `null`. |
| `cancel_authorization` | Pending `authorization_id` | `{ "cancelled": true }`. Cancels the pending attempt and leaves any existing token available. |
| `remove_token` | `token_name` | `removed`, `pending_authorization_cancelled`, and `revocation`. This can remove stored credentials and cancel a pending attempt. Use it when the user requests disconnection. Local removal can succeed even if provider revocation is unsupported or unavailable. |

Treat bearer tokens, access tokens, provider client secrets, and launch URLs as sensitive. Keep them out of logs, transcripts, and tool output. Deliver the launch URL through the calling app's private browser handoff. Use the access token only for the requested provider action and check that the granted scopes cover it. Refresh tokens are kept by the OAuth Manager.

## Handle errors

The extension returns errors as `{"error":{"code":"…","message":"…"}}`. Use the status and code to decide what to do:

| Status and code | Agent action |
| --- | --- |
| `400 invalid_request` | Check the operation fields and provider configuration. Fix the input before retrying. |
| `401 unauthenticated` or `403 human_identity_required` | Restore the calling manager's verified human session. If a verified session still receives `401`, have the operator check the Commander extension registration and signing setup. |
| `404 not_found` | Check the name or attempt ID and the calling manager and user context. A token lookup can return `404` before the first consent flow completes. |
| `409 reauthorization_required` | Ask the user to reconnect the provider account under the same `token_name`. |
| `409 authorization_not_pending` or `410 authorization_expired` | The attempt is no longer actionable. Check token status and start a new attempt if the user still needs to connect. |
| `409 request_replayed` or a transport timeout | A previous call may have been processed. Check the relevant state before repeating a call that starts, cancels, or removes authorization. |
| `503 refresh_retryable` or `503 unavailable` | Back off on temporary failures. Honor `Retry-After` if available and retry `get_token` later for a retryable refresh. |

See the [API behavior specification](docs/superpowers/specs/2026-12-12-oauth-manager-api.md#extension-api) and [OpenAPI schemas](docs/superpowers/specs/2026-12-12-oauth-manager.openapi.yaml) for full request and response fields.
