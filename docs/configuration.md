# Configuration

## Credentials

OAuth credentials live in named Docker volumes and survive between sessions. Authenticate once, then forget about it.

| Tool               | How auth works                                        |
| ------------------ | ----------------------------------------------------- |
| **Claude Code**    | OAuth: run `claude` inside the container once         |
| **Gemini CLI**     | OAuth: run `gemini auth` inside the container once    |
| **OpenAI / Codex** | API key: set `OPENAI_API_KEY` in `.env`               |
| **opencode**       | Provider key: set `ANTHROPIC_API_KEY` or similar in `.env` |

**First-time OAuth setup:**

```bash
alcatraz shell
# Inside the container:
claude        # opens a browser for OAuth (Claude Code)
gemini auth   # interactive auth flow (Gemini CLI)
exit
# Credentials persist across stop/run, so you only do this once
```

> **Note:** run `alcatraz clean && alcatraz run <project>` once after installing or updating, to create the home directory volume. After that, OAuth credentials survive `alcatraz stop`.

**API keys (OpenAI, opencode):**

```bash
# In .env:
OPENAI_API_KEY=sk-...
ANTHROPIC_API_KEY=sk-ant-...
```

### Git identity and repo tokens

So every AI commits as you and can push without improvising, set these in `.env`:

```bash
ALCATRAZ_GIT_NAME="Your Name"
ALCATRAZ_GIT_EMAIL=you@users.noreply.github.com
ALCATRAZ_GIT_TOKEN_GITHUB=github_pat_...     # fine-grained, scoped to the repos the AI needs
ALCATRAZ_GIT_TOKEN_GITLAB=glpat-...          # optional
ALCATRAZ_GITLAB_HOST=gitlab.com              # or your self-hosted GitLab
```

- The identity is written with `git config --global` at boot. A repo's own `user.name` /
  `user.email` still wins.
- Tokens never touch the disk. `~/.gitconfig` only names a credential helper
  (`alcatraz-git-credential`) that reads the token from the environment at push/fetch
  time, so nothing lands in the persisted home volume or in a remote URL (`git remote -v`).
  They are also exported as `GH_TOKEN` / `GITLAB_TOKEN` for `gh` / `glab`.
- The GitLab host joins the Lighthouse allowlist **only while** a GitLab token is set.
- Use fine-grained tokens limited to the repos the AI should touch (GitHub: *Contents:
  read and write*; GitLab: a project access token with `read_repository` /
  `write_repository`). If an agent ever echoes one, Guard redacts it.
- Checkpoint commits keep their own `alcatraz <checkpoint@alcatraz.local>` identity.

## Optional modules

These are **off by default**. Turn one on from the TUI **Modules** screen, with
`alcatraz modules <name> on`, or in the `.env` module block, then run `alcatraz run`.
Each has its own page with the full story:

- **[Mega Brain](modules/mega-brain.md)** gives you persistent, per-project memory
  that loads at session start and saves at session end, across sessions and models.
  `mega-brain pause` and `resume` let you stop a task mid-flight and pick it up later
  without a tool's native `--resume`. Vault path: `AI_CONTEXT_PATH`. Enable with
  `ALCATRAZ_MOD_MEGABRAIN=on`.

- **[spawn](modules/spawn.md)** offloads noisy exploration to a throwaway sibling
  sandbox (read-only project, same Guard and Lighthouse egress), runs one task
  non-interactively, and returns only the conclusion so the main session stays lean.
  Enable with `ALCATRAZ_MOD_SPAWN=on`.

- **[websearch](modules/websearch.md)** lets the sandbox ask the *host* for one web
  search and prints the hits right in the shell, without putting a single search engine
  on the Lighthouse allowlist. The host runs no agent for it: an approved request is
  exactly one https GET. Every query is validated, checked by Guard, approved by a human
  and logged. Enable with `ALCATRAZ_MOD_WEBSEARCH=on`.

Whatever is on, every AI session starts with one short **`alcatraz-instructions`** block:
the mock values Guard lets through (always), a "say why, and what you rejected" rule for
non-trivial decisions (always), plus the Mega Brain memory rule when
that module is on.

## Configuration (`.env`)

Copy `.env.example` to `.env` and adjust it. Docker Compose reads `.env` automatically at startup.

| Variable | Default | Description |
| -------- | ------- | ----------- |
| `OPENAI_API_KEY` | (none) | API key for OpenAI / Codex. Injected into the container at runtime. |
| `ANTHROPIC_API_KEY` | (none) | API key for opencode (Anthropic backend) or other tools that read this var. |
| `GOOGLE_API_KEY` | (none) | API key for Google / Gemini (API key auth, an alternative to OAuth). |
| `AI_CONTEXT_PATH` | `./.ai-context` | Host path for the Mega Brain memory vault. Point it at an Obsidian or OneDrive folder to sync across machines. |
| `PROJECT_PATHS` | (none) | Comma-separated list of extra project paths to mount alongside the active workspace. Each one appears at `/workspace/projects/<folder-name>` inside the container. |
| `ALCATRAZ_VAULT` | `1` | Guard reversible tokenization. `1` means redactions become opaque tokens restored on the response path; `0` means destructive `[REDACTED]` markers. |
| `MEGABRAIN_AUTOSAVE_SECS` | `300` | Mega Brain periodic-autosave interval in seconds. `0` disables the timer, though the SIGTERM snapshot on graceful stop still runs. |
| `NODE_VERSION` | `22.19` | Node.js version pre-installed in the container via NVM. Change it before rebuilding (`alcatraz run --rebuild`). |
| `MEGABRAIN_GROUP_PREFIX` | (none) | Optional. Repos whose name starts with this prefix are grouped into a vault subfolder. Set it together with `MEGABRAIN_GROUP_DIR`. |
| `MEGABRAIN_GROUP_DIR` | (none) | Vault subfolder name used when a repo matches `MEGABRAIN_GROUP_PREFIX`. For example, prefix `acme-` and dir `Acme` gives `{vault}/Acme/acme-web`. |
| `COMPOSE_PROJECT_NAME` | `alcatraz` | Docker Compose project name. Controls the container name prefix. Change it only if you run multiple Alcatraz instances. |
| `ALCATRAZ_MOD_CHECKPOINTS` | `on` | Safety-net module: workspace file undo (checkpoints and rollback). |
| `ALCATRAZ_MOD_SESSIONS` | `on` | Safety-net module: list and resume AI conversations. |
| `ALCATRAZ_MOD_STATS` | `on` | Safety-net module: token and cost report metered by Guard. |
| `ALCATRAZ_MOD_MEGABRAIN` | `off` | Opt-in module: per-project persistent memory. See [docs/modules/mega-brain.md](modules/mega-brain.md). |
| `ALCATRAZ_MOD_SPAWN` | `off` | Opt-in module: disposable sibling sandboxes. See [docs/modules/spawn.md](modules/spawn.md). |
| `ALCATRAZ_MOD_WEBSEARCH` | `off` | Opt-in module: web lookups fetched by the host. See [docs/modules/websearch.md](modules/websearch.md). |
| `ALCATRAZ_GIT_NAME` / `ALCATRAZ_GIT_EMAIL` | (none) | Global git identity inside the sandbox. Empty leaves git untouched. |
| `ALCATRAZ_GIT_TOKEN_GITHUB` | (none) | GitHub token, handed to git by a credential helper from the environment (never written to disk). Also `GH_TOKEN`. |
| `ALCATRAZ_GIT_TOKEN_GITLAB` | (none) | GitLab token, same mechanism. Also `GITLAB_TOKEN`. Its presence allows `ALCATRAZ_GITLAB_HOST` in Lighthouse. |
| `ALCATRAZ_GITLAB_HOST` | `gitlab.com` | GitLab host for the token above. |
| `ALCATRAZ_SEARCH_PROVIDER` | auto | websearch, host side: `ddg` (keyless), `brave` or `searxng`. |
| `BRAVE_SEARCH_API_KEY` | (none) | websearch, host side: selects and authenticates the Brave provider. |
| `ALCATRAZ_SEARXNG_URL` | (none) | websearch, host side: base URL of a SearXNG instance returning JSON. |

The `ALCATRAZ_MOD_*` block is the single source of truth for module state, shared by the
CLI and the TUI Modules screen. A value set in the environment overrides the
`.env` line. An existing install with no module block gets the defaults injected once, with
a notice, so nobody loses a feature silently.

**Example `.env`:**

```bash
OPENAI_API_KEY=sk-...
ANTHROPIC_API_KEY=sk-ant-...
AI_CONTEXT_PATH=/mnt/c/Users/youruser/OneDrive/Documents/AIContext
PROJECT_PATHS=/home/youruser/projects/api,/home/youruser/projects/shared-lib
```
