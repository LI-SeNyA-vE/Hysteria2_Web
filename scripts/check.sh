#!/usr/bin/env bash
# Frontend checks are shared by local preflight and the build runner.
set -euo pipefail
cd "$(dirname "$0")/.."
bash -n install.sh
(
  cd frontend
  if [[ ! -d node_modules ]]; then npm ci --prefer-offline --no-audit --no-fund; fi
  npm run lint
  node --test tests/*.test.mjs
  npm run build
  test -s dist/index.html
)
if [[ ${1:-} == frontend ]]; then exit 0; fi

# The Go server embeds dist, so only start these after Vite succeeds.
go vet -mod=readonly ./... &
vet=$!
result=0
go test -mod=readonly -race -count=1 ./... || result=$?
wait "$vet" || result=$?
exit "$result"
