#!/usr/bin/env sh
set -eu
bin=${1:?tool name required}
case "$bin" in hmck) package=@hongmengchen/harness-terminal;; *) package=@hongmengchen/$bin;; esac
scratch=$(mktemp -d)
mkdir -p "$scratch/bin"
cat > "$scratch/bin/npm" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" > "$NPM_TEST_ARGS"
EOF
chmod +x "$scratch/bin/npm"
NPM_TEST_ARGS="$scratch/args" PATH="$scratch/bin:$PATH" sh "$(dirname "$0")/../install.sh" -v v1.2.3 -b "$scratch/custom/bin" >/dev/null
grep -Fx -- '--global' "$scratch/args" >/dev/null
grep -Fx -- '--ignore-scripts' "$scratch/args" >/dev/null
grep -Fx -- "${package}@1.2.3" "$scratch/args" >/dev/null
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) prefix="$scratch/custom/bin";; *) prefix="$scratch/custom";; esac
grep -Fx -- "$prefix" "$scratch/args" >/dev/null
echo "npm installer arguments verified for $bin"
