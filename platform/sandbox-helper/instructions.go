package main

// instructions — the single alcatraz-instructions block.
//
// Four features need to tell the AI something at session start (model routing,
// the Mega Brain memory rule, the mock list, the decision-rationale rule).
// Instead of four snippets scattered across hooks and instruction files, the
// SessionStart adapters call this once and pass the result to whichever CLI is
// starting. One place to edit, one test, one predictable token cost.

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

const defaultTiersPath = "/etc/alcatraz-routing/tiers.md"

// moduleOn reads a resolved ALCATRAZ_MOD_* toggle. The CLI/alcatraz.sh resolve
// every module once and pass the result down, so an unset variable means the
// module's default — off for every module this block cares about.
func moduleOn(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ALCATRAZ_MOD_" + strings.ToUpper(key)))) {
	case "on", "1", "true", "yes", "enabled":
		return true
	}
	return false
}

func cmdInstructions(args []string) error {
	fs := flag.NewFlagSet("instructions", flag.ContinueOnError)
	tool := fs.String("for", "claude", "CLI receiving the block: claude, codex, gemini or opencode")
	cwd := fs.String("cwd", "", "project directory (default: current directory)")
	tiers := fs.String("tiers", "", "routing tiers file (default $ALCATRAZ_ROUTING_TIERS or "+defaultTiersPath+")")
	if err := fs.Parse(args); err != nil {
		return err
	}
	path := *tiers
	if path == "" {
		path = os.Getenv("ALCATRAZ_ROUTING_TIERS")
	}
	if path == "" {
		path = defaultTiersPath
	}
	fmt.Print(instructionsBlock(*tool, resolveCwd(*cwd), path))
	return nil
}

func instructionsBlock(tool, cwd, tiersPath string) string {
	var parts []string
	if moduleOn("routing") {
		if p := routingPart(tool, tiersPath); p != "" {
			parts = append(parts, p)
		}
	}
	if moduleOn("megabrain") && os.Getenv("ALCATRAZ_SPAWN") == "" {
		parts = append(parts, megaBrainPart)
	}
	parts = append(parts, strings.TrimRight(mocksMarkdown(cwd), "\n"))
	parts = append(parts, rationalePart)

	return "<alcatraz-instructions>\n" + strings.Join(parts, "\n\n") + "\n</alcatraz-instructions>\n"
}

const megaBrainPart = `## Memory (Mega Brain)

Your persistent memory IS Mega Brain. The native memory directory is linked to
it, so anything you write there lands in the vault too. Prefer
` + "`mega-brain remember <pattern|decision|gotcha|note|preference> \"name\" \"content\"`" + ` —
typed and shared with the other models working on this project.`

const rationalePart = `## Decisions

When making or recommending a non-trivial decision, state why in one line,
and what was rejected (and why it lost).`

// routingPart renders routing/tiers.md for one CLI: the shared text above the
// first "<!-- for:… -->" marker, plus that CLI's own section. ${VAR}
// references are filled from the environment; a section naming a variable
// that is unset (e.g. no small Codex model configured) is replaced by a plain
// "do it yourself", since a half-filled command is worse than none.
func routingPart(tool, path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	common, sections := splitTiers(string(data))
	out := strings.TrimSpace(common)
	if sec, ok := sections[tool]; ok {
		missing := false
		filled := os.Expand(sec, func(name string) string {
			if !strings.HasPrefix(name, "ALCATRAZ_") {
				return "${" + name + "}"
			}
			v := os.Getenv(name)
			if v == "" {
				missing = true
			}
			return v
		})
		if missing {
			filled = "How: no small model is configured for this CLI — do `small` tasks yourself."
		}
		out += "\n\n" + strings.TrimSpace(filled)
	}
	return out
}

func splitTiers(doc string) (string, map[string]string) {
	sections := map[string]string{}
	const open = "<!-- for:"
	i := strings.Index(doc, open)
	if i < 0 {
		return doc, sections
	}
	common := doc[:i]
	rest := doc[i:]
	for strings.HasPrefix(rest, open) {
		end := strings.Index(rest, "-->")
		if end < 0 {
			break
		}
		name := strings.TrimSpace(rest[len(open):end])
		body := rest[end+3:]
		next := strings.Index(body, "<!--")
		if next < 0 {
			next = len(body)
		}
		if name != "" {
			sections[name] = body[:next]
		}
		rest = body[next:]
	}
	return common, sections
}
