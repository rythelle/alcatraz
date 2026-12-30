#!/bin/bash
# Codex skills - link the host's user skills into ~/.codex/skills at boot.
#
# ~/.codex itself is a named volume (Codex owns .codex/skills/.system and
# refreshes it against a version marker, so it cannot be a read-only mount).
# The host skills therefore arrive on a separate read-only mount and are
# symlinked in here - whatever the host has at boot, no per-skill wiring.
# Read-only for the same reason as ~/.claude/skills: a prompt-injected agent
# must not be able to edit a skill the HOST would later execute.
set -u

HOME_DIR="${ALCATRAZ_HOME:-/home/alcatraz_runner}"   # test seam
SRC="$HOME_DIR/.codex-skills-host"
DST="$HOME_DIR/.codex/skills"
CLAUDE_SKILLS="$HOME_DIR/.claude/skills"

[ -d "$SRC" ] || exit 0
mkdir -p "$DST" 2>/dev/null || true

# Drop links whose host skill is gone (deleted/renamed since the last boot).
for link in "$DST"/*; do
    [ -L "$link" ] || continue
    case "$(readlink "$link")" in
        "$SRC"/*) [ -e "$link" ] || rm -f "$link" ;;
    esac
done

linked=0
# The glob skips dotfiles, so .system on the host is never mirrored - and the
# container's own .system, a real directory, is never replaced by a link.
for skill in "$SRC"/*/; do
    [ -d "$skill" ] || continue
    name="${skill%/}"; name="${name##*/}"
    if [ ! -f "$skill/SKILL.md" ]; then
        echo "[codex-skills-init] skipped $name (no SKILL.md)"
        continue
    fi
    if [ -e "$DST/$name" ] && [ ! -L "$DST/$name" ]; then
        echo "[codex-skills-init] skipped $name (already a real dir in the container)"
        continue
    fi
    ln -sfn "${skill%/}" "$DST/$name" && linked=$((linked + 1))
done

# A host skill may itself be a symlink into the host's ~/.claude/skills (one
# copy shared by both CLIs, e.g. 1-brainstorming). Its absolute host target
# does not exist in here, but the same skill is mounted at ~/.claude/skills —
# link to that instead.
for entry in "$SRC"/*; do
    [ -L "$entry" ] && [ ! -e "$entry" ] || continue
    name="${entry##*/}"
    target="$(readlink "$entry")"
    case "$target" in
        */.claude/skills/*) ;;
        *) echo "[codex-skills-init] skipped $name (link target not reachable)"; continue ;;
    esac
    shared="$CLAUDE_SKILLS/${target##*/.claude/skills/}"
    shared="${shared%/}"
    if [ ! -f "$shared/SKILL.md" ]; then
        echo "[codex-skills-init] skipped $name (shared Claude skill not mounted)"
        continue
    fi
    if [ -e "$DST/$name" ] && [ ! -L "$DST/$name" ]; then
        echo "[codex-skills-init] skipped $name (already a real dir in the container)"
        continue
    fi
    ln -sfn "$shared" "$DST/$name" && linked=$((linked + 1))
done

# Drop links into the shared Claude skills whose host entry is gone.
for link in "$DST"/*; do
    [ -L "$link" ] || continue
    case "$(readlink "$link")" in
        "$CLAUDE_SKILLS"/*) [ -L "$SRC/${link##*/}" ] || rm -f "$link" ;;
    esac
done

echo "[codex-skills-init] linked $linked host skill(s)"
