# OAuth Manager image build implementation plan

> Use the Superpowers executing-plans workflow to implement and verify the steps below in Luna.

Build the fullstack OAuth Manager as `ezenki/deploy-commander-oauth:latest` and use that exact image reference in the installer. The existing root `Dockerfile` already builds the manager UI, embeds it in the Go server, and packages the server and recurring job binaries.

### Build and reference the release image

- [x] In `tests/installer.test.ts`, update the existing `APPLICATION_IMAGE` assertion to `ezenki/deploy-commander-oauth:latest`. Run `npm run test:installer` and confirm that the assertion fails against the old image name.
- [x] Create an executable `build-image.sh` at the repository root. Use `/bin/sh`, resolve the build context to the directory containing the script, and run `docker build --tag ezenki/deploy-commander-oauth:latest` against that context. Propagate Docker's exit status. The script builds a local image.
- [x] Set `APPLICATION_IMAGE` in `web/installer/src/deployment.ts` to `ezenki/deploy-commander-oauth:latest`. The existing deploy steps will use that constant for the server, recurring jobs, migrations, and health probe.
- [x] Update both image references in `README.md`. Document `./build-image.sh` as the fullstack build command and show `docker push ezenki/deploy-commander-oauth:latest` as the separate release command. Preserve the standalone installer build and publishing instructions.
- [x] Run `sh -n build-image.sh`, invoke the script, and verify `docker image inspect ezenki/deploy-commander-oauth:latest` finds the newly built image. Run `npm run test:installer`, build the installer, and confirm its generated JavaScript contains the exact new image reference. Run `git diff --check` and check there are no references to the old Docker image name in the source, installer test, or README. If an external build dependency blocks Docker, verify the script's exact arguments and exit status with a temporary Docker stub and report the live build blocker.
