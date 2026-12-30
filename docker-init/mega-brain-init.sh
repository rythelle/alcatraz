#!/bin/bash
# Session hooks - unified init, run at container boot.
# Injects the SessionStart/SessionEnd hooks into each CLI's config. Idempotent.
#
# The hooks are wired whether or not Mega Brain is on: SessionStart also
# delivers the alcatraz-instructions block (mock list, decision rule, model
# routing), which every session needs. Each hook checks the module toggles at
# run time, so with Mega Brain off they load and save no memory.
set -u

MB_ON=1
case "${ALCATRAZ_MOD_MEGABRAIN:-on}" in
    off|0|false|no|disabled|OFF|FALSE|NO) MB_ON="" ;;
esac

HOME_DIR="/home/alcatraz_runner"
BIN="$HOME_DIR/.local/bin"
H_START_CC="$BIN/mb-hook-start-cc"
H_START_GEMINI="$BIN/mb-hook-start-gemini"
H_END="$BIN/mb-hook-end"
H_PRECOMPACT="$BIN/mb-hook-precompact"

# The settings merges run through alcatraz-helper, a static binary shipped with
# the image. It deliberately does not depend on the sandbox's language runtime:
# swapping that stack (Node → Java, …) must not break Mega Brain's wiring.
HELPER="${ALCATRAZ_HELPER:-alcatraz-helper}"
if ! command -v "$HELPER" >/dev/null 2>&1; then
    echo "[mega-brain-init] alcatraz-helper not found — hooks not wired (rebuild the image)"
    exit 0
fi

# Claude Code: merge hooks into settings.json, keeping projects['/workspace'].
CLAUDE_DIR="$HOME_DIR/.claude"
mkdir -p "$CLAUDE_DIR" 2>/dev/null || true
"$HELPER" settings-claude "$CLAUDE_DIR/settings.json" "$H_START_CC" "$H_END" "$H_PRECOMPACT" \
    || echo "[mega-brain-init] claude settings skipped"

# Gemini CLI: hooks + excludeTools. With Mega Brain on, save_memory is disabled
# (the vault is the single memory); off, Gemini keeps its native memory.
# ~/.gemini is isolated from host.
GEMINI_DIR="$HOME_DIR/.gemini"
mkdir -p "$GEMINI_DIR" 2>/dev/null || true
GEMINI_MEM=()
[ -z "$MB_ON" ] && GEMINI_MEM=(--keep-native-memory)
"$HELPER" settings-gemini "$GEMINI_DIR/settings.json" "$H_START_GEMINI" "$H_END" "${GEMINI_MEM[@]}" \
    || echo "[mega-brain-init] gemini settings skipped"

# Codex: inline hooks in config.toml (SessionStart matcher startup|resume + Stop). Idempotent append.
CODEX_DIR="$HOME_DIR/.codex"
CODEX_CFG="$CODEX_DIR/config.toml"
mkdir -p "$CODEX_DIR" 2>/dev/null || true
if ! grep -q "mega-brain hooks" "$CODEX_CFG" 2>/dev/null; then
    cat >> "$CODEX_CFG" << EOF

# mega-brain hooks (auto-load + auto-save)
[[hooks.SessionStart]]
matcher = "startup|resume"
[[hooks.SessionStart.hooks]]
type = "command"
command = "$H_START_CC codex"

[[hooks.Stop]]
[[hooks.Stop.hooks]]
type = "command"
command = "$H_END codex"
EOF
    echo "[mega-brain-init] codex config.toml updated"
fi

# opencode uses the plugin mounted at ~/.config/opencode/plugin/ - no init needed.
echo "[mega-brain-init] done"
