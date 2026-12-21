#!/bin/sh
set -eu
scratch=$(mktemp -d)
mkdir -p "$scratch/bin"
cat > "$scratch/bin/git" <<'EOF'
#!/bin/sh
[ "$1" = rev-parse ] || exit 1
echo 0123456789abcdef
EOF
cat > "$scratch/bin/gh" <<'EOF'
#!/bin/sh
case "$1 $2" in
  'run list') [ "$TEST_MODE" = legacy ] || echo 42 ;;
  'run download') [ "$TEST_MODE" = artifact ] || exit 1; echo 'downloaded artifact' ;;
  'release download') [ "$TEST_MODE" = missing ] && exit 1; echo 'downloaded release'; exit 0 ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$scratch/bin/git" "$scratch/bin/gh"
script=$(dirname "$0")/../npm-dist/fetch-input.sh
for mode in artifact legacy missing; do
  status=0
  result=$(TEST_MODE="$mode" PATH="$scratch/bin:$PATH" sh "$script" 1.2.3 hmck "$scratch/$mode" 2>/dev/null) || status=$?
  case "$mode:$status:$result" in
    "artifact:0:$scratch/artifact/artifact"|"legacy:0:$scratch/legacy/legacy"|missing:1:*) ;;
    *) echo "Unexpected source resolution: $mode $status $result" >&2; exit 1;;
  esac
done
echo 'npm build artifact and legacy fallback selection verified'
