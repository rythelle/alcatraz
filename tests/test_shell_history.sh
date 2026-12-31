#!/usr/bin/env bash
# Regression tests for the persistent shell history block in
# docker-init/opencode-tui-shim.sh (mounted as ~/.local/state/ai-env.sh and
# sourced by ~/.bashrc in every interactive container shell).
#
# Why this matters: the sandbox home IS a named volume, so ~/.bash_history
# already survives restarts — but bash only flushes it on a CLEAN exit. A shell
# killed by `alcatraz stop`, a closed terminal or a container restart lost every
# command typed in it. The block below flushes after each command instead, which
# is what makes the history actually persist.
#
# The tests source the file in a bare bash and inspect the resulting shell
# options — the real container is never involved.

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SHIM="$SCRIPT_DIR/../docker-init/opencode-tui-shim.sh"

pass=0
fail=0

# probe <expression> [extra-sources] — sources the shim in a clean bash and
# echoes the value of <expression>.
probe() {
    local expr="$1" times="${2:-1}"
    HOME=/tmp/alcatraz-history-test ALCATRAZ_NO_AUTOLOAD=1 \
    bash --norc --noprofile -c '
        for _ in $(seq "$2"); do source "$1"; done
        eval "echo \"$3\""
    ' _ "$SHIM" "$times" "$expr" 2>/dev/null
}

expect() {
    local desc="$1" want="$2" got="$3"
    if [ "$want" = "$got" ]; then
        echo "  ✓ $desc"
        pass=$((pass + 1))
    else
        echo "  ✗ $desc"
        echo "      want: '$want'"
        echo "      got : '$got'"
        fail=$((fail + 1))
    fi
}

contains() {
    local desc="$1" needle="$2" hay="$3"
    case "$hay" in
        *"$needle"*)
            echo "  ✓ $desc"
            pass=$((pass + 1))
            ;;
        *)
            echo "  ✗ $desc"
            echo "      expected to contain: '$needle'"
            echo "      got               : '$hay'"
            fail=$((fail + 1))
            ;;
    esac
}

echo "shell history — persistence"

# The history file must live in $HOME, which is the persisted alcatraz-home
# volume; anywhere else and it dies with the container.
expect "HISTFILE lives in the persisted home" \
    "/tmp/alcatraz-history-test/.bash_history" "$(probe '$HISTFILE')"

# The whole point: flush after every command, so a killed shell keeps its
# history instead of losing the session.
contains "every command is appended immediately" "history -a" "$(probe '$PROMPT_COMMAND')"

# Sourcing twice (bashrc + a nested shell) must not stack duplicate hooks.
expect "the flush hook is registered only once" "1" \
    "$(probe '$(echo "$PROMPT_COMMAND" | grep -c "history -a")' 3)"

# The Mega Brain autoload hook shares PROMPT_COMMAND; neither may evict the other.
contains "the Mega Brain autoload hook survives" "__alcatraz_mb_autoload" "$(probe '$PROMPT_COMMAND')"

# Concurrent shells (a jail shell beside an AI CLI) must not truncate each
# other's history — that needs histappend, not overwrite.
expect "history is appended, never overwritten" "shopt -s histappend" "$(probe '$(shopt -p histappend)')"

# 1000 entries (the Debian default) is a couple of days of work; the point of
# persisting history is being able to look further back than that.
history_size="$(probe '$HISTSIZE')"
if [ "${history_size:-0}" -ge 10000 ]; then
    echo "  ✓ history keeps more than the stock 1000 entries ($history_size)"
    pass=$((pass + 1))
else
    echo "  ✗ history keeps more than the stock 1000 entries"
    echo "      got HISTSIZE: '$history_size'"
    fail=$((fail + 1))
fi

echo ""
echo "shell history — commands that are still running"

# The tests above only inspect variables; these run a real interactive bash with
# the shim loaded, because that is the only way to catch WHEN the flush happens.
#
# run_shell <home> <line…> — feeds the lines into an interactive bash with the
# shim sourced and SIGKILLs it (SIGTERM is ignored by an interactive shell —
# and SIGKILL is the honest simulation anyway: `alcatraz stop`, a closed
# terminal and a container restart give the shell no chance to save anything).
run_shell() {
    local home="$1"
    shift
    rm -rf "$home"
    mkdir -p "$home"
    (
        {
            printf 'source %s\n' "$SHIM"
            printf '%s\n' "$@"
        } | HOME="$home" ALCATRAZ_NO_AUTOLOAD=1 \
            timeout -s KILL 5 bash --norc --noprofile -i
    ) 2>/dev/null
}

# THE regression: `claude --dangerously-skip-permissions` runs for hours.
# PROMPT_COMMAND only fires when a command RETURNS, so a shell killed while the
# agent was still up never recorded the command that started it — precisely the
# one you want back with ↑. The flush has to happen when the line is ENTERED.
long_home=/tmp/alcatraz-history-test-long
run_shell "$long_home" 'sleep 30 # still_running_marker' >/dev/null
contains "a command still running when the shell dies is already saved" \
    "still_running_marker" "$(cat "$long_home/.bash_history" 2>/dev/null)"

# Flushing on entry AND on the prompt must not write the line twice, or every
# ↑ press would step through the same command over and over.
dupe_home=/tmp/alcatraz-history-test-dupe
run_shell "$dupe_home" 'echo dupe_marker' 'exit' >/dev/null
expect "each command is written exactly once" "1" \
    "$(grep -c 'echo dupe_marker' "$dupe_home/.bash_history" 2>/dev/null)"

# The flush runs between the user's commands, so it must be invisible: swallow
# the exit status and every `cmd; echo $?` — and any prompt showing it — lies.
status_home=/tmp/alcatraz-history-test-status
expect "the flush leaves \$? untouched" "status=42" \
    "$(run_shell "$status_home" '(exit 42)' 'echo "status=$?"' 'exit' | grep '^status=')"

rm -rf /tmp/alcatraz-history-test-long /tmp/alcatraz-history-test-dupe \
       /tmp/alcatraz-history-test-status

# ── ble.sh, the inline suggestion layer ─────────────────────────────────────
# ble.sh replaces bash's line editor and seizes the terminal's key bindings.
# That is fine at a prompt a human is typing at, and corrupting anywhere else:
# `alcatraz exec`, a piped `bash -c`, every script the agent runs and every one
# of these tests source this same file. The guards are the whole safety story,
# so they are pinned from both sides.
stub=/tmp/alcatraz-blesh-stub.sh
printf 'BLESH_WAS_SOURCED=1\n' > "$stub"

# blesh_probe <blesh-path> [extra-bash-flags...] — sources the shim and reports
# whether ble.sh got loaded.
blesh_probe() {
    local blesh="$1"; shift
    HOME=/tmp/alcatraz-history-test ALCATRAZ_NO_AUTOLOAD=1 ALCATRAZ_BLESH="$blesh" \
    bash --norc --noprofile "$@" -c '
        source "$1"
        echo "${BLESH_WAS_SOURCED:-0}"
    ' _ "$SHIM" 2>/dev/null | tail -1
}

expect "not loaded in a non-interactive shell" "0" "$(blesh_probe "$stub")"
expect "not loaded in an interactive shell with piped stdin" "0" "$(blesh_probe "$stub" -i)"

# The positive case needs a real terminal, which is the only thing that tells
# an editable prompt apart from a pipe.
if command -v script >/dev/null 2>&1; then
    tty_cmd="HOME=/tmp/alcatraz-history-test ALCATRAZ_NO_AUTOLOAD=1 ALCATRAZ_BLESH=$stub"
    tty_cmd="$tty_cmd bash --norc --noprofile -ic 'source $SHIM; echo BLESH=\${BLESH_WAS_SOURCED:-0}'"
    got="$(script -qec "$tty_cmd" /dev/null 2>/dev/null | grep -ao 'BLESH=[01]' | tail -1)"
    expect "loaded at a real terminal" "BLESH=1" "$got"
else
    echo "  ! skipped: 'script' not available, cannot test the terminal case"
    fail=$((fail + 1))
fi

# A container built before ble.sh existed has no such file; the block must be a
# no-op there rather than an error on every shell start.
expect "missing ble.sh is a silent no-op" "0" \
    "$(blesh_probe /nonexistent/ble.sh -i)"

rm -f "$stub"

echo ""
echo "passed: $pass   failed: $fail"
[ "$fail" -eq 0 ]
