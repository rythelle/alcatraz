#!/bin/bash
# Alcatraz - container boot init for the AI-ergonomics features. Idempotent.
#
#   * model routing  (ALCATRAZ_MOD_ROUTING)                   -> per-CLI "quick" agents
set -u

HOME_DIR="${ALCATRAZ_HOME:-/home/alcatraz_runner}"   # test seam
export HOME="$HOME_DIR"
ROUTING_DIR="${ALCATRAZ_ROUTING_DIR:-/etc/alcatraz-routing}"

is_on() {
    case "$(printf '%s' "${1:-}" | tr '[:upper:]' '[:lower:]')" in
        on|1|true|yes|enabled) return 0 ;;
    esac
    return 1
}

# ── Model routing ───────────────────────────────────────────────────────────
# The instructions half lives in `alcatraz-helper instructions`; this installs
# the per-CLI agents. Only files carrying our marker are ever removed.
MARK="alcatraz-routing:"
CLAUDE_AGENT="$HOME_DIR/.claude/agents/quick.md"
OPENCODE_AGENT="$HOME_DIR/.config/opencode/agent/quick.md"

install_agent() {   # <dest> <model>
    local dest="$1" model="$2" tmpl="$ROUTING_DIR/agents/quick.md"
    [ -f "$tmpl" ] || { echo "[alcatraz-init] routing template missing ($tmpl)"; return 0; }
    if [ -e "$dest" ] && ! grep -q "$MARK" "$dest" 2>/dev/null; then
        echo "[alcatraz-init] $dest exists and is not ours — left alone"
        return 0
    fi
    mkdir -p "$(dirname "$dest")" || return 0
    sed "s|{{MODEL}}|$model|g" "$tmpl" > "$dest.tmp" && mv "$dest.tmp" "$dest"
}

remove_agent() {
    [ -f "$1" ] && grep -q "$MARK" "$1" 2>/dev/null && rm -f "$1"
    return 0
}

if is_on "${ALCATRAZ_MOD_ROUTING:-off}"; then
    install_agent "$CLAUDE_AGENT" "${ALCATRAZ_ROUTING_CLAUDE_SMALL:-haiku}"
    # opencode wants provider/model; only install when one is given.
    if [ -n "${ALCATRAZ_ROUTING_OPENCODE_SMALL:-}" ]; then
        install_agent "$OPENCODE_AGENT" "$ALCATRAZ_ROUTING_OPENCODE_SMALL"
    else
        remove_agent "$OPENCODE_AGENT"
    fi
    # Codex has no per-agent model setting to install: its routing is the
    # `codex exec -m $ALCATRAZ_ROUTING_CODEX_SMALL` line in the instructions.
    echo "[alcatraz-init] model routing on"
else
    remove_agent "$CLAUDE_AGENT"
    remove_agent "$OPENCODE_AGENT"
fi

echo "[alcatraz-init] done"
