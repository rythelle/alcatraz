*[English](mega-brain.md) · [Português](../pt-BR/modules/mega-brain.md)*

# Mega Brain: per-project persistent memory

> **Optional module (opt-in, off by default).** Enable it with
> `ALCATRAZ_MOD_MEGABRAIN=on` in `.env`, or from the TUI **Modules** screen, then
> run `alcatraz run`. While it's off, the session hooks load and save no memory,
> nothing is written to the vault, and Claude's and Gemini's native memory work as usual.

Persistent, per-project memory that lives on the host and syncs across sessions and
models. Start a session and the context gets injected automatically. End it and the
learnings get saved automatically. There's no manual `load` or `save` to remember.

**Where memory lives** is controlled by `AI_CONTEXT_PATH` in `.env`, and defaults to
`./.ai-context`. Point it at an Obsidian or OneDrive vault to sync across machines:

```bash
# .env
AI_CONTEXT_PATH=/mnt/c/Users/youruser/OneDrive/Documents/AIContext
```

**Available commands** (run these inside the container, or through `exec`):

```bash
mega-brain load                                # inspect the current context
mega-brain task "name"                         # set the active task
mega-brain remember pattern "name"             # save a code/design pattern
mega-brain remember decision "name"            # save an architectural decision
mega-brain remember gotcha "name"              # save a gotcha or pitfall
mega-brain remember note "name"                # save a general note
mega-brain remember preference "name"          # save a preference (global partition; host only, read-only in the sandbox)
mega-brain done ["learning 1; learning 2"]     # finish a task and save learnings
mega-brain search "term"                       # grep the vault (project + global) on demand
mega-brain handoff "summary; next steps"       # end-of-session handoff (injected next session)
mega-brain pause "what's in progress"          # pause the active task mid-flight, keeping full context
mega-brain resume                              # reload a paused task and clear the PAUSED mark
mega-brain context                             # quick summary
```

**Pause instead of `--resume`.** `mega-brain pause` snapshots an in-progress task. It
marks the task `PAUSED` and writes `Context/last-session.md`, which gets injected at
the next session start, so you can stop mid-task and come back later with any model,
without relying on a tool's native `--resume`. `mega-brain resume` prints the saved
context and un-pauses the task.

**Autosave backstop.** The container's main process is a Mega Brain supervisor that
snapshots every mounted project automatically. On a graceful stop it traps `SIGTERM`
and runs `mega-brain pause-all` before exiting, and it also autosaves on a timer
(`MEGABRAIN_AUTOSAVE_SECS`, 300 seconds by default), so even a sudden `docker kill` or
an OOM loses at most that window. A `PreCompact` hook in Claude Code adds a third
checkpoint right before a long conversation gets compacted. Automatic snapshots never
replace a handoff you wrote: the timer only marks the active task `PAUSED`, and a stop
or restart only writes `last-session.md` when there is no handoff in it. With the module
off, the supervisor writes nothing.

**Dynamic per-project context.** In a shell, the current project's context loads by
itself the first time you enter its `/workspace/projects/<name>` directory, and again
whenever you `cd` into a different project. No reload, no manual `mega-brain load`.
Turn it off with `ALCATRAZ_NO_AUTOLOAD=1`.

At session start only an **index** of memories gets injected, one title and one line
each. The AI reads the full memory files on demand, which keeps the context window
lean. Saving an existing memory again appends a dated `## Update` section rather than
refusing.

**Compaction backstop (Claude Code).** Right before Claude compresses a long
conversation, a `PreCompact` hook snapshots a digest of the recent messages into the
vault, at `Context/last-session.md`. If the session dies after compaction without a
proper handoff, the next one still starts out knowing what was going on.

Memory is per-project, routed by git repo name. The `preference` type is the exception:
it writes to a global partition that applies across all projects.

**One memory, even for Claude.** Claude's own system prompt tells it to save memories in
its native directory (`~/.claude/projects/<dir>/memory`), and that instruction outranks
the Mega Brain skill. Instead of fighting it, the `SessionStart` hook turns that
directory into a **symlink into the vault** (`<project>/native/`), so whatever Claude
writes natively lands in Mega Brain too. An existing native directory is copied into the
vault first and only replaced once every file is verified there (a name clash keeps both,
the native one as `<name>.native.md`). Codex, Gemini and opencode see those notes in their
memory index; Claude already loads that directory's `MEMORY.md` itself, so it isn't listed
twice. Each session is also told, once, that its persistent memory *is* Mega Brain and to
prefer `mega-brain remember <type>`. Codex keeps its native memory in a database, not in
files, so it gets the instruction only (through `AGENTS.md`).

**Session titles.** When a session ends (or Claude compacts it), its id is linked to the
active task in `Context/sessions.tsv`. The TUI Sessions screen uses that to title the
session with the task's name.

## Trust boundary

The sandbox never sees the whole vault. Its vault folder is an empty, read-only tmpfs, and
Alcatraz binds on top of it only:

- each **mounted project's own folder**, read-write (`<vault>/<project>`, or
  `<vault>/<MEGABRAIN_GROUP_DIR>/<project>` for grouped repos);
- **`_global`**, read-only.

So an agent working in one project cannot read or change another project's memory, and
cannot plant instructions in the `_global` preferences that every project loads. Inside the
sandbox, `mega-brain remember preference` therefore refuses and says why: add global
preferences on the host, in `<AI_CONTEXT_PATH>/_global/preferences/` (plain markdown). A
project added after start gets its folder at the next restart, like its files; until then
its memory commands fail with a clear message instead of writing somewhere that is lost.

Projects mounted **together** in one container still share a trust zone: each can reach the
others' files and so their folders. Run repositories you don't trust in a separate session,
not alongside the ones you do. A project folder named `_global`, or named like
`MEGABRAIN_GROUP_DIR`, is refused at start, since its folder would be the global or group
one. Review `_global/` from time to time.

## Related `.env` settings

| Variable | Default | Description |
| -------- | ------- | ----------- |
| `AI_CONTEXT_PATH` | `./.ai-context` | Host path for the memory vault. Point it at an Obsidian or OneDrive folder to sync across machines. |
| `MEGABRAIN_AUTOSAVE_SECS` | `300` | Periodic-autosave interval in seconds. `0` disables the timer, though the SIGTERM snapshot on graceful stop still runs. |
| `MEGABRAIN_GROUP_PREFIX` | (none) | Repos whose name starts with this prefix are grouped into a vault subfolder. Set it together with `MEGABRAIN_GROUP_DIR`. |
| `MEGABRAIN_GROUP_DIR` | (none) | Vault subfolder name used when a repo matches the prefix. For example, prefix `acme-` and dir `Acme` gives `{vault}/Acme/acme-web`. |
