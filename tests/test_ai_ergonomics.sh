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

# run_init [VAR=value…] — docker-init/alcatraz-init.sh against the throwaway $H.
run_init() {
    env -i PATH="$PATH" ALCATRAZ_HOME="$H" ALCATRAZ_ROUTING_DIR="$ROOT/routing" \
        GIT_CONFIG_NOSYSTEM=1 "$@" bash "$ROOT/docker-init/alcatraz-init.sh" >/dev/null 2>&1
}

# ── A: routing agents ───────────────────────────────────────────────────────
suite "alcatraz-init: model routing agents"
H="$TMP/home-routing"
mkdir -p "$H"
run_init ALCATRAZ_MOD_ROUTING=on ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku ALCATRAZ_ROUTING_OPENCODE_SMALL=anthropic/claude-haiku
check "routing on -> Claude quick agent installed" '[ -f "$H/.claude/agents/quick.md" ]'
check "Claude agent runs on the configured model" 'grep -q "^model: haiku$" "$H/.claude/agents/quick.md"'
check "opencode agent installed when a model is given" 'grep -q "^model: anthropic/claude-haiku$" "$H/.config/opencode/agent/quick.md"'
run_init ALCATRAZ_MOD_ROUTING=off
check "routing off -> Claude agent removed" '[ ! -e "$H/.claude/agents/quick.md" ]'
check "routing off -> opencode agent removed" '[ ! -e "$H/.config/opencode/agent/quick.md" ]'
mkdir -p "$H/.claude/agents"; echo "my own agent" > "$H/.claude/agents/quick.md"
run_init ALCATRAZ_MOD_ROUTING=on
check "a user's own quick.md is never overwritten" 'grep -q "my own agent" "$H/.claude/agents/quick.md"'
run_init ALCATRAZ_MOD_ROUTING=off
check "…nor removed" '[ -f "$H/.claude/agents/quick.md" ]'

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
check "routing on: Claude told to use the quick agent" 'printf "%s" "$out" | grep -q "subagent_type"'
check "MB on + claude: native memory bridged" 'grep -q "^bridge-native $H/.claude/projects/.*-proj/memory$" "$H/calls"'

rm -f "$H/calls"
out="$(printf '{}' | env -i PATH="$H/bin:$PATH" HOME="$H" MB_CALLS="$H/calls" ALCATRAZ_HELPER="$HELPER" \
    ALCATRAZ_MOD_MEGABRAIN=on bash "$ROOT/mega-brain/hooks/start-claude-codex.sh")"
check "no argument (legacy Codex entry) = codex, no bridge" \
    'grep -q "context-md --for codex" "$H/calls" && ! grep -q bridge-native "$H/calls"'

out="$(hook start-gemini.sh "" ALCATRAZ_MOD_MEGABRAIN=off)"
check "gemini: instructions without hookEventName" \
    'printf "%s" "$out" | grep -q alcatraz-instructions && ! printf "%s" "$out" | grep -q hookEventName'

rm -f "$H/calls"
hook session-end.sh claude ALCATRAZ_MOD_MEGABRAIN=on >/dev/null
check "session end links the session id to the task" 'grep -q "^link-session s1$" "$H/calls"'

echo ""
echo "Result: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
