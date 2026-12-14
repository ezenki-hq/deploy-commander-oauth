# Deploy Commander OAuth Manager

This repository contains the installer and installed interface for OAuth Manager.
The Go server and recurring process share one module and PostgreSQL storage.

## Frontend development

Install the locked workspace dependencies and run formatting checks:

```sh
npm ci
npm run format
npm run format:check
npm test
```

Build each Deploy Commander interface independently:

```sh
npm run build --workspace @deploy-commander/oauth-manager-installer
npm run build --workspace @deploy-commander/oauth-manager-interface
```

The installer publishes its own `web/installer/dist` files. The installed
manager build writes assets into `internal/httpserver/assets` for embedding in
the Go server.

Publish the installer interface to Deploy Commander after building it:

```sh
npm run build --workspace @deploy-commander/oauth-manager-installer
npm run publish:manager --workspace @deploy-commander/oauth-manager-installer
```

The default configuration publishes the interface to the local manager named
`oauth-manager`. On the first publish, Deploy Commander creates it as a
`deployment` manager. Set `COMMANDER_URL`, `COMMANDER_USERNAME`, and
`COMMANDER_PASSWORD` in the environment, or put those values in
`web/installer/.env` for local use. The `.env` file is ignored by Git and
Docker. To publish to a manager with a different name, use another config file
with `-- --config <path>`.

Publishing uploads the installer interface. Both OAuth Manager images must be
available when the installer runs: `ezenki/deploy-commander-oauth:latest` for
the server and embedded manager UI, and
`ezenki/deploy-commander-oauth-recurring:latest` for the recurring scheduler.

## Contract validation

Validate the HTTP API contract with:

```sh
npm run validate:openapi
```

## Deploy the applications

Build and publish both manager images with:

```sh
./build-image.sh
```

The script publishes the recurring scheduler image first, followed by the
server image. Each tag contains `linux/amd64` and `linux/arm64` variants. To
build local OCI archives without publishing, run:

```sh
./build-image.sh --archive
```

The archives contain the `linux/amd64` and `linux/arm64` variants in
`deploy-commander-oauth.oci.tar` and
`deploy-commander-oauth-recurring.oci.tar`. Inspect each image index with:

```sh
tar -xOf deploy-commander-oauth.oci.tar index.json
tar -xOf deploy-commander-oauth-recurring.oci.tar index.json
```

The `--push` option is an alias for the default publishing behavior. Inspect
the published platforms with:

```sh
docker buildx imagetools inspect ezenki/deploy-commander-oauth:latest
docker buildx imagetools inspect ezenki/deploy-commander-oauth-recurring:latest
```

You can choose an existing Buildx builder with `BUILDX_BUILDER`. The script
creates and reuses `oauth-manager-multiplatform` by default. The Manager SDK's
`startRun` helper selects `ezenki/deploy-commander-runner:latest` for the runner.
The installer runs the database migration once before starting the server and
recurring services, each from its respective image. Publish the two images and
the updated installer interface as one coordinated release.

The server listens on three private container ports: manager UI and APIs on
8080, OAuth callbacks on 8081, and the signed extension bridge on 8082. The
installer allows distinct port values. Corvo routes only
`/oauth/callback` and `/oauth/callback/*` to the callback port. The manager
redirect targets port 8080 and the registered extension URL targets port
8082. These listeners are not host-published.

The installer requires an approved Commander manager connection and a single
approved Corvo route. Configure public DNS for the Corvo base domain to reach
the Corvo proxy and verify its public TLS certificate. The Corvo route uses the
OAuth Manager UUID as its exact hostname label. Corvo and the proxy must omit
launch-token paths and callback query strings from access logs.

PostgreSQL runs as a private service with a named persistent volume. The
installer reuses the manager-scoped `OAUTH_DB_USER`, `OAUTH_DB_PASSWORD`, and
`OAUTH_ENCRYPTION_KEY` secrets between deployments; the server receives the
encryption key and the recurring process receives no encryption material.
Keep the database volume and manager secrets when redeploying.

## HTTP interfaces

See the [OpenAPI contract](docs/superpowers/specs/2026-12-12-oauth-manager.openapi.yaml)
and [behavioral API specification](docs/superpowers/specs/2026-12-12-oauth-manager-api.md).
The manager listener serves the installed UI, `GET /healthz`, and authenticated
`/api/v1/oauth/*` endpoints. The extension listener serves only signed
`POST /commander/extensions/oauth`. The public Corvo listener serves the
readiness and OAuth browser callback routes. Calling managers discover the
`kind: oauth` extension and use `get_authorization_url`, `get_token`,
`get_token_status`, `list_tokens`, `cancel_authorization`, and `remove_token`.

When initiating authorization, the calling manager supplies the provider's
client details and endpoints. It registers the returned exact `callback_url`
with that provider, then opens OAuth Manager as a child interface carrying the
initiation response. The child opens `authorization_url` after a user click
and returns the verified attempt status when it closes. OAuth Manager stores
the token before reporting success. Direct browser launches show the result
on the Corvo callback page. The legacy `return_url` field is accepted but
ignored during rollout. See [the extension guide](OAUTH_EXTENSION_GUIDE.md)
for the calling-manager example and `get_token` flow.

To change a Corvo upstream port or hostname, approve the replacement Corvo
routing state first, then redeploy OAuth Manager with the new connection. The
installer verifies the live route and blocks a hostname change until the
operator confirms that providers may need to register the new callback URL.
Providers with a changed callback URL must be reconfigured before their next
authorization. Remove obsolete Corvo routes through Corvo's approved
`update-routing` or `delete-connection` workflow; OAuth Manager keeps this
approval-boundary operation in the Corvo manager.

### Commander user identity mapping requirement

Commander `/api/v1/auth/inspect` returns a manager ID and may return a
`subject`, but the integration guide does not define that subject as the same
human identifier used in the signed extension envelope's `user.id`. The
installed manager API therefore fails closed with `503` until the target
Commander version proves the equality. After verifying it with the same
authenticated user session for token inspection and an extension call, the
platform operator may set `COMMANDER_INSPECT_SUBJECT_IS_USER_ID=true` on the
server service. Do not enable this setting based only on the claim name. No
calling manager can access another user's stored authorizations.
