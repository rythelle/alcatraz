# Commands

## Interactive TUI

The TUI is the easiest way to drive Alcatraz. Launch it anytime with `alcatraz` (no arguments). Navigate with the arrow keys or `j`/`k`, press `Enter` to select, `q` to quit.

**Screens (press the key to jump):**

| Screen | Key | What it does |
| --- | --- | --- |
| **Dashboard** | `d` | Menu of every operation (the default on startup) |
| **Run** | `r` | Start the sandbox with a project path or a saved alias |
| **Exec** | `e` | Run a one-off command inside the container without opening a shell |
| **Shell** | `s` | Open an interactive bash/zsh shell (starts the container if needed) |
| **Workspaces** | `w` | View and switch between projects. `s` opens a shell in one, with no container restart if it's already mounted (via `PROJECT_PATHS`, for instance) |
| **Status** | `t` | Check whether containers are running, plus the current workspace and resource usage |
| **Stats** | n/a | Token usage and cost per day and model, metered by Guard |
| **Sessions** | n/a | Resumable AI conversations per model. Press `1` to `4` to reopen one in a shell (it runs `claude --continue` and friends), or `s` for a plain shell |
| **Checkpoints** | n/a | Browse workspace snapshots and roll back in place. Type a `#` or hash, leave it empty for the latest, and confirm |
| **Logs** | `l` | Tail live logs from the `alcatraz`, `guard` or `squid` services |
| **Tests** | `x` | Run `test-guard` (Guard pattern tests) or `test-security` (the isolation suite) |
| **Guard** | `g` | Manage Guard rules: add, list, test or audit redactions. It's the TUI version of `alcatraz guard` |

**Common workflows:**

- **Start a project:** press `r`, type a path or alias, hit `Enter`
- **Run a command:** press `e`, type the command, hit `Enter`. No shell prompt, it just runs
- **Check status:** press `t` to see running containers and the current workspace
- **Manage Guard rules:** press `g` to add custom redactions, test patterns and view the mode
- **View logs:** press `l`, pick a service (alcatraz/guard/squid), and watch the live output
- **Save a project shortcut:** in the Run screen, type a path and press `Enter`. You'll be offered the chance to save it as an alias for next time
- **Rebuild the image:** Dashboard → **Rebuild & Run** → confirm. You need this after changing the Guard code or `Dockerfile.alcatraz`, for example to pick up new features like `stats`. Nothing is lost: credentials, sessions, caches and Mega Brain memory all live in volumes or host paths, and only `/tmp` gets cleared.

**Inside the Guard screen (press `g`):**

- `a` adds a new rule, literal or regex
- `l` lists your custom rules with the values masked
- `t` runs a piece of text through the live redaction engine
- `s` shows the current mode (balanced or strict)
- `m` toggles the mode between balanced and strict
- `d` deletes a custom rule
- `u` shows the audit of what's been redacted since startup
- `r` shows the reload status of `guard-rules.yml`

**Tips:**

- If the container isn't running, most screens will start it for you.
- All menu navigation works without a mouse.
- Press `?` on any screen for context-sensitive help, where it's available.

## Commands

Everything goes through `alcatraz`.

```bash
alcatraz                          # Interactive TUI
alcatraz run [PATH|ALIAS]         # Start sandbox, mount PATH or saved alias (auto-saves as favorite)
alcatraz run --rebuild            # Start with a forced image rebuild
alcatraz shell [PATH|ALIAS]       # Open a shell (starts, or restarts to mount the project, if needed)
alcatraz exec 'COMMAND'           # Run a one-off command in the container
alcatraz modules [NAME on|off]    # List/toggle optional modules (edits .env)
alcatraz spawn "<task>"           # [module] Run a task in a disposable sibling sandbox
alcatraz spawn-watch              # [module] Serve in-shell spawn/websearch requests from the host
alcatraz stop                     # Stop all containers
alcatraz status                   # Show running status and current workspace
alcatraz stats                    # [module] Token usage/cost report metered by the Guard
alcatraz sessions                 # [module] List resumable AI sessions per model
alcatraz logs [SERVICE]           # Tail logs: alcatraz (default), guard, squid
alcatraz save NAME [PATH]         # Save a workspace alias
alcatraz list                     # List saved aliases
alcatraz remove NAME              # Remove a saved alias
alcatraz clean                    # Stop + delete containers and volumes (destructive)
alcatraz checkpoint [MSG]         # [module] Snapshot the workspace (auto on run/exec)
alcatraz checkpoints              # [module] List workspace checkpoints
alcatraz rollback [N|HASH]        # [module] Restore workspace files to a checkpoint
alcatraz resources                # Live Docker resource stats
alcatraz guard ...                # Manage Guard rules (add/list/mode/test/status/audit/allow/mocks)
alcatraz build                    # Build the images locally (after editing squid.d/ or the Dockerfiles)
alcatraz version                  # Print the CLI version
alcatraz completion SHELL         # Shell completion script (bash, zsh, fish, powershell)
alcatraz test-guard               # Run Guard sanitizer tests
alcatraz test-security            # Run full security isolation test suite
```

Commands marked `[module]` belong to a module (checkpoints, sessions and stats are on by default; spawn and websearch are opt-in). When the module is off they're
hidden from `--help` and print an "enable with `ALCATRAZ_MOD_…=on`" notice instead of
running. See [Modules](../README.md#the-core-and-the-modules-around-it).

The `guard` subcommand manages `~/.alcatraz/guard-rules.yml`. See [Guard](guard.md#guard):

```bash
alcatraz guard add --name <n> --literal <value>   # or --regex <pattern>
alcatraz guard list                               # custom rules (masked)
alcatraz guard mode balanced|strict               # show or set sensitivity
alcatraz guard test "<text>"                      # run text through the live engine
alcatraz guard status                             # rules, mode, reload state
alcatraz guard audit                              # what has been redacted
alcatraz guard allow "<value>" --type cpf         # let one mock literal through (project's mocks.yml)
alcatraz guard allow "<value>" --global           # …or guard-rules.yml's allowlist
alcatraz guard mocks                              # every always-allowed value, by origin
alcatraz guard mocks --approve                    # approve PENDING project values on this host
```

**Workspace aliases** let you switch between projects without typing full paths:

```bash
alcatraz save api ~/projects/my-api
alcatraz save web ~/projects/my-web

alcatraz run api    # mounts ~/projects/my-api
alcatraz stop
alcatraz run web    # mounts ~/projects/my-web
```

### Workspace checkpoints: an undo button for your files

A checkpoint is a snapshot of your **project files** that you can roll back to. Think of it
as a sandbox-level undo. It works for **every** model, not just Claude's `/rewind`, and it
even reverses **bash side effects** that a chat-level rewind can't touch: a script that
deleted files, a refactor that went sideways, an overwrite.

**How it stays out of your way.** Every `alcatraz run` and `exec` takes a snapshot
automatically, respecting `.gitignore`, and stores it in a *shadow repository* on the
host (`~/.alcatraz/checkpoints/`), outside the project. It never touches your branches,
your staged changes, your working index or your commit history, and it never runs git
against your project's `.git`: the sandbox can write that folder, so its config (hooks,
`core.fsmonitor`, filter drivers) is never trusted on the host. It's a parallel timeline
only Alcatraz can see, and the sandbox can't rewrite it. The one requirement is that the
project be a git repo, so run `git init` if it isn't. Snapshots taken before this change
stayed on `refs/alcatraz/checkpoints` in the project's repo.

**From the TUI**, open **Checkpoints** on the main menu. It lists your snapshots with 1
being the most recent, you type a number or a hash, and it rolls back right there.

**From the CLI:**

```bash
alcatraz checkpoints                 # list them: 1. 03824f8  2026-07-04 20:50  auto: session start
alcatraz rollback                    # restore the latest snapshot
alcatraz rollback 3                  # ...or the 3rd one (or a commit hash)
alcatraz checkpoint "pre-refactor"   # take a manual snapshot with a label
```

**Rolling back is itself reversible.** Before restoring, it snapshots the current state and
prints that hash, so if you went back too far, `alcatraz rollback <hash>` brings you
forward again. Turn off the automatic snapshots with `ALCATRAZ_AUTO_CHECKPOINT=0`.

> **Checkpoints vs sessions.** They undo different things. A **checkpoint** restores your
> **files**, what's on disk. A **session** (below) restores an AI **conversation**, the
> model's context. They complement each other: you can reopen yesterday's conversation
> *and* roll the files back to a known-good point.

**`PROJECT_PATHS`** goes in `.env` and mounts extra projects alongside the active one. Every project, the one you started with `alcatraz run` and each path in `PROJECT_PATHS`, shows up at `/workspace/projects/<folder-name>` inside the container:

```bash
# .env
PROJECT_PATHS=/home/you/projects/api,/home/you/projects/web
# Inside the container:
#   /workspace/projects/my-app   ← active project (from alcatraz run)
#   /workspace/projects/api      ← from PROJECT_PATHS
#   /workspace/projects/web      ← from PROJECT_PATHS
```

**What survives `stop` and `run` cycles:**

| Data                        | Persists | Storage                          |
| --------------------------- | -------- | -------------------------------- |
| Your project files          | Yes      | Host bind mount (`/workspace/projects/<name>`) |
| Claude / opencode auth      | Yes      | Named volumes                    |
| AI sessions / chat history  | Yes      | Named volumes (`~/.claude`, `~/.codex`, `~/.gemini`, opencode state) |
| npm cache                   | Yes      | Named volumes                    |
| Mega Brain memory           | Yes      | Host path (`AI_CONTEXT_PATH`)    |
| `/tmp`, shell history       | No       | tmpfs, cleared on stop           |

> `alcatraz clean` removes everything, named volumes included. Use it only when you want a full reset.

### Resuming sessions: continue an AI conversation

A *session* is a saved AI conversation you can pick up where you left off. Each CLI stores
its history in a named volume, so sessions survive `stop` and `run` cycles and even an
image rebuild. Only `alcatraz clean` wipes them.

**What the Sessions screen is.** Open **Sessions** on the main menu and you get one
**navigable list, newest first**. Only tools that actually have saved sessions show up, so
there's no wall of empty rows. Each line is a resumable session:

```
   TOOL       TITLE                                    PROJECT           WHEN
▶  Claude     Fix login accents                        retro-job-hub     2026-07-05 02:33
   Claude     add-resume-export                        resume-adapter    2026-07-04 18:12
   Codex      Add retry to the API client              retro-job-hub     2026-07-04 02:33
   opencode   1 session (latest)                       1 session (lat…   2026-07-03 21:40

  ↑/↓ select • enter resume • s shell • r refresh • ESC back
```

The **TITLE** is the most explicit thing known about the session: a manual title
(`/rename` in Claude, a renamed Codex thread), then the active Mega Brain task the session
worked on, then the CLI's own generated summary (Claude), then the first message you typed
(first ~60 characters), and finally the project name. A damaged session file just falls
through to the next source: the session is always listed.

Highlight one and press **enter**. Alcatraz opens a shell that resumes it and stays
interactive. Claude and Codex sessions are listed **individually**: each row carries its
real project directory and id, read from the session file, so enter runs
`claude --resume <id>` / `codex resume <id>` in the right project. Gemini and opencode get
one row each, which hands off to their native picker or continues the latest.

**Choosing *which* session from the CLI:**

| CLI | Resume the latest | Pick a specific one |
|---|---|---|
| Claude Code | `claude --continue` | `claude --resume` (picker), or `claude --resume <id>` |
| Codex | `codex resume` (picker) | `codex resume`, then choose |
| Gemini CLI | n/a | save with `/chat save <tag>`, later `/chat resume <tag>` |
| opencode | `opencode --continue` | `opencode --session <id>` |

**Sessions are per-project.** A session belongs to the project directory it was created in,
and resuming acts on the *active* project. To reach another project's sessions, switch the
active project in **Workspaces** first, then open Sessions. In a shell you can also just
`cd` into the project and run `claude --resume` there.

### `alcatraz spawn`: disposable sibling sandboxes

`spawn` offloads noisy exploration, such as reading big files or chasing call chains, to a
throwaway sibling of the sandbox. It gets a read-only project and the same Guard and
Lighthouse egress, runs one task non-interactively, and returns only the conclusion so the
main session stays lean. An in-shell bridge lets an agent request one without ever getting
Docker access.

It's an **optional module, off by default**. Enable it with `ALCATRAZ_MOD_SPAWN=on`, or
from the TUI Modules screen. For the full story, the flags and the request bridge, see
**[docs/modules/spawn.md](modules/spawn.md)**.

### `websearch`: searching the web from inside the jail

The sandbox has no route to the internet, and search engines are deliberately kept off the
allowlist. `websearch` doesn't change that. It asks the **host** to run one lookup and
prints the hits back in the shell, so an agent's findings land straight in its context.

```bash
# inside alcatraz shell
websearch "bun 1.2 breaking changes"
```

On the host, `alcatraz spawn-watch` (alias `alcatraz bridge`) serves the request. No agent
and no shell runs for a search: an approved request is exactly one https GET. Because the
query itself leaves the box, it has to look like search terms (one line, 256 characters or
fewer, no URLs or encoded blobs), it's piped through the Guard engine and refused outright
if it carries a secret, a human approves every single one, and it's rate limited and
logged.

It's an **optional module, off by default**. Enable it with `ALCATRAZ_MOD_WEBSEARCH=on`.
For the full story and the threat model, see
**[docs/modules/websearch.md](modules/websearch.md)**.
