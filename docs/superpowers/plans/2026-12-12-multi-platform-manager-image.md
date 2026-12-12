# Build the OAuth Manager image for AMD64 and ARM64

Build the fullstack manager for `linux/amd64` and `linux/arm64` under the installer’s existing `ezenki/deploy-commander-oauth:latest` tag. A normal build writes a local OCI archive. An explicit `--push` publishes one image index containing both architectures.

## Implementation

- [x] In `Dockerfile`, run the frontend and Go build stages on `$BUILDPLATFORM`. Declare `TARGETOS` and `TARGETARCH` in the Go stage and pass them as `GOOS` and `GOARCH` for both `/oauth-server` and `/oauth-recurring`, retaining `CGO_ENABLED=0`. Let Buildx select the distroless runtime base for each target architecture.
- [x] Update `build-image.sh` to call `docker buildx build --platform linux/amd64,linux/arm64 --tag ezenki/deploy-commander-oauth:latest` with the repository root as its context. Reuse a project-named `docker-container` builder, creating it if absent. Allow an existing builder to be supplied through `BUILDX_BUILDER`. The script should leave the default builder selection alone.
- [x] With no arguments, export the two images as `deploy-commander-oauth.oci.tar` at the repository root. With `--push`, send the same multi-platform build to the registry. Reject unknown arguments. Exclude the archive from Git and future Docker build contexts. Document the local build, release command, and registry inspection command in `README.md`.
- [x] Run `sh -n build-image.sh` and build the local archive. Inspect the OCI index and confirm it contains `linux/amd64` and `linux/arm64` manifests. Inspect the corresponding layers and check that `/oauth-server` and `/oauth-recurring` are x86-64 ELF binaries in the AMD64 image and AArch64 ELF binaries in the ARM64 image. Run the installer tests to verify the tag contract. Check the `--push` arguments with a stub unless publication is authorized. Run `git diff --check`.

[Docker multi-platform builds](https://docs.docker.com/build/building/multi-platform/) · [Docker OCI exporter](https://docs.docker.com/build/exporters/oci-docker/)
