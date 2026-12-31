#!/usr/bin/env bash
# Automated tests for mega-brain/mega-brain.sh
#   Run: bash tests/test_mega_brain.sh
# mega-brain.sh uses 'exit' in some functions, so cmd_* calls are wrapped in subshells ().

set -uo pipefail

BRAIN_SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../mega-brain" && pwd)/mega-brain.sh"

if [ ! -f "$BRAIN_SCRIPT" ]; then
    echo "ERROR: mega-brain.sh not found at $BRAIN_SCRIPT"
    exit 1
fi

PASS=0
FAIL=0
ERRORS=()

_ok()   { echo "  [PASS] $1"; PASS=$((PASS+1)); }
_fail() { echo "  [FAIL] $1"; FAIL=$((FAIL+1)); ERRORS+=("$1"); }

assert_eq() {
    local desc="$1" got="$2" want="$3"
    if [ "$got" = "$want" ]; then _ok "$desc"
    else _fail "$desc -> got='$got' want='$want'"; fi
}

assert_contains() {
    local desc="$1" haystack="$2" needle="$3"
    if echo "$haystack" | grep -qF "$needle" 2>/dev/null; then _ok "$desc"
    else _fail "$desc -> '$needle' not found in output"; fi
}

assert_file_exists() {
    local desc="$1" file="$2"
    if [ -f "$file" ]; then _ok "$desc"
    else _fail "$desc -> file missing: $file"; fi
}

assert_dir_exists() {
    local desc="$1" dir="$2"
    if [ -d "$dir" ]; then _ok "$desc"
    else _fail "$desc -> dir missing: $dir"; fi
}

assert_file_contains() {
    local desc="$1" file="$2" needle="$3"
    if grep -qF "$needle" "$file" 2>/dev/null; then _ok "$desc"
    else _fail "$desc -> '$needle' not found in $file"; fi
}

assert_file_not_contains() {
    local desc="$1" file="$2" needle="$3"
    if ! grep -qF "$needle" "$file" 2>/dev/null; then _ok "$desc"
    else _fail "$desc -> '$needle' found in $file (should not be)"; fi
}

assert_exit_nonzero() {
    local desc="$1" code="$2"
    if [ "$code" -ne 0 ]; then _ok "$desc"
    else _fail "$desc -> expected exit != 0, got 0"; fi
}

suite() { echo ""; echo "> $1"; }

# Setup: source the script, then override CONTEXT_BASE + detect_project.
TMPDIR_BRAIN="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_BRAIN"' EXIT

set +e
source "$BRAIN_SCRIPT" __noop__ 2>/dev/null
set +e

CONTEXT_BASE="$TMPDIR_BRAIN"
DATE="2026-05-30"

# --- Suite 0: detect_project (the real function, before it is stubbed) ---
# This is the logic that used to collapse every project into a shared
# "workspace" bucket. Exercise it via the MB_DETECT_CWD seam.
suite "detect_project"
assert_eq "multi-project path -> project name" \
    "$(MB_DETECT_CWD=/workspace/projects/resume-adapter detect_project)" "resume-adapter"
assert_eq "multi-project subdir -> project name" \
    "$(MB_DETECT_CWD=/workspace/projects/rag-app/src/x detect_project)" "rag-app"
assert_eq "multi-project bare parent -> not a project" \
    "$(MB_DETECT_CWD=/workspace/projects detect_project)" "workspace"
assert_eq "no git + ALCATRAZ_PROJECT_NAME set -> host name" \
    "$(ALCATRAZ_PROJECT_NAME=my-proj MB_DETECT_CWD=/nowhere/xyz detect_project)" "my-proj"
assert_eq "no git + no signal -> workspace fallback" \
    "$(ALCATRAZ_PROJECT_NAME= MB_DETECT_CWD=/nowhere/xyz detect_project)" "workspace"
# A real git repo whose basename is NOT workspace resolves to that basename.
_GITPROJ="$TMPDIR_BRAIN/single-repo/sub"
mkdir -p "$_GITPROJ"
( cd "$TMPDIR_BRAIN/single-repo" && git init -q 2>/dev/null )
assert_eq "single git repo -> repo basename" \
    "$(MB_DETECT_CWD=$_GITPROJ detect_project)" "single-repo"
# Two sibling projects must NOT share a bucket.
_A="$(MB_DETECT_CWD=/workspace/projects/alpha detect_project)"
_B="$(MB_DETECT_CWD=/workspace/projects/beta detect_project)"
if [ "$_A" != "$_B" ]; then _ok "sibling projects get distinct buckets"
else _fail "sibling projects collided -> both '$_A'"; fi

detect_project() { echo "testproject"; }

# --- Suite 1: to_kebab ---
suite "to_kebab"
assert_eq "lowercase"            "$(to_kebab 'hello world')"     "hello-world"
assert_eq "uppercase converted"  "$(to_kebab 'Hello World')"     "hello-world"
assert_eq "underscore to hyphen" "$(to_kebab 'my_task')"         "my-task"
assert_eq "already kebab"        "$(to_kebab 'already-kebab')"   "already-kebab"
assert_eq "empty string"         "$(to_kebab '')"                ""
assert_eq "double spaces"        "$(to_kebab 'a  b')"            "a-b"
assert_eq "punctuation"          "$(to_kebab 'Refactor: Done!')" "refactor-done"
assert_eq "leading hyphen"       "$(to_kebab ':start')"          "start"
assert_eq "trailing hyphen"      "$(to_kebab 'end!')"            "end"

# --- Suite 2: count_files ---
suite "count_files"
_d1="$(mktemp -d)"
assert_eq "empty dir"            "$(count_files "$_d1")" "0"
touch "$_d1/a.md" "$_d1/b.md"
assert_eq "two .md"              "$(count_files "$_d1")" "2"
touch "$_d1/readme.txt"
assert_eq "ignores non-.md"      "$(count_files "$_d1")" "2"
assert_eq "missing dir -> 0"     "$(count_files "/no/such/xyz")" "0"
rm -rf "$_d1"

# --- Suite 3: get_context_path (default + optional prefix grouping) ---
suite "get_context_path"
assert_eq "normal project"       "$(get_context_path "myproj")"    "$TMPDIR_BRAIN/myproj"
assert_eq "no grouping by default" "$(get_context_path "org-front")" "$TMPDIR_BRAIN/org-front"
assert_eq "no arg uses detect"   "$(get_context_path)"             "$TMPDIR_BRAIN/testproject"

GROUP_PREFIX="org-"; GROUP_DIR="ORG"
assert_eq "grouping: matching prefix" "$(get_context_path "org-front")" "$TMPDIR_BRAIN/ORG/org-front"
assert_eq "grouping: non-matching"    "$(get_context_path "other")"     "$TMPDIR_BRAIN/other"
GROUP_PREFIX=""; GROUP_DIR=""

# --- Suite 4: ensure_structure ---
suite "ensure_structure"
_sp="$TMPDIR_BRAIN/struct-test"
ensure_structure "$_sp"
assert_dir_exists "Context"          "$_sp/Context"
assert_dir_exists "Memory/patterns"  "$_sp/Memory/patterns"
assert_dir_exists "Memory/decisions" "$_sp/Memory/decisions"
assert_dir_exists "Memory/gotchas"   "$_sp/Memory/gotchas"
assert_dir_exists "Tasks/active"     "$_sp/Tasks/active"
assert_dir_exists "Tasks/done"       "$_sp/Tasks/done"
assert_dir_exists "Tasks/backlog"    "$_sp/Tasks/backlog"
assert_dir_exists "Logs"             "$_sp/Logs"
ensure_structure "$_sp"
assert_dir_exists "idempotent" "$_sp/Context"

# --- Suite 5: cmd_init ---
suite "cmd_init"
out_init="$(cmd_init 2>&1)"
_ip="$TMPDIR_BRAIN/testproject"
assert_dir_exists  "structure created"        "$_ip"
assert_file_exists "INDEX.md created"         "$_ip/INDEX.md"
assert_file_exists "timeline.md created"      "$_ip/Logs/timeline.md"
assert_file_contains "INDEX has project"      "$_ip/INDEX.md" "testproject"
assert_file_contains "INDEX has Navigation"   "$_ip/INDEX.md" "Navigation"
assert_contains    "output says Initialized"  "$out_init" "Initialized"

echo "PREVIOUS CONTENT" >> "$_ip/INDEX.md"
( cmd_init 2>/dev/null )
assert_file_contains "INDEX not overwritten" "$_ip/INDEX.md" "PREVIOUS CONTENT"

# --- Suite 6: cmd_task ---
suite "cmd_task"
out_task="$(cmd_task "My Feature" 2>&1)"
_tp="$TMPDIR_BRAIN/testproject"
assert_file_exists "task file created"        "$_tp/Tasks/active/my-feature.md"
assert_file_exists "current-task.md created"  "$_tp/Context/current-task.md"
assert_file_contains "task file has title"    "$_tp/Tasks/active/my-feature.md" "My Feature"
assert_file_contains "task file has date"     "$_tp/Tasks/active/my-feature.md" "2026-05-30"
assert_file_contains "current-task has link"  "$_tp/Context/current-task.md" "my-feature"
assert_contains "output confirms task"        "$out_task" "my-feature"

echo "EXISTING CONTENT" > "$_tp/Tasks/active/my-feature.md"
out_task2="$(cmd_task "My Feature" 2>&1)"
assert_contains "existing task loaded"        "$out_task2" "Existing"
assert_file_contains "task not overwritten"   "$_tp/Tasks/active/my-feature.md" "EXISTING CONTENT"

( cmd_task "" 2>/dev/null ); rc_noname=$?
assert_exit_nonzero "task without name -> exit != 0" "$rc_noname"

# --- Suite 7: cmd_remember (canonical plural dirs) ---
suite "cmd_remember"
_mp="$TMPDIR_BRAIN/testproject"
out_rem="$(cmd_remember "pattern" "Use Composition" "prefer composition" 2>&1)"
assert_file_exists "pattern created"          "$_mp/Memory/patterns/use-composition.md"
assert_file_contains "pattern has type"       "$_mp/Memory/patterns/use-composition.md" "pattern"
assert_file_contains "pattern has date"       "$_mp/Memory/patterns/use-composition.md" "2026-05-30"
assert_file_contains "pattern has project"    "$_mp/Memory/patterns/use-composition.md" "testproject"
assert_contains "output confirms Saved"       "$out_rem" "Saved"
assert_file_contains "INDEX count updated"    "$_mp/INDEX.md" "Patterns: 1 files"

( cmd_remember "decision" "REST over GraphQL" "" 2>/dev/null )
assert_file_exists "decision created" "$_mp/Memory/decisions/rest-over-graphql.md"

( cmd_remember "gotcha" "Null pointer in loop" "" 2>/dev/null )
assert_file_exists "gotcha created" "$_mp/Memory/gotchas/null-pointer-in-loop.md"

( cmd_remember "note" "Deploy on friday" "never" 2>/dev/null )
assert_file_exists "note created" "$_mp/Memory/notes/deploy-on-friday.md"

( cmd_remember "bad_type" "x" "" 2>/dev/null ); rc_inv=$?
assert_exit_nonzero "invalid type -> exit != 0" "$rc_inv"

( cmd_remember "pattern" "" "" 2>/dev/null ); rc_noname=$?
assert_exit_nonzero "name required" "$rc_noname"

( cmd_remember "" "x" "" 2>/dev/null ); rc_notype=$?
assert_exit_nonzero "type required" "$rc_notype"

echo "ORIGINAL CONTENT" > "$_mp/Memory/patterns/use-composition.md"
( cmd_remember "pattern" "Use Composition" "new content" 2>/dev/null )
assert_file_contains "existing memory keeps original" \
    "$_mp/Memory/patterns/use-composition.md" "ORIGINAL CONTENT"
assert_file_contains "existing memory gets dated update" \
    "$_mp/Memory/patterns/use-composition.md" "## Update 2026-05-30"
assert_file_contains "update carries new content" \
    "$_mp/Memory/patterns/use-composition.md" "new content"

( cmd_remember "pattern" "Use Composition" "" 2>/dev/null )
out_rem_noc="$(cmd_remember "pattern" "Use Composition" "" 2>&1)"
assert_contains "no content -> no update, just shows" "$out_rem_noc" "Already exists"

# --- Suite 8: cmd_done ---
suite "cmd_done"
_tp="$TMPDIR_BRAIN/testproject"
( cmd_task "Done Feature" 2>/dev/null )
out_done="$(cmd_done "learning A; learning B" 2>&1)"
assert_file_exists "task moved to done"     "$_tp/Tasks/done/done-feature.md"
assert_file_contains "done has 100%"        "$_tp/Tasks/done/done-feature.md" "100%"
assert_file_contains "timeline has entry"   "$_tp/Logs/timeline.md" "Done Feature"
assert_file_contains "current-task cleared" "$_tp/Context/current-task.md" "No active task"
assert_contains "output confirms completed" "$out_done" "completed"
assert_file_exists "note: learning A" "$_tp/Memory/notes/learning-a.md"
assert_file_exists "note: learning B" "$_tp/Memory/notes/learning-b.md"

rm -f "$_tp/Context/current-task.md"
( cmd_done "" 2>/dev/null ); rc_notask=$?
assert_exit_nonzero "done without current-task -> exit != 0" "$rc_notask"

# --- Suite 9: cmd_context ---
suite "cmd_context"
( cmd_task "Context Task" 2>/dev/null )
out_ctx="$(cmd_context 2>&1)"
assert_contains "context shows project"  "$out_ctx" "testproject"
assert_contains "context shows Patterns" "$out_ctx" "Patterns"
assert_contains "context shows path"     "$out_ctx" "$TMPDIR_BRAIN"

detect_project() { echo "brand-new-project"; }
out_ctx2="$(cmd_context 2>&1)"
assert_contains "new project: auto-init hint" "$out_ctx2" "automatically"
detect_project() { echo "testproject"; }

# --- Suite 10: subprocess dispatch ---
suite "subprocess (dispatch)"
out_path="$(bash "$BRAIN_SCRIPT" path "my-project" 2>&1)" || true
assert_contains "path includes name" "$out_path" "my-project"
out_help="$(bash "$BRAIN_SCRIPT" unknown-cmd-xyz 2>&1)"
assert_contains "unknown shows help" "$out_help" "brain"
assert_contains "help lists init"     "$out_help" "init"
assert_contains "help lists remember" "$out_help" "remember"
assert_contains "help lists task"     "$out_help" "task"
assert_contains "help lists done"     "$out_help" "done"

# --- Suite 11: cmd_remember auto-creates target dir ---
suite "cmd_remember auto-creates dir"
detect_project() { echo "proj-no-dirs"; }
( cmd_remember "pattern" "Auto Dir" "no pre-created dir" 2>/dev/null )
assert_file_exists "remember creates Memory/patterns itself" \
    "$TMPDIR_BRAIN/proj-no-dirs/Memory/patterns/auto-dir.md"
detect_project() { echo "testproject"; }

# --- Suite 12: global preferences ---
suite "preference (global)"
out_pref="$(cmd_remember "preference" "Use Nvim" "preferred editor is nvim" 2>&1)"
assert_file_exists "preference goes to _global" \
    "$TMPDIR_BRAIN/_global/preferences/use-nvim.md"
assert_file_contains "preference has content" \
    "$TMPDIR_BRAIN/_global/preferences/use-nvim.md" "nvim"
assert_file_contains "preference marked global" \
    "$TMPDIR_BRAIN/_global/preferences/use-nvim.md" "(global)"
out_gmd="$(emit_global_md 2>&1)"
assert_contains "emit_global_md lists preference" "$out_gmd" "nvim"

# --- Suite 13: context-md + auto-init ---
suite "context-md + auto-init"
detect_project() { echo "proj-autoinit"; }
out_cmd_md="$(cmd_context_md 2>&1)"
assert_contains "context-md has header"           "$out_cmd_md" "Mega Brain"
assert_contains "context-md includes global pref" "$out_cmd_md" "nvim"
assert_dir_exists "auto-init created structure"   "$TMPDIR_BRAIN/proj-autoinit/Context"
assert_file_exists "auto-init created INDEX"      "$TMPDIR_BRAIN/proj-autoinit/INDEX.md"
detect_project() { echo "testproject"; }

# --- Suite 14: hook-session-end ---
suite "hook-session-end"
detect_project() { echo "proj-sessend"; }
( cmd_hook_session_end "claude" 2>/dev/null )
assert_file_contains "session-end records timeline" \
    "$TMPDIR_BRAIN/proj-sessend/Logs/timeline.md" "session ended (claude)"
detect_project() { echo "testproject"; }

# --- Suite 15: memory index in loaders ---
suite "memory index"
detect_project() { echo "proj-index"; }
( cmd_remember "gotcha" "Big Table Lock" "ALTER TABLE locks big tables" 2>/dev/null )
out_idx="$(cmd_context_md 2>&1)"
assert_contains "context-md lists memory link" "$out_idx" "[[Memory/gotchas/big-table-lock]]"
assert_contains "context-md lists description" "$out_idx" "ALTER TABLE locks big tables"
assert_contains "context-md explains on-demand load" "$out_idx" "search"
out_load_idx="$(cmd_load 2>&1)"
assert_contains "load lists memory link" "$out_load_idx" "[[Memory/gotchas/big-table-lock]]"
detect_project() { echo "testproject"; }

# --- Suite 16: cmd_search ---
suite "cmd_search"
detect_project() { echo "proj-index"; }
out_search="$(cmd_search "ALTER TABLE" 2>&1)"
assert_contains "search finds project memory" "$out_search" "big-table-lock"
out_search_g="$(cmd_search "nvim" 2>&1)"
assert_contains "search covers global partition" "$out_search_g" "use-nvim"
out_search_none="$(cmd_search "zzz-no-such-term-zzz" 2>&1)"
assert_contains "search without hits says so" "$out_search_none" "(no results)"
( cmd_search "" 2>/dev/null ); rc_search=$?
assert_exit_nonzero "search without term -> exit != 0" "$rc_search"
detect_project() { echo "testproject"; }

# --- Suite 17: cmd_handoff ---
suite "cmd_handoff"
detect_project() { echo "proj-handoff"; }
( cmd_handoff "refactored auth; decided on JWT; next: refresh tokens" 2>/dev/null )
_hp="$TMPDIR_BRAIN/proj-handoff"
assert_file_exists "last-session.md created" "$_hp/Context/last-session.md"
assert_file_contains "handoff has summary"   "$_hp/Context/last-session.md" "next: refresh tokens"
assert_file_contains "timeline records handoff" "$_hp/Logs/timeline.md" "handoff"
out_ho_ctx="$(cmd_context_md 2>&1)"
assert_contains "context-md injects handoff" "$out_ho_ctx" "Last session handoff"
assert_contains "context-md has handoff body" "$out_ho_ctx" "next: refresh tokens"
( cmd_handoff "second session summary" 2>/dev/null )
assert_file_contains "handoff overwritten with latest" "$_hp/Context/last-session.md" "second session"
assert_file_not_contains "old handoff not in last-session" "$_hp/Context/last-session.md" "refresh tokens"
( cmd_handoff "" 2>/dev/null ); rc_ho=$?
assert_exit_nonzero "handoff without summary -> exit != 0" "$rc_ho"
detect_project() { echo "testproject"; }

# --- Suite 18: legacy singular-dir migration ---
suite "legacy migration"
_lp="$TMPDIR_BRAIN/proj-legacy"
mkdir -p "$_lp/Memory/pattern"
echo "# Old Pattern" > "$_lp/Memory/pattern/old-pattern.md"
ensure_structure "$_lp"
assert_file_exists "legacy memory moved to plural dir" "$_lp/Memory/patterns/old-pattern.md"
if [ ! -d "$_lp/Memory/pattern" ]; then _ok "legacy dir removed"
else _fail "legacy dir removed -> Memory/pattern still exists"; fi

# --- Suite 19: cmd_precompact ---
suite "cmd_precompact"
detect_project() { echo "proj-precompact"; }
( cmd_precompact "auto" "- user: fix the login bug
- assistant: done, refactored auth.ts" 2>/dev/null )
_pp="$TMPDIR_BRAIN/proj-precompact"
assert_file_exists "last-session.md created" "$_pp/Context/last-session.md"
assert_file_contains "snapshot labeled pre-compaction" "$_pp/Context/last-session.md" "pre-compaction snapshot"
assert_file_contains "snapshot has trigger" "$_pp/Context/last-session.md" "trigger: auto"
assert_file_contains "snapshot has digest" "$_pp/Context/last-session.md" "refactored auth.ts"
assert_file_contains "timeline records compaction" "$_pp/Logs/timeline.md" "context compacted (auto)"
out_pc_ctx="$(cmd_context_md 2>&1)"
assert_contains "context-md injects snapshot" "$out_pc_ctx" "refactored auth.ts"
( cmd_precompact "manual" "" 2>/dev/null )
assert_file_contains "empty digest -> placeholder" "$_pp/Context/last-session.md" "no digest captured"
assert_file_contains "trigger recorded" "$_pp/Context/last-session.md" "trigger: manual"
detect_project() { echo "testproject"; }

# --- Native memory bridge (Claude) ---
suite "cmd_bridge_native"
detect_project() { echo "proj-bridge"; }
_nb_home="$TMPDIR_BRAIN/home-bridge"
_nb_native="$_nb_home/.claude/projects/-workspace-projects-proj-bridge/memory"
_nb_vault="$TMPDIR_BRAIN/proj-bridge/native"
mkdir -p "$_nb_native"
printf 'native index\n' > "$_nb_native/MEMORY.md"
printf 'user prefers pt-BR\n' > "$_nb_native/feedback_lang.md"
# A clashing file already in the vault with different content: both kept.
mkdir -p "$_nb_vault"
printf 'vault version\n' > "$_nb_vault/feedback_lang.md"
( cmd_bridge_native "$_nb_native" )
if [ -L "$_nb_native" ] && [ "$(readlink "$_nb_native")" = "$_nb_vault" ]; then _ok "real dir replaced by a symlink into the vault"
else _fail "real dir replaced by a symlink into the vault"; fi
assert_file_contains "native file copied to the vault" "$_nb_vault/MEMORY.md" "native index"
assert_file_contains "clash keeps the vault's file" "$_nb_vault/feedback_lang.md" "vault version"
assert_file_contains "clash keeps the native file as .native" "$_nb_vault/feedback_lang.native.md" "pt-BR"
_nb_before="$(ls -la "$_nb_vault" | md5sum)"
( cmd_bridge_native "$_nb_native" )
assert_eq "second run leaves everything unchanged" "$(ls -la "$_nb_vault" | md5sum)" "$_nb_before"
if [ -L "$_nb_native" ]; then _ok "second run keeps the symlink"; else _fail "second run keeps the symlink"; fi
# Missing native dir -> created as a symlink.
_nb_missing="$_nb_home/.claude/projects/-workspace-projects-other/memory"
( cmd_bridge_native "$_nb_missing" )
if [ -L "$_nb_missing" ]; then _ok "missing native dir becomes a symlink"; else _fail "missing native dir becomes a symlink"; fi
# Writes through the link land in the vault.
printf 'x\n' > "$_nb_native/new_note.md"
assert_file_exists "native write lands in the vault" "$_nb_vault/new_note.md"
# A link into another project's vault folder is repointed, not merged.
mkdir -p "$TMPDIR_BRAIN/proj-other/native"
printf 'other project secret\n' > "$TMPDIR_BRAIN/proj-other/native/other.md"
_nb_cross="$_nb_home/.claude/projects/-workspace-projects-cross/memory"
mkdir -p "$(dirname "$_nb_cross")"
ln -s "$TMPDIR_BRAIN/proj-other/native" "$_nb_cross"
( cmd_bridge_native "$_nb_cross" )
if [ "$(readlink "$_nb_cross")" = "$_nb_vault" ]; then _ok "link into another vault folder is repointed"
else _fail "link into another vault folder is repointed -> $(readlink "$_nb_cross")"; fi
if [ ! -e "$_nb_vault/other.md" ]; then _ok "other project's memory not copied in"
else _fail "other project's memory not copied in"; fi
assert_file_exists "other project's memory left in place" "$TMPDIR_BRAIN/proj-other/native/other.md"
# Vault unreachable -> nothing touched.
_nb_untouched="$TMPDIR_BRAIN/untouched/memory"
mkdir -p "$_nb_untouched"; printf 'keep\n' > "$_nb_untouched/a.md"
( CONTEXT_BASE="$TMPDIR_BRAIN/no-such-vault"; cmd_bridge_native "$_nb_untouched" )
if [ -d "$_nb_untouched" ] && [ ! -L "$_nb_untouched" ]; then _ok "vault unreachable: native dir untouched"
else _fail "vault unreachable: native dir untouched"; fi
# Module off: the start hook never calls the bridge (gated in the adapter).
_hook="$(dirname "$BRAIN_SCRIPT")/hooks/start-claude-codex.sh"
_nb_off="$TMPDIR_BRAIN/off-home/.claude/projects/-tmp/memory"
mkdir -p "$_nb_off"; printf 'keep\n' > "$_nb_off/a.md"
( cd "$TMPDIR_BRAIN" && HOME="$TMPDIR_BRAIN/off-home" ALCATRAZ_MOD_MEGABRAIN=off ALCATRAZ_HELPER=true \
    bash "$_hook" claude </dev/null >/dev/null 2>&1 )
if [ -d "$_nb_off" ] && [ ! -L "$_nb_off" ]; then _ok "module off: native dir untouched"
else _fail "module off: native dir untouched"; fi

suite "context-md --for (native index)"
out_ctx_codex="$(cmd_context_md --for codex 2>&1)"
assert_contains "codex sees native notes" "$out_ctx_codex" "[[native/new_note]]"
out_ctx_claude="$(cmd_context_md --for claude 2>&1)"
if echo "$out_ctx_claude" | grep -qF "[[native/"; then _fail "claude must not get native/ (loads MEMORY.md itself)"
else _ok "claude skips native/ (loads MEMORY.md itself)"; fi
detect_project() { echo "testproject"; }

suite "cmd_link_session"
detect_project() { echo "proj-link"; }
( cmd_task "fix login accents" >/dev/null 2>&1 )
( cmd_link_session "sess-123" )
( cmd_link_session "sess-123" )
_lk="$TMPDIR_BRAIN/proj-link/Context/sessions.tsv"
assert_file_contains "session linked to the active task" "$_lk" "$(printf 'sess-123\tfix login accents')"
assert_eq "relinking the same pair is a no-op" "$(wc -l < "$_lk" | tr -d ' ')" "1"
( cmd_done "" >/dev/null 2>&1 )
( cmd_link_session "sess-456" )
assert_file_not_contains "no active task -> nothing recorded" "$_lk" "sess-456"
detect_project() { echo "testproject"; }

# --- Suite: automatic pauses keep the handoff ---
suite "pause-all / autosave keep a real handoff"
detect_project() { echo "proj-autosave"; }
( cmd_task "refactor auth" >/dev/null 2>&1 )
( cmd_handoff "refactored auth; next: migration" >/dev/null 2>&1 )
_ap="$TMPDIR_BRAIN/proj-autosave"
_task="$_ap/Tasks/active/refactor-auth.md"
( cmd_pause "auto: periodic autosave" >/dev/null 2>&1 )
assert_file_contains "periodic autosave keeps the handoff" "$_ap/Context/last-session.md" "next: migration"
assert_file_contains "periodic autosave stamps the task" "$_task" "PAUSED"
_lines_before=$(wc -l < "$_task")
( cmd_pause "auto: periodic autosave" >/dev/null 2>&1 )
( cmd_pause "auto: periodic autosave" >/dev/null 2>&1 )
assert_eq "repeated autosaves don't grow the task file" "$(wc -l < "$_task")" "$_lines_before"
assert_file_not_contains "autosave adds no timeline noise" "$_ap/Logs/timeline.md" "periodic autosave"
( cmd_pause "auto: container stop" >/dev/null 2>&1 )
assert_file_contains "container stop keeps the handoff" "$_ap/Context/last-session.md" "next: migration"
assert_file_contains "container stop is in the timeline" "$_ap/Logs/timeline.md" "auto: container stop"
( cmd_pause "stopping for lunch, half of the tests pass" >/dev/null 2>&1 )
assert_file_contains "a manual pause still writes last-session" "$_ap/Context/last-session.md" "stopping for lunch"
rm -f "$_ap/Context/last-session.md"
( cmd_pause "auto: container stop" >/dev/null 2>&1 )
assert_file_contains "auto pause writes last-session when none exists" "$_ap/Context/last-session.md" "(auto)"
( cmd_pause "auto: container restart" >/dev/null 2>&1 )
assert_file_contains "an auto pause may replace an auto pause" "$_ap/Context/last-session.md" "container restart"
detect_project() { echo "testproject"; }

suite "pause-all with the module off"
detect_project() { echo "proj-module-off"; }
_off_out="$(ALCATRAZ_MOD_MEGABRAIN=off cmd_pause_all "auto: x" 2>&1)"
assert_contains "pause-all says the module is off" "$_off_out" "Mega Brain is off"
assert_eq "pause-all created no vault folder" "$([ -e "$TMPDIR_BRAIN/proj-module-off" ] && echo yes || echo no)" "no"
detect_project() { echo "testproject"; }

# --- Sandbox vault layout: read-only root and _global, rw project folder ---
suite "sandbox vault layout (per-project mounts)"
if [ "$(id -u)" -eq 0 ]; then
    _ok "skipped as root (permissions are not enforced)"
else
    _sv="$TMPDIR_BRAIN/sandbox-vault"
    mkdir -p "$_sv/proj-sb" "$_sv/_global/preferences" "$_sv/_global/Memory"
    printf 'use tabs\n' > "$_sv/_global/preferences/style.md"
    chmod 555 "$_sv/_global/preferences" "$_sv/_global/Memory" "$_sv/_global" "$_sv"
    (
        CONTEXT_BASE="$_sv"
        detect_project() { echo "proj-sb"; }
        cmd_remember note "first note" "hello" >/dev/null 2>&1
    )
    assert_file_exists "mounted project: notes still saved" "$_sv/proj-sb/Memory/notes/first-note.md"
    out_sb="$( CONTEXT_BASE="$_sv"; detect_project() { echo "proj-sb"; }; cmd_context_md 2>&1 )"
    assert_contains "read-only _global still loaded" "$out_sb" "use tabs"
    out_pref="$( CONTEXT_BASE="$_sv"; detect_project() { echo "proj-sb"; }; cmd_remember preference "x" "y" 2>&1 )"
    assert_exit_nonzero "preference refused while _global is read-only" $?
    assert_contains "preference refusal explains why" "$out_pref" "read-only in the sandbox"
    out_un="$( CONTEXT_BASE="$_sv"; detect_project() { echo "not-mounted"; }; cmd_remember note "n" "c" 2>&1 )"
    assert_exit_nonzero "unmounted project cannot write" $?
    assert_contains "unmounted project gets a clear message" "$out_un" "only projects mounted by Alcatraz"
    _sb_native="$TMPDIR_BRAIN/sb-home/.claude/projects/-workspace-projects-proj-sb/memory"
    mkdir -p "$_sb_native"; printf 'n\n' > "$_sb_native/a.md"
    ( CONTEXT_BASE="$_sv"; detect_project() { echo "proj-sb"; }; cmd_bridge_native "$_sb_native" ) >/dev/null 2>&1
    if [ -L "$_sb_native" ] && [ "$(readlink "$_sb_native")" = "$_sv/proj-sb/native" ]; then
        _ok "bridge works with a read-only vault root"
    else _fail "bridge works with a read-only vault root"; fi
    chmod -R u+w "$_sv"
fi
detect_project() { echo "testproject"; }

# --- Result ---
echo ""
echo "========================================"
echo " Result: $PASS passed, $FAIL failed"
echo "========================================"

if [ ${#ERRORS[@]} -gt 0 ]; then
    echo ""
    echo "Failures:"
    for e in "${ERRORS[@]}"; do echo "  x $e"; done
fi

[ "$FAIL" -eq 0 ]
