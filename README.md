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

## Contract validation

Validate the HTTP API contract with:

```sh
npm run validate:openapi
```
