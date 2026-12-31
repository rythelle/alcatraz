#!/usr/bin/env bash
# The CLI must build for every platform the release ships.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOG="$(mktemp)"; trap 'rm -f "$LOG"' EXIT
pass=0; fail=0
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
    os="${target%/*}"; arch="${target#*/}"
    if (cd "$ROOT/platform/cli" && GOOS="$os" GOARCH="$arch" go build -o /dev/null . 2>"$LOG"); then
        echo "  ✓ builds for $target"; pass=$((pass + 1))
    else
        echo "  ✗ does not build for $target"; head -5 "$LOG"; fail=$((fail + 1))
    fi
done
echo; echo "cli builds: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
