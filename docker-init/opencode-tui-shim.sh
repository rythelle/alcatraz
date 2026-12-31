# Alcatraz — opencode shim (sourced by ~/.bashrc via ~/.local/state/ai-env.sh)
#
# History: this used to force the interactive TUI to `--mini`, on the theory
# that opentui's startup handshake (Kitty keyboard protocol, modifyOtherKeys,
# bracketed paste) broke under Alcatraz's nested PTY chain and swallowed Enter.
# That diagnosis was wrong. Driving the real chain — host terminal ->
# `docker exec -it` -> interactive bash -> opencode — shows the full TUI
# rendering and Enter submitting normally: the PTY relays the terminal's query
# replies just fine. What opentui actually needs is a terminal that ANSWERS
# those queries; when nothing answers it still starts, just several seconds
# later and with a sparser first frame. So the full TUI is the default again.
#
# Opt in to the line-mode interface (no alt-screen, no capability probing —
# handy over a dumb pipe or a very slow link):
#   ALCATRAZ_OPENCODE_MINI=1 opencode
# or just run `opencode --mini` directly.

opencode() {
    # Only the bare interactive TUI is affected; subcommands pass through.
    if [ -z "${ALCATRAZ_OPENCODE_MINI:-}" ]; then
        command opencode "$@"
        return
    fi

    local subcmds=" completion acp mcp attach run debug providers auth agent upgrade uninstall serve web models stats export import github pr session plugin plug db "
    local first="" a
    for a in "$@"; do
        case "$a" in
            -*) continue ;;
            *)  first="$a"; break ;;
        esac
    done
    if [ -n "$first" ] && [ "${subcmds#* $first }" != "$subcmds" ]; then
        command opencode "$@"
        return
    fi

    case " $* " in
        *" --mini "*|*" -h "*|*" --help "*|*" -v "*|*" --version "*)
            command opencode "$@"
            return
            ;;
    esac

    command opencode --mini "$@"
}

# ── Dynamic per-project Mega Brain context ──────────────────────────────────
# In multi-project mode every project is mounted at /workspace/projects/<name>.
# Load that project's Mega Brain context automatically the first time you enter
# it in a shell, and again whenever you cd into a DIFFERENT project — so context
# follows you around without restarting the container or running `mega-brain
# load` by hand. Disable with ALCATRAZ_NO_AUTOLOAD=1.
__alcatraz_mb_last=""
__alcatraz_mb_autoload() {
    [ -n "${ALCATRAZ_NO_AUTOLOAD:-}" ] && return 0
    local proj=""
    case "$PWD/" in
        /workspace/projects/*/)
            proj="${PWD#/workspace/projects/}"
            proj="${proj%%/*}"
            ;;
        *) return 0 ;;
    esac
    [ -z "$proj" ] && return 0
    [ "$proj" = "$__alcatraz_mb_last" ] && return 0
    __alcatraz_mb_last="$proj"
    command -v mega-brain >/dev/null 2>&1 || return 0
    printf '\033[2m── Mega Brain: %s ──\033[0m\n' "$proj" >&2
    mega-brain context 2>/dev/null || true
}
# Register once, preserving any existing PROMPT_COMMAND.
case "${PROMPT_COMMAND:-}" in
    *__alcatraz_mb_autoload*) : ;;
    "")  PROMPT_COMMAND="__alcatraz_mb_autoload" ;;
    *)   PROMPT_COMMAND="__alcatraz_mb_autoload; ${PROMPT_COMMAND}" ;;
esac

# ── Persistent shell history ────────────────────────────────────────────────
# $HOME is the alcatraz-home volume, so ~/.bash_history already outlives the
# container — but bash only writes it on a CLEAN exit. A shell killed by
# `alcatraz stop`, a closed terminal or a restart lost everything typed in it,
# which is why history looked like it wasn't kept at all. So: flush as commands
# happen, append instead of overwrite, and keep a window long enough to be worth
# searching. Only `alcatraz clean` (down -v) wipes it.
HISTFILE="$HOME/.bash_history"
HISTSIZE=50000
HISTFILESIZE=100000
HISTTIMEFORMAT='%F %T  '
shopt -s histappend

# Flush when the line is ENTERED, not when it returns. PROMPT_COMMAND alone
# looks equivalent but isn't: it only runs once a command is DONE, so the shell
# that spends the whole day inside `claude --dangerously-skip-permissions` and
# then gets killed with the agent still up never saved the one command worth
# recalling. The DEBUG trap fires just before each command runs, by which point
# bash has already added the line to the history list.
#
# `history -a` writes only the lines this session hasn't written yet, so the
# PROMPT_COMMAND pass below finds nothing new and no command is stored twice.
# The explicit `return 0` keeps the trap out of the way of the user's `$?`.
__alcatraz_hist_flush() {
    history -a 2>/dev/null
    return 0
}
# Nothing else in the sandbox installs a DEBUG trap; the guard is only against
# re-sourcing this file (bashrc + a nested shell) stacking the hook.
case "$(trap -p DEBUG)" in
    *__alcatraz_hist_flush*) : ;;
    *) trap '__alcatraz_hist_flush' DEBUG ;;
esac

# Belt and braces: the DEBUG trap doesn't fire in a shell reading a startup file
# that never reaches an interactive prompt, and PROMPT_COMMAND still catches
# anything appended to the history list outside a typed command line.
case "${PROMPT_COMMAND:-}" in
    *"history -a"*) : ;;
    "")  PROMPT_COMMAND="history -a" ;;
    *)   PROMPT_COMMAND="history -a; ${PROMPT_COMMAND}" ;;
esac

# ── Inline suggestions from history (ble.sh) ────────────────────────────────
# What bash lacks and fish has: start typing and see the rest of the last
# matching command ahead of the cursor, in grey, → to accept. Readline cannot do
# it, so this is a full line editor layered on top of bash.
#
# Loaded LAST, after the history settings above: it reads HISTFILE and friends
# as it attaches. The DEBUG-trap flush survives the takeover — verified by
# killing an attached shell with SIGKILL and finding the typed command in
# ~/.bash_history — so both mechanisms stay as they are.
#
# Guarded three ways because ble.sh grabs the terminal's key bindings, and a
# shell that is not a real interactive terminal must never let it: `alcatraz
# exec`, a piped `bash -c`, and every script the agent runs go through here too.
# The last guard also keeps this a no-op on containers built before ble.sh.
# The path is overridable so the tests can point it at a stub; nothing in the
# container sets it.
: "${ALCATRAZ_BLESH:=/usr/local/share/blesh/ble.sh}"
if [[ $- == *i* ]] && [ -t 0 ] && [ -r "$ALCATRAZ_BLESH" ]; then
    source "$ALCATRAZ_BLESH"
fi
