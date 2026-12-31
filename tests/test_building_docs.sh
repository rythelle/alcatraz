#!/usr/bin/env bash
# docs/building-on-alcatraz.md promises a stable interface. Each promise must
# still be true in the code, and the page must state it.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DOC="$ROOT/docs/building-on-alcatraz.md"
pass=0; fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ✓ $1"; pass=$((pass+1)); else echo "  ✗ $1 (want '$2', got '$3')"; fail=$((fail+1)); fi; }
has() { grep -qF -- "$1" "$2" && echo yes || echo no; }

[ -f "$DOC" ] || { echo "  ✗ $DOC is missing"; exit 1; }

# Guard
expect "page: Guard port 8080"            yes "$(has 'port 8080' "$DOC")"
expect "code: Guard default port is 8080" yes "$(has 'SetDefault("PROXY_PORT", 8080)' "$ROOT/platform/backend/internal/shared/config.go")"
expect "page: rules path"                 yes "$(has '$ALCATRAZ_CONFIG_DIR/guard-rules.yml' "$DOC")"
expect "code: rules path default"         yes "$(has '/etc/alcatraz/guard-rules.yml' "$ROOT/platform/backend/internal/shared/config.go")"
expect "page: CA cert in /shared-certs"   yes "$(has '/shared-certs' "$DOC")"
expect "page: the key stays out"          yes "$(has 'ca-private' "$DOC")"
expect "code: key volume is separate"     yes "$(has 'alcatraz-ca-key:/ca-private' "$ROOT/docker-compose.go.yml")"
expect "page: -check mode"                yes "$(has '`-check`' "$DOC")"
expect "code: -check flag"                yes "$(has 'flag.Bool("check"' "$ROOT/platform/backend/cmd/alcatraz/main.go")"
expect "page: -stats mode"                yes "$(has '`-stats`' "$DOC")"
expect "code: -stats flag"                yes "$(has 'flag.Bool("stats"' "$ROOT/platform/backend/cmd/alcatraz/main.go")"

# Lighthouse
expect "page: extra fragments dir"        yes "$(has '/etc/squid/alcatraz.d/*.conf' "$DOC")"
expect "code: squid.conf includes it"     yes "$(has 'include /etc/squid/alcatraz.d/*.conf' "$ROOT/squid.conf")"
expect "page: only Guard may connect"     yes "$(has 'Guard only' "$DOC")"
expect "code: guard_src is the only client" yes "$(has 'http_access deny !guard_src !localhost' "$ROOT/squid.conf")"

# Images and versions
for img in alcatraz-guard alcatraz-lighthouse alcatraz; do
    expect "page names ghcr.io/<owner>/$img" yes "$(has "ghcr.io/<owner>/$img" "$DOC")"
done
expect "page: semver and major bump"      yes "$(has 'major version' "$DOC")"
expect "page: anything not listed is internal" yes "$(has 'not listed here is internal' "$DOC")"

echo; echo "building-on docs: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
