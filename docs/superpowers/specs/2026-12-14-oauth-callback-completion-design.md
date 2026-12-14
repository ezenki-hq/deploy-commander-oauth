# OAuth callback completion design

OAuth Manager finishes authorization on the existing Corvo callback. It validates the provider response and commits the authorization outcome before it serves a result page. The installer no longer asks for return URLs. The public callback no longer redirects the browser to an app-provided URL.

## Browser and Commander behavior

A user who opens the authorization launch URL directly receives a clear result on the callback page. The page stays open. Success, provider denial, and exchange failure show distinct messages. The public response contains neither credentials nor the provider's error text.

A calling manager can open OAuth Manager as a Commander child interface with the existing initiation response. The child stays inside Commander and launches consent in a separate browser window from a user click. It reads the outcome of that exact attempt through the authenticated manager API. Once the attempt settles, the child closes any consent window it can still access, then closes through the Commander SDK with the authorization ID and sanitized outcome. If the browser has detached the consent window, the result page stays visible and the child still reports the outcome. The calling manager retrieves the access token with `get_token`.

The child checks the launch URL against the configured Corvo callback base before opening it. The status lookup requires a verified human in the existing Manager API and filters by that user, the calling manager, and the attempt ID. Opening the consent window without an opener reference prevents the provider from navigating the Commander page. The callback works independently of the child window and the status check never depends on a message from the provider.

## Approach and rollout

Use the Commander SDK child lifecycle and the stored OAuth attempt outcome to complete the handoff. The public Corvo page lacks the Commander host connection required by `wire.close()`. A popup message alone would also leave the calling manager waiting when a browser or provider severs the opener.

Keep the registered Corvo callback URL and the authorization code exchange. Accept `return_url` as a deprecated request field during the rollout so existing initiation payloads still decode. Completion uses the new page even when the field is present. Callers that previously waited for an app redirect must switch to `child.close` or check authorization status. Existing encrypted pending attempts and stored tokens remain readable.
