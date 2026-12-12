# OAuth Manager installer publishing

Allow an operator to publish the built OAuth Manager installer to Deploy Commander from the installer workspace. Use the already-installed Commander CLI and its manifest format. The default target is the local manager named `oauth-manager`, with the documented `deployment` manager kind for first-time creation.

## Wire and verify the publishing workflow

- [x] Add `publish:manager` with `deploy-commander publish` to `web/installer/package.json`. Preserve the separate `build` script so the operator can inspect the output before uploading.
- [x] Add `web/installer/deploy-commander.json` with `name` set to `oauth-manager`, `kind` set to `deployment`, and `buildDirectory` set to `dist`. Omit optional labels and permissions so republishing preserves existing values. Set `base: "./"` in `web/installer/vite.config.ts` so the published HTML resolves its assets from the interface URL under a path prefix.
- [x] Ignore `web/installer/.env` in `.gitignore` and `.dockerignore`. Update `README.md` with the install, build, and publish commands and the `COMMANDER_URL`, `COMMANDER_USERNAME`, and `COMMANDER_PASSWORD` environment variable names. Document `web/installer/.env` as the local alternative and `-- --config <path>` for targeting a manager with a different name. State that publishing uploads the installer interface and that the release image is needed when the operator runs the installer.
- [x] Run `npm run build --workspace @deploy-commander/oauth-manager-installer`. Confirm the generated HTML uses relative URLs and that those files exist under `dist`.
- [x] Verify `npm run publish:manager --workspace @deploy-commander/oauth-manager-installer` against a loopback HTTP stub with synthetic credentials. Check login, lookup, first-time manager creation with the manifest metadata, and upload of a rootless gzip archive containing `index.html` and its assets. Publish a second time and verify the same manager ID receives the upload without a second creation or metadata writes. Use only `dist` files in the archive. Keep this verification harness temporary.
- [x] Run `npm test`, `npm run typecheck`, `npm run format:check`, and `git diff --check`. Verify the local `.env` ignore rule with `git check-ignore web/installer/.env`. Compare the change and verification results with every item above before reporting completion.
