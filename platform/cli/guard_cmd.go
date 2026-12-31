package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alcatraz/alcatraz/cli/internal/config"
	"github.com/alcatraz/alcatraz/cli/internal/guard"
	"github.com/spf13/cobra"
)

func guardCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "guard",
		Short: "Manage the Guard redaction rules",
		Long: `Manage ~/.alcatraz/guard-rules.yml — custom redactions, allowlist,
inline code markers and strict mode. The file is mounted read-only into the
backend and hot-reloaded on save.`,
	}
	cmd.AddCommand(
		guardAddCmd(),
		guardListCmd(),
		guardModeCmd(),
		guardTestCmd(),
		guardStatusCmd(),
		guardAuditCmd(),
		guardAllowCmd(),
		guardMocksCmd(),
	)
	return cmd
}

func guardModeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mode [balanced|strict]",
		Short: "Show or set the redaction mode",
		Long: `Show the current mode, or set it to balanced or strict.

  balanced  built-in patterns with checksum validation (default)
  strict    also redacts context-free look-alikes — bare SSNs, Mercosul
            plates, hyphenated CEPs — at the cost of more false positives.

With no argument, prints the current mode. The backend hot-reloads a change
within ~1s.`,
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: []string{"balanced", "strict"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				f, err := guard.Load()
				if err != nil {
					return err
				}
				mode := f.Mode
				if mode == "" {
					mode = "balanced"
				}
				fmt.Printf("Mode: %s\n", mode)
				return nil
			}
			mode := strings.ToLower(args[0])
			if err := guard.SetMode(mode); err != nil {
				return err
			}
			fmt.Printf("✓ Mode set to %q. The backend will hot-reload it within ~1s.\n", mode)
			return nil
		},
	}
}

func guardAddCmd() *cobra.Command {
	var r guard.Rule
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a custom redaction rule",
		Example: `  alcatraz guard add --name formula --literal "k = 1.4423" --replace "[FORMULA]"
  alcatraz guard add --name acme --regex 'AcmeAlgo(V[0-9]+)?'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if created, err := guard.EnsureTemplate(); err != nil {
				return err
			} else if created {
				fmt.Printf("✓ Created %s\n", guard.Path())
			}
			if err := guard.AddRule(r); err != nil {
				return err
			}
			fmt.Printf("✓ Rule %q added. The backend will hot-reload it within ~1s.\n", r.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&r.Name, "name", "", "rule name (shown in audit log)")
	cmd.Flags().StringVar(&r.Literal, "literal", "", "exact substring to redact")
	cmd.Flags().StringVar(&r.Regex, "regex", "", "Go RE2 pattern to redact")
	cmd.Flags().StringVar(&r.Replace, "replace", "", "replacement text (default [REDACTED_BY_ALCATRAZ_CUSTOM])")
	return cmd
}

func guardListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List custom rules (values masked)",
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := guard.Load()
			if err != nil {
				return err
			}
			if len(f.Redact) == 0 && len(f.Allow) == 0 {
				fmt.Println("No custom rules yet.")
				fmt.Println("  Add one:  alcatraz guard add --name <n> --literal <value>")
				return nil
			}
			mode := f.Mode
			if mode == "" {
				mode = "balanced"
			}
			fmt.Printf("Rules file: %s\n", guard.Path())
			fmt.Printf("Mode: %s   Markers: %v\n\n", mode, f.Markers.Enabled)

			if len(f.Redact) > 0 {
				fmt.Println("🛡  Custom redactions:")
				for _, r := range f.Redact {
					kind, val := "literal", r.Literal
					if r.Regex != "" {
						kind, val = "regex", r.Regex
					}
					repl := r.Replace
					if repl == "" {
						repl = "[REDACTED_BY_ALCATRAZ_CUSTOM]"
					}
					fmt.Printf("  • %-20s %s=%s → %s\n", r.Name, kind, guard.Mask(val), repl)
				}
			}
			if len(f.Allow) > 0 {
				fmt.Printf("\n✅ Allowlist (%d entries, never redacted):\n", len(f.Allow))
				for _, a := range f.Allow {
					fmt.Printf("  • %s\n", guard.Mask(a))
				}
			}
			return nil
		},
	}
}

func guardTestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test <text>",
		Short: "Run text through the live Guard engine and show the result",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !compose.IsRunning("guard") {
				return fmt.Errorf("backend is not running — start Alcatraz first (alcatraz run)")
			}
			text := strings.Join(args, " ")
			c := compose.ExecRaw("guard", "/alcatraz", "-check")
			c.Stdin = strings.NewReader(text)
			var out bytes.Buffer
			c.Stdout = &out
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return err
			}
			result := out.String()
			fmt.Println("Input:")
			fmt.Printf("  %s\n\n", text)
			fmt.Println("Sanitized:")
			fmt.Printf("  %s\n", result)
			if result == text {
				fmt.Println("\n(no redactions — nothing matched)")
			}
			return nil
		},
	}
}

func guardStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show rule count, mode, and backend reload state",
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := guard.Load()
			if err != nil {
				fmt.Printf("⚠  Rules file problem: %v\n", err)
			} else {
				mode := f.Mode
				if mode == "" {
					mode = "balanced"
				}
				fmt.Printf("Rules file:   %s\n", guard.Path())
				fmt.Printf("Custom rules: %d\n", len(f.Redact))
				fmt.Printf("Allowlist:    %d\n", len(f.Allow))
				fmt.Printf("Markers:      %v\n", f.Markers.Enabled)
				fmt.Printf("Mode:         %s\n", mode)
			}

			fmt.Println()
			if !compose.IsRunning("guard") {
				fmt.Println("Backend:      not running")
				return nil
			}
			fmt.Println("Backend:      running")

			// Surface the most recent reload / error line from backend logs.
			logs := compose.Logs("guard", false, 500)
			outBytes, _ := logs.Output()
			var lastReload, lastError string
			sc := bufio.NewScanner(bytes.NewReader(outBytes))
			for sc.Scan() {
				line := sc.Text()
				switch {
				case strings.Contains(line, "rules_reload_failed"), strings.Contains(line, "initial load failed"):
					lastError = line
				case strings.Contains(line, "rules_reloaded"), strings.Contains(line, "guard rules loaded"):
					lastReload = line
				}
			}
			if lastReload != "" {
				fmt.Printf("Last reload:  %s\n", condense(lastReload))
			}
			if lastError != "" {
				fmt.Printf("⚠  Last error: %s\n", condense(lastError))
			}
			return nil
		},
	}
}

func guardAuditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "audit",
		Short: "Summarize the Guard audit log (what was redacted)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !compose.IsRunning("guard") {
				return fmt.Errorf("backend is not running — start Alcatraz first (alcatraz run)")
			}
			c := compose.ExecRaw("guard", "cat", "/var/log/alcatraz/audit.log")
			var out bytes.Buffer
			c.Stdout = &out
			if err := c.Run(); err != nil {
				return fmt.Errorf("read audit log: %w", err)
			}
			fmt.Println(guard.SummarizeAudit(out.Bytes()))
			return nil
		},
	}
}

// condense trims a zerolog line to its message and key fields for display.
func condense(line string) string {
	line = strings.TrimSpace(line)
	if i := strings.Index(line, "| "); i >= 0 && i+2 < len(line) {
		line = line[i+2:]
	}
	if len(line) > 120 {
		line = line[:120] + "…"
	}
	return line
}

// currentProject is the project `guard allow` writes to: --project, else the
// active workspace, else the current directory.
func currentProject(flag string) (string, error) {
	p := flag
	if p == "" {
		// Not GetWorkspace: it never returns "" (it defaults to ./project),
		// which made the current-directory fallback below unreachable.
		p, _ = state.SavedWorkspace()
	}
	if p == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = wd
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", fmt.Errorf("project directory does not exist: %s", abs)
	}
	return abs, nil
}

func guardAllowCmd() *cobra.Command {
	var typ, project string
	var global bool
	cmd := &cobra.Command{
		Use:   "allow <value>",
		Short: "Let one exact mock value through the Guard",
		Long: `Allow one exact literal (never a regex) through the Guard.

By default it goes into the current project's .alcatraz/mocks.yml — commit
that file so teammates and every AI working on the project share it. The AI
is told the effective list at session start, so it uses these values in
mocks, fixtures and tests instead of inventing realistic ones the Guard would
redact. --global writes guard-rules.yml's allowlist instead.

Only add FICTITIOUS values: the value stops being protected everywhere.`,
		Example: `  alcatraz guard allow "529.982.247-25" --type cpf
  alcatraz guard allow "qa@acme.test" --type email --project ~/code/acme
  alcatraz guard allow "x@corp.com" --global`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			value := args[0]
			fmt.Println(guard.AllowWarning)
			fmt.Println()
			if global {
				added, err := guard.AddGlobalAllow(value)
				if err != nil {
					return err
				}
				if !added {
					fmt.Printf("Already allowed globally (%s).\n", guard.Path())
					return nil
				}
				fmt.Printf("✓ Added to the global allowlist (%s). The backend hot-reloads it within ~1s.\n", guard.Path())
				return nil
			}
			dir, err := currentProject(project)
			if err != nil {
				return err
			}
			added, err := guard.AddProjectMock(dir, typ, value)
			if err != nil {
				return err
			}
			// The value was typed on the host: approve it here, so the
			// Guard honors it (it ignores mocks.yml values without approval).
			approved, err := guard.ApproveMocks(value)
			if err != nil {
				return fmt.Errorf("approve %s: %w", guard.ApprovalsPath(), err)
			}
			path := guard.ProjectMocksPath(dir)
			if !added {
				if approved > 0 {
					fmt.Printf("Already listed in %s; now approved on this host.\n", path)
				} else {
					fmt.Printf("Already listed in %s.\n", path)
				}
				return nil
			}
			fmt.Printf("✓ Added to %s.\n", path)
			fmt.Println("  Project values count only when the Guard would redact that exact value on")
			fmt.Println("  its own (a complete card, CPF, CNPJ, e-mail, phone or key); anything else is")
			fmt.Println("  ignored and logged. Use --global for other values.")
			fmt.Println("  The Guard picks it up within a few seconds (the project must be mounted —")
			fmt.Println("  restart Alcatraz if it was added to PROJECT_PATHS after start). New AI")
			fmt.Println("  sessions see it in their mock list; commit the file to share it.")
			return nil
		},
	}
	cmd.Flags().StringVar(&typ, "type", "other", "kind of value: cpf, cnpj, card, email, phone, key, … (project file only)")
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the active workspace)")
	cmd.Flags().BoolVar(&global, "global", false, "write ~/.alcatraz/guard-rules.yml instead of the project's mocks.yml")
	return cmd
}

func guardMocksCmd() *cobra.Command {
	var approve bool
	cmd := &cobra.Command{
		Use:   "mocks",
		Short: "List the values the Guard always lets through, by origin",
		Long: `List the values the Guard always lets through, by origin.

A project's .alcatraz/mocks.yml lives in a repository the sandbox can write
to, so the Guard honors its values only after they are approved on this host
(~/.alcatraz/mock-approvals, never visible to the sandbox). Values added with
'guard allow' are approved at once; others (written by an agent, or pulled
from a teammate's commit) are shown as PENDING and stay redacted until you
run 'guard mocks --approve' and confirm each one.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			projects := append([]string{state.GetWorkspace()}, config.LoadProjectPaths(projectRoot)...)
			origins := guard.EffectiveMocks(projectRoot, projects)
			if approve {
				return approvePendingMocks(origins, os.Stdin)
			}
			pendingTotal := 0
			for _, o := range origins {
				fmt.Printf("%s  (%s)\n", o.Name, o.Path)
				if o.Err != nil {
					fmt.Printf("  ⚠  %v — its values are NOT allowed until fixed\n\n", o.Err)
					continue
				}
				if len(o.Values) == 0 {
					fmt.Println("  (none)")
				}
				for _, t := range guard.SortedTypes(o.Values) {
					vals := o.Values[t]
					if o.Name == "Global" {
						// The global allowlist may hold real values; mask
						// them like 'guard list' does.
						masked := make([]string, len(vals))
						for i, v := range vals {
							masked[i] = guard.Mask(v)
						}
						vals = masked
					}
					shown := make([]string, len(vals))
					for i, v := range vals {
						shown[i] = v
						if o.Pending[v] {
							shown[i] = v + " (PENDING)"
							pendingTotal++
						}
					}
					// Project mocks.yml files are sandbox-writable: no
					// escape sequences into the host terminal.
					fmt.Printf("  %-6s %s\n", t+":", stripControl(strings.Join(shown, ", "), false))
				}
				fmt.Println()
			}
			if pendingTotal > 0 {
				fmt.Printf("⚠  %d project value(s) are PENDING: the Guard keeps redacting them until you\n", pendingTotal)
				fmt.Println("   review and approve them with:  alcatraz guard mocks --approve")
				fmt.Println()
			}
			fmt.Println("Add one:  alcatraz guard allow \"<value>\" --type <type>   (exact literal, fictitious only)")
			return nil
		},
	}
	cmd.Flags().BoolVar(&approve, "approve", false, "review each pending project value and approve it on this host")
	return cmd
}

// approvePendingMocks asks about each pending project value, one at a time,
// and approves the ones answered "y". Anything else, EOF included, skips.
func approvePendingMocks(origins []guard.MockOrigin, in io.Reader) error {
	rd := bufio.NewReader(in)
	var yes []string
	asked := 0
	for _, o := range origins {
		for _, t := range guard.SortedTypes(o.Values) {
			for _, v := range o.Values[t] {
				if !o.Pending[v] {
					continue
				}
				if asked == 0 {
					fmt.Println(guard.AllowWarning)
					fmt.Println("   Approve only values you recognize as fictitious: an agent in the")
					fmt.Println("   sandbox can write this file, e.g. to copy a real key out of .env.")
					fmt.Println()
				}
				asked++
				fmt.Printf("%s  %s: %s\n  Approve? [y/N] ", o.Name, t, stripControl(v, false))
				line, _ := rd.ReadString('\n')
				if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" || a == "s" || a == "sim" {
					yes = append(yes, v)
				}
			}
		}
	}
	if asked == 0 {
		fmt.Println("Nothing pending: every project value is already approved.")
		return nil
	}
	n, err := guard.ApproveMocks(yes...)
	if err != nil {
		return err
	}
	fmt.Printf("\n✓ Approved %d of %d. The Guard picks it up within a few seconds.\n", n, asked)
	return nil
}
