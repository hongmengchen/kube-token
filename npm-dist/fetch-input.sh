#!/bin/sh
set -eu
version=${1:?version required}
command=${2:?command required}
root=${3:?output directory required}
case "$version" in *[!0-9.]*|'') echo 'Invalid version' >&2; exit 1;; esac
case "$command" in hmck|argo-token|kube-token|npm-token) ;; *) echo 'Invalid command' >&2; exit 1;; esac
sha=$(git rev-parse "refs/tags/v$version^{commit}")
run=$(gh run list --workflow release.yml --branch "v$version" --limit 50 \
  --json databaseId,headSha,event,status,conclusion \
  --jq "[.[] | select(.headSha == \"$sha\" and (.event == \"push\" or .event == \"workflow_dispatch\") and .status == \"completed\" and .conclusion == \"success\")][0].databaseId // empty")
mkdir -p "$root/artifact" "$root/legacy"
if [ -n "$run" ] && gh run download "$run" --name npm-input --dir "$root/artifact" >&2; then
  printf '%s\n' "$root/artifact"
elif gh release download "v$version" --dir "$root/legacy" --pattern 'checksums.txt' --pattern "${command}_*" >&2; then
  printf '%s\n' "$root/legacy"
else
  echo "Build artifact unavailable. Run release.yml with --ref v$version to rebuild it, then retry." >&2
  exit 1
fi
