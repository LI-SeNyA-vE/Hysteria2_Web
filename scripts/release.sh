#!/usr/bin/env bash
# Only "publish" writes to GitHub. Nothing here contacts a panel or a VDS.
set -euo pipefail
cd "$(dirname "$0")/.."
die() { echo "$*" >&2; exit 1; }
mode=${1:-check}
tag=${2:-}
case "$mode" in
  check) [[ $# -le 1 ]] || die 'Usage: bash scripts/release.sh check' ;;
  publish|verify)
    [[ $# == 2 && $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] ||
      die 'Usage: bash scripts/release.sh publish|verify vX.Y.Z'
    ;;
  *) die 'Usage: bash scripts/release.sh [check|publish vX.Y.Z|verify vX.Y.Z]' ;;
esac

if [[ $mode != verify ]]; then
  base=$(git tag --merged HEAD --sort=-version:refname | awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/ && !seen++ { print }')
  [[ -n $base ]] || die 'Нет предыдущего релиза. Получите историю и теги.'
  echo "Изменения с $base"
  git diff --stat "$base"
  git diff --check "$base"
  if [[ $mode == check ]]; then
    exec bash scripts/check.sh
  fi
fi

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
if [[ $mode == publish ]]; then
  [[ $(git branch --show-current) == main ]] || die 'Для выпуска нужна ветка main.'
  git diff --quiet HEAD -- || die 'Есть незакоммиченные правки.'
  [[ -z $(git ls-files --others --exclude-standard --exclude="*.codex-backup-*") ]] ||
    die 'Есть неотслеживаемые файлы. Проверьте git status.'
  [[ $(printf '%s\n' "$base" "$tag" | sort -V | tail -1) == "$tag" && $base != "$tag" ]] ||
    die "Версия должна быть новее $base."
  if git show-ref --verify --quiet "refs/tags/$tag"; then die "Тег $tag уже существует."; fi

  commit=$(git rev-parse HEAD)
  remote=${RELEASE_REMOTE:-origin}
  refs=$(git ls-remote --refs "$remote" refs/heads/main 'refs/tags/v*')
  latest=$(awk -F/ '$3 ~ /^v[0-9]+\.[0-9]+\.[0-9]+$/ {print $3}' <<< "$refs" | sort -V | tail -1)
  [[ $latest == "$base" ]] || die "Последний тег на сервере ($latest) отличается от $base. Сверьте теги."
  upstream=$(awk '$2=="refs/heads/main"{print $1}' <<< "$refs")
  git merge-base --is-ancestor "$upstream" "$commit" || die 'Сначала синхронизируйте main.'

  # Test the immutable commit, without untracked files or stale node_modules.
  git archive "$commit" | tar -xf - -C "$tmp"
  bash "$tmp/scripts/check.sh"
  [[ $(git branch --show-current) == main && $(git rev-parse HEAD) == "$commit" ]] ||
    die 'Ветка или HEAD изменились во время проверки.'
  git push --atomic "$remote" "$commit:refs/heads/main" "$commit:refs/tags/$tag"
  git tag "$tag" "$commit"
  echo "Тег $tag отправлен. Повторная проверка — bash scripts/release.sh verify $tag"
fi

url="https://github.com/LI-SeNyA-vE/Hysteria2_Web/releases/download/$tag"
git show "refs/tags/$tag:install.sh" > "$tmp/expected-install.sh"
cd "$tmp"
download() {
  local code
  while true; do
    code=$(curl --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 90 \
      --retry 2 -sSL -w '%{http_code}' "$url/$1" -o "$1") || return 1
    case "$code" in
      200) return 0 ;;
      404) [[ $mode == publish && $SECONDS -lt $deadline ]] || break ;;
      *) break ;;
    esac
    sleep 10
  done
  echo "Не удалось получить $1, HTTP $code" >&2
  return 1
}
deadline=$((SECONDS + 300))
download install.sh
cmp expected-install.sh install.sh
verify_binary() {
  local file=panel-linux-$1
  download "$file.sha256"
  download "$file"
  # Never read arbitrary file paths from a downloaded checksum file.
  sha256sum "$file" | cmp - "$file.sha256"
  LC_ALL=C grep -aFq "$tag" "$file"
  echo "$file SHA-256 OK"
}
verify_binary amd64 &
amd=$!
verify_binary arm64 &
arm=$!
result=0
wait "$amd" || result=$?
wait "$arm" || result=$?
if (( result != 0 )); then exit "$result"; fi
echo "Релиз $tag проверен. Серверы не обновлялись."
