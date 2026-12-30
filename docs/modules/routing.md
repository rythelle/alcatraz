*[English](routing.md) · [Português](../pt-BR/modules/routing.md)*

# Model routing: trivial tasks on a small model

> **Optional module (opt-in, off by default).** Enable it with
> `ALCATRAZ_MOD_ROUTING=on` in `.env`, or from the TUI **Modules** screen, then run
> `alcatraz run`.

Finding a file, renaming a symbol or editing three lines does not need the session's
big model. With routing on, every AI session starts with a short rule telling it to
hand those tasks to a small model, and the matching delegation target is installed
for each CLI.

## Two tiers

The single source is [`routing/tiers.md`](../../routing/tiers.md):

| Tier | Examples | Claude | Codex |
|---|---|---|---|
| `small` | find file/symbol, rename, edit ≤ ~10 lines, read/summarize one file, run tests | `quick` subagent on `ALCATRAZ_ROUTING_CLAUDE_SMALL` (default `haiku`) | `codex exec -m $ALCATRAZ_ROUTING_CODEX_SMALL "<task>"` |
| `main` | everything else | session model | session model |

If a `small` result fails or is incomplete, the main model does the task itself, without
delegating it again.

## What gets installed

| CLI | Delegation target | Instructions |
|---|---|---|
| Claude Code | `~/.claude/agents/quick.md` (`model:` from `.env`; tools Read, Grep, Glob, Edit, Bash), generated at boot from `routing/agents/quick.md` | routing part of the session-start block |
| Codex | none to install: Codex has no per-agent model setting, so the text tells it to run `codex exec -m <model>` | same block; omitted delegation line when no model is set |
| opencode | `~/.config/opencode/agent/quick.md`, only when `ALCATRAZ_ROUTING_OPENCODE_SMALL` is set (`provider/model`) | same block |
| Gemini | none | same block (keep small tasks short) |

Turning the module off removes the generated agent files at the next boot. A `quick.md`
you wrote yourself is never overwritten or removed: only files carrying the
`alcatraz-routing:` marker are touched.

## Settings

```env
ALCATRAZ_MOD_ROUTING=on
ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku
ALCATRAZ_ROUTING_CODEX_SMALL=gpt-6-luna            # unset = Codex does small tasks itself
ALCATRAZ_ROUTING_OPENCODE_SMALL=anthropic/claude-haiku-5-5
```

Model names change often, which is why they live in `.env` and not in the code.

## The session-start block

Routing is one part of the `alcatraz-instructions` block that `alcatraz-helper
instructions` assembles at every session start (Claude, Codex and Gemini through their
`SessionStart` hooks, opencode through its plugin):

| Part | Included when |
|---|---|
| Model routing | `ALCATRAZ_MOD_ROUTING=on` |
| Mega Brain reinforcement | `ALCATRAZ_MOD_MEGABRAIN=on` |
| Effective mock list (Guard allowlist) | always |
| Decision rationale rule | always |
