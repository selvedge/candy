#!/usr/bin/env bash
# Builds dist/candy-<version>-1.<dist>.x86_64.rpm from a clean checkout (NF-16).
# On Linux with go, npm and rpmbuild it builds natively; elsewhere (macOS) it
# builds inside a fedora:latest container with podman or docker.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="$(cat VERSION)"

native() {
    export GOTOOLCHAIN=auto
    echo "==> front end"
    (cd web && npm ci --no-audit --no-fund && npm run build)
    echo "==> binary (linux/amd64, static)"
    stage="$(mktemp -d)"
    trap 'rm -rf "$stage"' EXIT
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
        -ldflags "-s -w -X main.version=${VERSION}" -o "$stage/candy" ./cmd/candy
    cp packaging/candy.service packaging/candy.conf packaging/candy-purge api/openapi.yaml README.md LICENSE "$stage/"
    echo "==> rpm"
    top="$stage/rpmbuild"
    mkdir -p dist
    rpmbuild -bb packaging/candy.spec --target x86_64 \
        --define "_topdir $top" --define "_candy_stage $stage" --define "_candy_version ${VERSION}"
    cp "$top"/RPMS/x86_64/candy-*.rpm dist/
    ls -l dist/*.rpm
}

if [[ "${CANDY_RPM_NATIVE:-}" == 1 ]] || { [[ "$(uname -s)" == Linux ]] && command -v rpmbuild >/dev/null && command -v go >/dev/null && command -v npm >/dev/null; }; then
    native
    exit
fi

engine="$(command -v podman || command -v docker || true)"
[[ -n "$engine" ]] || { echo "need rpmbuild+go+npm on Linux, or podman/docker" >&2; exit 1; }
echo "==> building inside fedora:latest with $(basename "$engine")"
# node_modules stays out of the bind mount so host and container packages
# never mix.
exec "$engine" run --rm --platform linux/amd64 \
    -v "$PWD":/src -v /src/web/node_modules -w /src -e CANDY_RPM_NATIVE=1 \
    fedora:latest bash -c 'dnf install -y -q golang nodejs npm rpm-build systemd-rpm-macros >/dev/null && scripts/build-rpm.sh'
