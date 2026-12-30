#!/bin/bash
# SessionStart hook adapter (Gemini CLI).
# Gemini requires a single JSON object on stdout: hookSpecificOutput.additionalContext.
# Carries the alcatraz-instructions block (always) plus the Mega Brain context
# (module on, not a disposable spawn). See start-claude-codex.sh.
export PATH="/home/alcatraz_runner/.local/bin:$PATH"
HELPER="${ALCATRAZ_HELPER:-alcatraz-helper}"

payload=""
[ -t 0 ] || payload="$(cat 2>/dev/null)"
if [ -n "$payload" ]; then
    cwd="$(printf '%s' "$payload" | "$HELPER" json-field cwd 2>/dev/null)"
    [ -n "$cwd" ] && [ -d "$cwd" ] && cd "$cwd" 2>/dev/null
fi

ctx="$("$HELPER" instructions --for gemini 2>/dev/null)"
case "${ALCATRAZ_MOD_MEGABRAIN:-on}" in off|0|false|no|disabled|OFF|FALSE|NO) MB_OFF=1;; esac
if [ -z "${ALCATRAZ_SPAWN:-}" ] && [ -z "${MB_OFF:-}" ]; then
    mb="$(mega-brain context-md --for gemini 2>/dev/null)"
    [ -n "$mb" ] && ctx="${ctx:+$ctx

}$mb"
fi

export MB_CTX="$ctx"
# Gemini rejects hookEventName, so it is left out here.
exec "$HELPER" hook-session-start
