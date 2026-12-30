#!/bin/bash
# SessionStart hook adapter (Claude Code and Codex share the same schema).
# Emits JSON with hookSpecificOutput.additionalContext, made of:
#   1. the alcatraz-instructions block (always: mock list, decision rule, and
#      model routing when ALCATRAZ_MOD_ROUTING=on) — see `alcatraz-helper instructions`;
#   2. the Mega Brain project context, only when the module is on and this is
#      not a disposable spawn. For Claude it also bridges Claude's native
#      memory dir into the vault first (`mega-brain bridge-native`).
#
# $1 names the CLI: "claude" (settings.json) or "codex". Codex entries written
# into config.toml by older versions pass nothing, so no argument means codex.
#
# The wired hooks live in persisted settings volumes, so every module check
# happens here at run time rather than at wiring time.
TOOL="${1:-codex}"
export PATH="/home/alcatraz_runner/.local/bin:$PATH"
HELPER="${ALCATRAZ_HELPER:-alcatraz-helper}"

# The payload carries the session's cwd; hooks may run elsewhere. Never block
# on a terminal when run by hand.
payload=""
[ -t 0 ] || payload="$(cat 2>/dev/null)"
if [ -n "$payload" ]; then
    cwd="$(printf '%s' "$payload" | "$HELPER" json-field cwd 2>/dev/null)"
    [ -n "$cwd" ] && [ -d "$cwd" ] && cd "$cwd" 2>/dev/null
fi

ctx="$("$HELPER" instructions --for "$TOOL" 2>/dev/null)"

case "${ALCATRAZ_MOD_MEGABRAIN:-on}" in off|0|false|no|disabled|OFF|FALSE|NO) MB_OFF=1;; esac
if [ -z "${ALCATRAZ_SPAWN:-}" ] && [ -z "${MB_OFF:-}" ]; then
    if [ "$TOOL" = "claude" ]; then
        # Claude keys its native memory dir by the session dir with every
        # non-alphanumeric character turned into '-'. Bridge the cwd's and,
        # when different, the git root's.
        for d in "$PWD" "$(git rev-parse --show-toplevel 2>/dev/null)"; do
            [ -n "$d" ] || continue
            enc="$(printf '%s' "$d" | sed 's/[^a-zA-Z0-9]/-/g')"
            mega-brain bridge-native "$HOME/.claude/projects/$enc/memory" >/dev/null 2>&1 || true
        done
    fi
    mb="$(mega-brain context-md --for "$TOOL" 2>/dev/null)"
    [ -n "$mb" ] && ctx="${ctx:+$ctx

}$mb"
fi

# alcatraz-helper JSON-escapes the context for us. It is a static binary rather
# than a script for the language runtime of the day: swapping the sandbox's
# stack (Node → Java, …) must not silently break the hooks.
export MB_CTX="$ctx"
exec "$HELPER" hook-session-start --event-name SessionStart
