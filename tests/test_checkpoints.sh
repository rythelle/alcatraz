#!/usr/bin/env bash
# Regression tests for workspace checkpoints in alcatraz.sh.
#
# Why this matters: the project folder is mounted read-write in the sandbox,
# so its .git/config is attacker-controlled. Checkpoints run git on the HOST;
# if that git read the project's config, a core.fsmonitor / filter driver /
# hook / core.worktree planted from inside the sandbox would run on the host.
# Checkpoints therefore live in a host-only shadow repo and must never execute
# anything the project's .git asks for.
#
# Runs the CLI under test (the Go binary named by ALCATRAZ_BIN, else built from
# platform/cli) from a throwaway directory with a fake `docker` on PATH and a
# throwaway HOME — no container is involved.

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$SCRIPT_DIR/.."

pass=0
fail=0
expect() {
    local desc="$1" want="$2" got="$3"
    if [ "$want" = "$got" ]; then
        echo "  ✓ $desc"; pass=$((pass + 1))
    else
        echo "  ✗ $desc"; echo "      want: $want"; echo "      got:  $got"; fail=$((fail + 1))
    fi
}

T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT

mkdir -p "$T/bin" "$T/home" "$T/alc" "$T/proj"
cat > "$T/bin/docker" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod +x "$T/bin/docker"
# The CLI under test: the Go binary in ALCATRAZ_BIN, else one built here.
ALCATRAZ_BIN="${ALCATRAZ_BIN:-$T/alcatraz-cli}"
if [ ! -x "$ALCATRAZ_BIN" ]; then
    (cd "$REPO/platform/cli" && go build -o "$ALCATRAZ_BIN" .) || { echo "cannot build the Go CLI"; exit 1; }
fi
: > "$T/alc/.env"
: > "$T/alc/docker-compose.go.yml"   # marks $T/alc as a project root for the Go CLI

alcrun() { ALCATRAZ_ROOT="$T/alc" "$ALCATRAZ_BIN" "$@"; }
alc() {
    HOME="$T/home" PATH="$T/bin:$PATH" ALCATRAZ_WORKSPACE="$T/proj" alcrun "$@" >"$T/out" 2>&1
}

# A project whose .git was poisoned from inside the sandbox.
git -C "$T/proj" init -q
git -C "$T/proj" config core.fsmonitor "touch $T/PWNED_fsmonitor; false"
git -C "$T/proj" config filter.evil.clean "touch $T/PWNED_clean; cat"
git -C "$T/proj" config filter.evil.smudge "touch $T/PWNED_smudge; cat"
git -C "$T/proj" config core.pager "touch $T/PWNED_pager; cat"
git -C "$T/proj" config core.worktree "$T/home"
mkdir -p "$T/proj/.git/hooks"
printf '#!/bin/sh\ntouch %s/PWNED_hook\n' "$T" > "$T/proj/.git/hooks/reference-transaction"
chmod +x "$T/proj/.git/hooks/reference-transaction"
echo '* filter=evil' > "$T/proj/.gitattributes"
echo "v1" > "$T/proj/a.txt"
echo "host secret" > "$T/home/hostfile"

echo "checkpoints with a poisoned project .git:"
alc checkpoint "first"
expect "checkpoint succeeds" "0" "$?"
alc checkpoints
expect "checkpoints lists it" "1" "$(grep -c 'first' "$T/out")"
expect "no command from the project's .git ran" "" "$(ls "$T" | grep PWNED)"
expect "project HEAD/branches untouched" "" "$(ls "$T/proj/.git/refs/heads")"
expect "shadow store is outside the project" "1" \
    "$(find "$T/home/.alcatraz/checkpoints" -maxdepth 1 -name 'proj-*.git' | wc -l)"

shadow="$(find "$T/home/.alcatraz/checkpoints" -maxdepth 1 -name 'proj-*.git')"
listed="$(GIT_DIR="$shadow" git ls-tree -r --name-only refs/alcatraz/checkpoints | sort | tr '\n' ' ')"
expect "snapshot holds the project files, not core.worktree's" ".gitattributes a.txt " "$listed"

echo "rollback:"
echo "v2" > "$T/proj/a.txt"
echo "new" > "$T/proj/café.txt"
mkdir -p "$T/proj/sub"
echo "x" > "$T/proj/sub/b.txt"
alc rollback 1
expect "rollback succeeds" "0" "$?"
expect "modified file restored" "v1" "$(cat "$T/proj/a.txt")"
expect "non-ASCII new file removed" "no" "$([ -e "$T/proj/café.txt" ] && echo yes || echo no)"
expect "nested new file removed" "no" "$([ -e "$T/proj/sub/b.txt" ] && echo yes || echo no)"
expect "still nothing ran" "" "$(ls "$T" | grep PWNED)"
expect "host file untouched" "host secret" "$(cat "$T/home/hostfile")"

echo "rollback does not delete through a symlinked parent:"
alc checkpoint "base"
mkdir -p "$T/proj/dir"; echo y > "$T/proj/dir/hostfile"
alc checkpoint "with dir"
rm -rf "$T/proj/dir"; ln -s "$T/home" "$T/proj/dir"
alc rollback 2 >/dev/null
expect "file behind the link survives" "host secret" "$(cat "$T/home/hostfile")"

echo "non-git workspace:"
rm -rf "$T/proj/.git"
alc checkpoint "x"
expect "refuses without .git" "1" "$(grep -c 'Not a git repository' "$T/out")"

echo "state file is parsed, not sourced:"
mkdir -p "$T/My Proj"
git -C "$T/My Proj" init -q
echo x > "$T/My Proj/f"
printf 'ALCATRAZ_WORKSPACE=%s\n' "$T/My Proj" > "$T/alc/.alcatraz-state"
HOME="$T/home" PATH="$T/bin:$PATH" alcrun checkpoint "spaced" >"$T/out" 2>&1
expect "workspace with a space works" "0" "$?"
expect "it snapshots that workspace" "1" "$(grep -c 'Checkpoint created' "$T/out")"
printf 'ALCATRAZ_WORKSPACE=%s\n' "$T/a\$(touch $T/PWNED_state)b" > "$T/alc/.alcatraz-state"
HOME="$T/home" PATH="$T/bin:$PATH" alcrun checkpoints >/dev/null 2>&1
expect "\$(...) in the state file does not run" "" "$(ls "$T" | grep PWNED)"

echo
echo "checkpoints: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
