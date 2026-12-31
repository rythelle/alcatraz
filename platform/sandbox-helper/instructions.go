package main

// instructions — the single alcatraz-instructions block.
//
// Three features need to tell the AI something at session start (the Mega Brain
// memory rule, the mock list, the decision-rationale rule).
// Instead of three snippets scattered across hooks and instruction files, the
// SessionStart adapters call this once and pass the result to whichever CLI is
// starting. One place to edit, one test, one predictable token cost.

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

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
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Print(instructionsBlock(*tool, resolveCwd(*cwd)))
	return nil
}

func instructionsBlock(tool, cwd string) string {
	var parts []string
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
