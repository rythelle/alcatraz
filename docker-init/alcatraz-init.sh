#!/bin/bash
# Alcatraz - container boot init for the AI-ergonomics features. Idempotent.
#
#   * git identity   (ALCATRAZ_GIT_NAME / ALCATRAZ_GIT_EMAIL) -> git config --global
#   * repo tokens    (ALCATRAZ_GIT_TOKEN_GITHUB / _GITLAB)    -> credential helper
#   * model routing  (ALCATRAZ_MOD_ROUTING)                   -> per-CLI "quick" agents
#
# Tokens are never written to disk: ~/.gitconfig only names the helper
# (alcatraz-git-credential), which reads the token from the environment at
# push/fetch time. $HOME is a persisted volume and `git remote -v` prints
# remote URLs, so neither may ever hold a token.
set -u

HOME_DIR="${ALCATRAZ_HOME:-/home/alcatraz_runner}"   # test seam
export HOME="$HOME_DIR"
ROUTING_DIR="${ALCATRAZ_ROUTING_DIR:-/etc/alcatraz-routing}"
CRED_HELPER="${ALCATRAZ_GIT_CREDENTIAL:-$HOME_DIR/.local/bin/alcatraz-git-credential}"
GITLAB_HOST_NAME="${ALCATRAZ_GITLAB_HOST:-gitlab.com}"

is_on() {
    case "$(printf '%s' "${1:-}" | tr '[:upper:]' '[:lower:]')" in
        on|1|true|yes|enabled) return 0 ;;
    esac
    return 1
}

# ── Git identity ────────────────────────────────────────────────────────────
# A global default: a repo's own `git config user.*` still wins. Empty -> no-op.
[ -n "${ALCATRAZ_GIT_NAME:-}" ]  && git config --global user.name  "$ALCATRAZ_GIT_NAME"
[ -n "${ALCATRAZ_GIT_EMAIL:-}" ] && git config --global user.email "$ALCATRAZ_GIT_EMAIL"

# ── Credential helper, scoped per host ──────────────────────────────────────
# Wired only while a token is configured; removed again when it is unset (or
# the GitLab host changes), so a stale entry never shadows another credential
# source. Only sections that name our helper are touched.
git config --global --get-regexp '^credential\..*\.helper$' 2>/dev/null \
    | while read -r key value; do
        [ "$value" = "!$CRED_HELPER" ] && echo "$key"
    done | sort -u | while read -r key; do
        git config --global --unset-all "$key" 2>/dev/null || true
    done
wire_helper() {
    local url="$1" token="$2"
    if [ -n "$token" ]; then
        # The empty entry resets any inherited helper list for this host.
        git config --global --add "credential.$url.helper" ""
        git config --global --add "credential.$url.helper" "!$CRED_HELPER"
    fi
}
wire_helper "https://github.com" "${ALCATRAZ_GIT_TOKEN_GITHUB:-}"
wire_helper "https://$GITLAB_HOST_NAME" "${ALCATRAZ_GIT_TOKEN_GITLAB:-}"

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
    # The model lands in YAML frontmatter, and used to be spliced into a sed
    # script, where a '|' let it add sed flags (GNU 'e' runs a command) and a
    # newline let it add frontmatter keys. Model ids are plain tokens.
    if ! [[ "$model" =~ ^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$ ]]; then
        echo "[alcatraz-init] routing model '$(printf '%q' "$model")' is not a model id — agent not installed"
        return 0
    fi
    mkdir -p "$(dirname "$dest")" || return 0
    local body
    body="$(cat "$tmpl")" || return 0
    printf '%s\n' "${body//\{\{MODEL\}\}/$model}" > "$dest.tmp" && mv "$dest.tmp" "$dest"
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
