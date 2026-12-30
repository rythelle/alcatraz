#!/usr/bin/env bash
# Tests for docker-init/codex-skills-init.sh: a host Codex skill that is itself a
# symlink into the host's ~/.claude/skills (one copy shared by both CLIs) is
# linked to the copy mounted at ~/.claude/skills inside the container.
#
# Runs on the host: a throwaway $HOME stands in for the container's.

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

suite "codex-skills-init: skill symlinked into ~/.claude/skills"
H="$TMP/home-skills"
mkdir -p "$H/.codex-skills-host" "$H/.codex/skills" "$H/.claude/skills/1-brainstorming"
echo "---" > "$H/.claude/skills/1-brainstorming/SKILL.md"
# On the host this resolves; in the container its absolute path does not.
ln -s /home/someone/.claude/skills/1-brainstorming "$H/.codex-skills-host/1-brainstorming"
ALCATRAZ_HOME="$H" bash "$ROOT/docker-init/codex-skills-init.sh" >/dev/null
check "linked to the mounted Claude copy" '[ "$(readlink "$H/.codex/skills/1-brainstorming")" = "$H/.claude/skills/1-brainstorming" ]'
rm "$H/.codex-skills-host/1-brainstorming"
ALCATRAZ_HOME="$H" bash "$ROOT/docker-init/codex-skills-init.sh" >/dev/null
check "dropped once the host link is gone" '[ ! -e "$H/.codex/skills/1-brainstorming" ] && [ ! -L "$H/.codex/skills/1-brainstorming" ]'

echo ""
echo "Result: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
