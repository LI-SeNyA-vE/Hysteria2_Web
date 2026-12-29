#!/usr/bin/env bash
# Build the same five files for a release or a local rehearsal. No publishing.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# != 2 || ! $1 =~ ^(dev|v[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.-]+)?)$ ]]; then
  echo "Usage: bash scripts/package.sh dev|vX.Y.Z NEW_OUTPUT_DIRECTORY" >&2
  exit 2
fi
version=$1
out=$2
mkdir -- "$out"
bash scripts/check.sh frontend &
ui=$!
deps=0
go mod download || deps=$?
wait "$ui"
if (( deps != 0 )); then exit "$deps"; fi

build_linux() {
  local arch=$1
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -mod=readonly -trimpath \
    -ldflags="-s -w -X hysteria2-web/internal/version.Version=$version" \
    -o "$out/panel-linux-$arch" ./cmd/panel
}

# Wait for both, even when one fails. A partial build must never be published.
build_linux amd64 &
amd=$!
build_linux arm64 &
arm=$!
status=0
wait "$amd" || status=$?
wait "$arm" || status=$?
if (( status != 0 )); then exit "$status"; fi

cp install.sh "$out/"
cd "$out"
for arch in amd64 arm64; do
  file=panel-linux-$arch
  metadata=$(go version -m "$file")
  grep -Fq 'GOOS=linux' <<< "$metadata"
  grep -Fq "GOARCH=$arch" <<< "$metadata"
  sha256sum "$file" > "$file.sha256"
done
sha256sum -c panel-linux-amd64.sha256 panel-linux-arm64.sha256
