#!/usr/bin/env bash
# The Lighthouse image bakes squid.conf + squid.d/00-base.conf. Checks the
# split keeps the allowlist intact and the include order safe, and (when docker
# and the base image are available) that squid itself accepts the result.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pass=0; fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ✓ $1"; pass=$((pass+1)); else echo "  ✗ $1 (want '$2', got '$3')"; fail=$((fail+1)); fi; }

BASE="$ROOT/squid.d/00-base.conf"
CONF="$ROOT/squid.conf"
[ -f "$BASE" ] || { echo "  ✗ squid.d/00-base.conf is missing"; exit 1; }

# 1. every allowlist ACL lives in the base file, none left in squid.conf
expect "base file holds the allowed_domains ACLs" "yes" "$(grep -q '^acl allowed_domains dstdomain .anthropic.com' "$BASE" && echo yes || echo no)"
expect "base file holds the regional ACL" "yes" "$(grep -q '^acl allowed_regional ' "$BASE" && echo yes || echo no)"
expect "squid.conf has no allowed_domains ACL of its own" "0" "$(grep -c '^acl allowed_domains' "$CONF")"
expect "the allowlist did not shrink" "yes" "$([ "$(grep -c '^acl allowed_' "$BASE")" -ge 25 ] && echo yes || echo no)"

# 2. includes come before the first http_access and in a safe order
inc_base=$(grep -n '^include /etc/squid/base.d/\*.conf' "$CONF" | cut -d: -f1)
inc_extra=$(grep -n '^include /etc/squid/alcatraz-extra.conf' "$CONF" | cut -d: -f1)
inc_user=$(grep -n '^include /etc/squid/alcatraz.d/\*.conf' "$CONF" | cut -d: -f1)
first_access=$(grep -n '^http_access' "$CONF" | head -1 | cut -d: -f1)
expect "base, then gitlab extra, then user fragments" "yes" "$([ -n "$inc_base" ] && [ "$inc_base" -lt "${inc_extra:-0}" ] && [ "${inc_extra:-0}" -lt "${inc_user:-0}" ] && echo yes || echo no)"
expect "all includes precede http_access" "yes" "$([ "${inc_user:-999}" -lt "$first_access" ] && echo yes || echo no)"

# 3. the Dockerfile bakes both files and creates the fragment dir
DF="$ROOT/Dockerfile.lighthouse"
expect "Dockerfile.lighthouse exists" "yes" "$([ -f "$DF" ] && echo yes || echo no)"
expect "it copies squid.conf" "1" "$(grep -c 'COPY squid.conf /etc/squid/squid.conf' "$DF")"
expect "it copies the base fragment" "1" "$(grep -c 'COPY squid.d/00-base.conf /etc/squid/base.d/00-base.conf' "$DF")"
expect "it creates the user fragment dir" "yes" "$(grep -q 'mkdir -p /etc/squid/alcatraz.d' "$DF" && echo yes || echo no)"

# 4. squid parses it (needs docker + the base image already pulled)
if docker image inspect ubuntu/squid:latest >/dev/null 2>&1; then
    tag="alcatraz-lighthouse-test:$$"
    if docker build -q -f "$DF" -t "$tag" "$ROOT" >/dev/null 2>&1; then
        out="$(docker run --rm --entrypoint /bin/sh "$tag" -c ': > /etc/squid/alcatraz-extra.conf; squid -k parse -f /etc/squid/squid.conf 2>&1')"
        expect "squid -k parse reports no error" "0" "$(printf '%s\n' "$out" | grep -ci 'FATAL\|ERROR')"
        docker rmi -f "$tag" >/dev/null 2>&1
    else
        echo "  ✗ docker build failed"; fail=$((fail+1))
    fi
else
    echo "  - ubuntu/squid not present locally: skipping the squid parse check"
fi

echo; echo "lighthouse config: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
