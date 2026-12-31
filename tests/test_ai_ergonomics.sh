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
    env -i PATH="$PATH" ALCATRAZ_HOME="$H" \
        GIT_CONFIG_NOSYSTEM=1 "$@" bash "$ROOT/docker-init/alcatraz-init.sh" >/dev/null 2>&1
}

# ── B: git identity + credential helper ─────────────────────────────────────
suite "alcatraz-init: git identity and tokens"
H="$TMP/home-git"
mkdir -p "$H/.local/bin"
cp "$ROOT/docker-init/alcatraz-git-credential.sh" "$H/.local/bin/alcatraz-git-credential"
chmod +x "$H/.local/bin/alcatraz-git-credential"
GH_TOK="ghp_$(printf 'A1b2%.0s' 1 2 3 4 5 6 7 8 9)"
GL_TOK="glpat-$(printf 'Zz9_%.0s' 1 2 3 4 5)"
run_init ALCATRAZ_GIT_NAME="Test Person" ALCATRAZ_GIT_EMAIL="test@example.com" \
    ALCATRAZ_GIT_TOKEN_GITHUB="$GH_TOK" ALCATRAZ_GIT_TOKEN_GITLAB="$GL_TOK" ALCATRAZ_GITLAB_HOST=git.acme.io
g() { env -i PATH="$PATH" HOME="$H" GIT_CONFIG_NOSYSTEM=1 "$@"; }
check "user.email set globally" '[ "$(g git config --global user.email)" = "test@example.com" ]'
check "user.name set globally" '[ "$(g git config --global user.name)" = "Test Person" ]'

fill() {   # <host> [extra env…] -> password line from `git credential fill`
    local host="$1"; shift
    printf 'protocol=https\nhost=%s\n\n' "$host" \
        | g GIT_TERMINAL_PROMPT=0 "$@" git credential fill 2>/dev/null | sed -n 's/^password=//p'
}
check "credential fill returns the GitHub token" \
    '[ "$(fill github.com ALCATRAZ_GIT_TOKEN_GITHUB="$GH_TOK")" = "$GH_TOK" ]'
check "credential fill returns the GitLab token for the configured host" \
    '[ "$(fill git.acme.io ALCATRAZ_GIT_TOKEN_GITLAB="$GL_TOK" ALCATRAZ_GITLAB_HOST=git.acme.io)" = "$GL_TOK" ]'
check "other hosts get nothing" '[ -z "$(fill example.org ALCATRAZ_GIT_TOKEN_GITHUB="$GH_TOK")" ]'
helper() {   # <protocol> <host> -> password line from the helper itself
    printf 'protocol=%s\nhost=%s\n\n' "$1" "$2" \
        | env -i ALCATRAZ_GIT_TOKEN_GITHUB="$GH_TOK" ALCATRAZ_GIT_TOKEN_GITLAB="$GL_TOK" \
            ALCATRAZ_GITLAB_HOST=git.acme.io bash "$ROOT/docker-init/alcatraz-git-credential.sh" get \
        | sed -n 's/^password=//p'
}
check "helper answers github.com over https" '[ "$(helper https github.com)" = "$GH_TOK" ]'
check "helper ignores look-alike github.com.evil.io" '[ -z "$(helper https github.com.evil.io)" ]'
check "helper ignores evil.example" '[ -z "$(helper https evil.example)" ]'
check "helper ignores a host with a port" '[ -z "$(helper https github.com:8443)" ]'
check "helper ignores plain http" '[ -z "$(helper http github.com)" ]'
check "helper ignores look-alike git.acme.io.evil.io" '[ -z "$(helper https git.acme.io.evil.io)" ]'
check "fill to github.com.evil.io gets nothing" '[ -z "$(fill github.com.evil.io ALCATRAZ_GIT_TOKEN_GITHUB="$GH_TOK")" ]'
check "no token anywhere on disk (grep -r ghp_ ~)" '! grep -rq "ghp_\|glpat-" "$H"'

# A repo's own identity still wins.
repo="$TMP/repo"; g git init -q "$repo"; g git -C "$repo" config user.email repo@local.test
check "repo-local identity wins" '[ "$(g git -C "$repo" config user.email)" = "repo@local.test" ]'

# Tokens removed -> helper entries removed (no stale wiring).
run_init
check "token unset -> credential helper unwired" '! g git config --global --get-regexp "^credential\." >/dev/null'
check "empty identity is a no-op (previous value kept)" '[ "$(g git config --global user.email)" = "test@example.com" ]'

# ── A: leftover routing agents (the module was removed) ─────────────────────
suite "alcatraz-init: agents left by the removed routing module"
H="$TMP/home-routing"
mkdir -p "$H/.claude/agents" "$H/.config/opencode/agent"
printf -- '---\nname: quick\nmodel: haiku\n---\n<!-- alcatraz-routing: generated at container boot; edits here are overwritten -->\n' \
    > "$H/.claude/agents/quick.md"
cp "$H/.claude/agents/quick.md" "$H/.config/opencode/agent/quick.md"
run_init ALCATRAZ_MOD_ROUTING=on ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku ALCATRAZ_ROUTING_OPENCODE_SMALL=anthropic/claude-haiku
check "our Claude quick agent is removed, even with a leftover ALCATRAZ_MOD_ROUTING=on" '[ ! -e "$H/.claude/agents/quick.md" ]'
check "our opencode quick agent is removed" '[ ! -e "$H/.config/opencode/agent/quick.md" ]'
H="$TMP/home-routing-own"
mkdir -p "$H/.claude/agents"; echo "my own agent" > "$H/.claude/agents/quick.md"
run_init ALCATRAZ_MOD_ROUTING=on
check "a user's own quick.md is never removed" 'grep -q "my own agent" "$H/.claude/agents/quick.md"'
H="$TMP/home-routing-fresh"
mkdir -p "$H"
run_init ALCATRAZ_MOD_ROUTING=on ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku
check "nothing is installed any more" '[ ! -e "$H/.claude/agents/quick.md" ] && [ ! -e "$H/.config/opencode/agent/quick.md" ]'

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
        MB_CALLS="$H/calls" ALCATRAZ_HELPER="$HELPER" "$@" \
        bash "$ROOT/mega-brain/hooks/$script" $tool
}
out="$(hook start-claude-codex.sh claude ALCATRAZ_MOD_MEGABRAIN=off ALCATRAZ_MOD_ROUTING=off)"
check "MB off: valid hook JSON with the instructions block" 'printf "%s" "$out" | grep -q "\"hookEventName\":\"SessionStart\".*alcatraz-instructions"'
check "MB off: project mocks (from the payload cwd) are listed" 'printf "%s" "$out" | grep -q "qa@acme.test"'
check "MB off: no Mega Brain context, no bridge" '! printf "%s" "$out" | grep -q MEGA-BRAIN && [ ! -e "$H/calls" ]'

out="$(hook start-claude-codex.sh claude ALCATRAZ_MOD_MEGABRAIN=on ALCATRAZ_MOD_ROUTING=on ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku)"
check "MB on: Mega Brain context appended for claude" 'printf "%s" "$out" | grep -q "MEGA-BRAIN-CONTEXT context-md --for claude"'
check "MB on: reinforcement in the block" 'printf "%s" "$out" | grep -q "Your persistent memory IS Mega Brain"'
check "leftover ALCATRAZ_MOD_ROUTING=on adds no routing rule" '! printf "%s" "$out" | grep -qi "subagent_type\|routing"'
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

# ── Removed modules leave nothing behind in what the sandbox runs or reads ──
suite "removed modules: no leftovers"
LEFTOVER_PATHS=(docker-compose.go.yml .env.example docker-init mega-brain tools platform/sandbox-helper)
leftovers() {   # <extended regex> -> matching lines, if any
    (cd "$ROOT" && grep -rnIiE "$1" "${LEFTOVER_PATHS[@]}" --exclude='*_test.go' 2>/dev/null)
}
check "every leftover-scan path exists (a rename must not silence the scan)" \
    '[ -z "$(for p in "${LEFTOVER_PATHS[@]}"; do [ -e "$ROOT/$p" ] || echo "$p"; done)" ]'
check "no routing leftovers" \
    '[ -z "$(leftovers "ALCATRAZ_MOD_ROUTING|ALCATRAZ_ROUTING_|/etc/alcatraz-routing|model routing|routing tiers")" ]'
check "no shakedown/slim leftovers" '[ -z "$(leftovers "shakedown|\bslim\b")" ]'

echo ""
echo "Result: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
