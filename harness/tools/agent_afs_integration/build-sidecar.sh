#!/usr/bin/env bash
# Build with the host Go toolchain when a builder image is unavailable.
set -euo pipefail
repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd)"
build_root="$(mktemp -d)"
trap 'rm -rf -- "$build_root"' EXIT
provider_image='ghcr.io/neutree-ai/afs@sha256:da2c601754469cc3070f52eec5d3bc5e2c0f6abca0ab6690631e1674b2e6844b'
GOOS=linux CGO_ENABLED=0 "${GO_BIN:-go}" build -trimpath -o "$build_root/afs-sidecar" "$repo_root/media_runtime_controller/cmd/afs-sidecar/main.go"
cat > "$build_root/Dockerfile" <<'DOCKER'
ARG AFS_PROVIDER_IMAGE
FROM ${AFS_PROVIDER_IMAGE}
COPY afs-sidecar /usr/local/bin/afs-sidecar
ENTRYPOINT ["afs-sidecar"]
CMD ["/etc/afs/fuse-server.toml"]
DOCKER
docker build --build-arg "AFS_PROVIDER_IMAGE=$provider_image" -t "${1:-media-afs:core-test}" "$build_root"
