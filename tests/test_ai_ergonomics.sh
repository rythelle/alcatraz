#!/usr/bin/env bash
# Tests for the boot pieces of the AI-ergonomics features: docker-init/
# alcatraz-init.sh and the SessionStart/SessionEnd hook adapters. Each suite
# below names what it covers.
#
# Runs on the host: a throwaway $HOME stands in for the container's, and the
# real alcatraz-helper is built from source into a temp dir.

set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

pass=0
fail=0
ok()   { echo "  [PASS] $1"; pass=$((pass + 1)); }
bad()  { echo "  [FAIL] $1"; fail=$((fail + 1)); }
check() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }
suite() { echo ""; echo "> $1"; }

HELPER="$TMP/bin/alcatraz-helper"
mkdir -p "$TMP/bin"
if ! (cd "$ROOT/platform/sandbox-helper" && go build -o "$HELPER" . 2>"$TMP/build.log"); then
    echo "cannot build alcatraz-helper:"; cat "$TMP/build.log"; exit 1
fi

# ── SessionStart adapters ───────────────────────────────────────────────────
suite "SessionStart: instructions block with and without Mega Brain"
H="$TMP/home-hook"
mkdir -p "$H/bin" "$H/vault" "$TMP/proj/.alcatraz"
printf 'mocks:\n  email: ["qa@acme.test"]\n' > "$TMP/proj/.alcatraz/mocks.yml"
# A stub mega-brain stands in for the real one; it records its calls.
cat > "$H/bin/mega-brain" <<'EOF'
#!/bin/bash
echo "$*" >> "$MB_CALLS"
[ "$1" = "context-md" ] && echo "MEGA-BRAIN-CONTEXT $*"
exit 0
EOF
chmod +x "$H/bin/mega-brain"
hook() {   # <script> <tool> [env…]
    local script="$1" tool="$2"; shift 2
    printf '{"session_id":"s1","cwd":"%s"}' "$TMP/proj" | env -i PATH="$H/bin:$PATH" HOME="$H" \
        MB_CALLS="$H/calls" ALCATRAZ_HELPER="$HELPER" ALCATRAZ_ROUTING_TIERS="$ROOT/routing/tiers.md" "$@" \
        bash "$ROOT/mega-brain/hooks/$script" $tool
}
out="$(hook start-claude-codex.sh claude ALCATRAZ_MOD_MEGABRAIN=off ALCATRAZ_MOD_ROUTING=off)"
check "MB off: valid hook JSON with the instructions block" 'printf "%s" "$out" | grep -q "\"hookEventName\":\"SessionStart\".*alcatraz-instructions"'
check "MB off: project mocks (from the payload cwd) are listed" 'printf "%s" "$out" | grep -q "qa@acme.test"'
check "MB off: no Mega Brain context, no bridge" '! printf "%s" "$out" | grep -q MEGA-BRAIN && [ ! -e "$H/calls" ]'

out="$(hook start-claude-codex.sh claude ALCATRAZ_MOD_MEGABRAIN=on ALCATRAZ_MOD_ROUTING=on ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku)"
check "MB on: Mega Brain context appended for claude" 'printf "%s" "$out" | grep -q "MEGA-BRAIN-CONTEXT context-md --for claude"'
check "MB on: reinforcement in the block" 'printf "%s" "$out" | grep -q "Your persistent memory IS Mega Brain"'
check "MB on + claude: native memory bridged" 'grep -q "^bridge-native $H/.claude/projects/.*-proj/memory$" "$H/calls"'

rm -f "$H/calls"
out="$(printf '{}' | env -i PATH="$H/bin:$PATH" HOME="$H" MB_CALLS="$H/calls" ALCATRAZ_HELPER="$HELPER" \
    ALCATRAZ_MOD_MEGABRAIN=on bash "$ROOT/mega-brain/hooks/start-claude-codex.sh")"
check "no argument (legacy Codex entry) = codex, no bridge" \
    'grep -q "context-md --for codex" "$H/calls" && ! grep -q bridge-native "$H/calls"'

out="$(hook start-gemini.sh "" ALCATRAZ_MOD_MEGABRAIN=off)"
check "gemini: instructions without hookEventName" \
    'printf "%s" "$out" | grep -q alcatraz-instructions && ! printf "%s" "$out" | grep -q hookEventName'

echo ""
echo "Result: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
