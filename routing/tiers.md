## Model routing (Alcatraz)

Route each piece of work to the cheapest tier that can do it well:

| Tier | Use it for | Model |
|---|---|---|
| `small` | find a file or symbol, rename, edit ≤ ~10 lines, read or summarize one file, run tests and report the result | the small model below |
| `main` | everything else: design, debugging, multi-file changes, anything ambiguous | you (the session model) |

Rules:
- Delegate a `small` task with one self-contained instruction (paths, exact change, what to report back).
- If the `small` result fails or is incomplete, do it yourself — do not re-delegate it.
- When in doubt, it is `main`.

<!-- for:claude -->
How: use the Agent tool with `subagent_type: "quick"` (it runs on `${ALCATRAZ_ROUTING_CLAUDE_SMALL}`).
<!-- for:codex -->
How: run `codex exec -m ${ALCATRAZ_ROUTING_CODEX_SMALL} "<task>"` from the project directory and read its output.
<!-- for:opencode -->
How: delegate to the `quick` agent when it is configured; otherwise do the task yourself.
<!-- for:gemini -->
How: Gemini has no per-task model switch here — keep `small` tasks short and do them yourself.
<!-- end -->
