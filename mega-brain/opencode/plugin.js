// Alcatraz - opencode plugin: inject the session-start context.
//
// The context is the alcatraz-instructions block (always: mock list, decision
// rule, model routing when on) plus the Mega Brain project context (only when
// ALCATRAZ_MOD_MEGABRAIN is on and this is not a disposable spawn) — the same
// pair the Claude/Codex/Gemini SessionStart hooks deliver.
//
// opencode's plugin API has no stable "prepend system prompt" hook yet, so we
// defensively register the known/experimental options. Hook keys the installed
// version doesn't know are simply ignored. The reliable fallback is AGENTS.md
// (mounted globally), which tells the model to run `mega-brain context-md`.

const MB_OFF = /^(off|0|false|no|disabled)$/i

export const MegaBrain = async ({ $ }) => {
  async function run(cmd) {
    try {
      const res = await cmd.quiet()
      const out = res && (res.stdout ?? res)
      return typeof out === "string" ? out : (out?.toString?.() ?? "")
    } catch {
      return ""
    }
  }

  async function context() {
    const parts = [await run($`alcatraz-helper instructions --for opencode`)]
    const mbOn = !MB_OFF.test(process.env.ALCATRAZ_MOD_MEGABRAIN ?? "on") && !process.env.ALCATRAZ_SPAWN
    if (mbOn) parts.push(await run($`mega-brain context-md --for opencode`))
    return parts.map((p) => p.trim()).filter(Boolean).join("\n\n")
  }

  return {
    "session.start": async (_input, output) => {
      const ctx = await context()
      if (!ctx) return
      if (output && Array.isArray(output.parts)) output.parts.push({ type: "text", text: ctx })
    },

    "experimental.chat.system.transform": async (_input, output) => {
      const ctx = await context()
      if (!ctx) return
      if (output && Array.isArray(output.system)) output.system.push(ctx)
    },

    "experimental.session.compacting": async (_input, output) => {
      const ctx = await context()
      if (!ctx) return
      if (output && Array.isArray(output.context)) output.context.push(ctx)
    },
  }
}
