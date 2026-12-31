#!/usr/bin/env bash
# install.sh links the Go binary, and the linked binary finds its repo from any
# directory (no wrapper script sets ALCATRAZ_ROOT any more).
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pass=0; fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ✓ $1"; pass=$((pass+1)); else echo "  ✗ $1 (want '$2', got '$3')"; fail=$((fail+1)); fi; }

# A throwaway HOME must not make go download its module cache into it.
export GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/home" "$T/elsewhere"
printf '#!/bin/sh\nexit 0\n' > "$T/bin/docker"; chmod +x "$T/bin/docker"

HOME="$T/home" PATH="$T/bin:$PATH" BIN_DIR="$T/link" bash "$ROOT/install.sh" >"$T/out" 2>&1
expect "install.sh succeeds" "0" "$?"
expect "the link points at the Go binary" "$ROOT/platform/cli/alcatraz-cli" "$(readlink "$T/link/alcatraz")"
expect "the old wrapper is gone" "no" "$([ -e "$ROOT/alcatraz" ] && echo yes || echo no)"

out="$(cd "$T/elsewhere" && HOME="$T/home" PATH="$T/bin:$PATH" "$T/link/alcatraz" modules 2>&1)"
expect "runs from any directory" "0" "$?"
case "$out" in *odules*) expect "lists the modules" ok ok ;; *) expect "lists the modules" ok "$out" ;; esac

echo; echo "install: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
