package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alcatraz/alcatraz/cli/internal/checkpoint"
	"github.com/alcatraz/alcatraz/cli/internal/config"
	"github.com/alcatraz/alcatraz/cli/internal/docker"
	"github.com/alcatraz/alcatraz/cli/internal/guard"
	"github.com/alcatraz/alcatraz/cli/internal/modules"
	"github.com/alcatraz/alcatraz/cli/internal/runtime"
	"github.com/alcatraz/alcatraz/cli/internal/sessions"
	"github.com/alcatraz/alcatraz/cli/internal/version"
	"github.com/alcatraz/alcatraz/cli/internal/workspace"
	"github.com/alcatraz/alcatraz/cli/pkg/tui"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

var (
	projectRoot string
	compose     *docker.Compose
	wsMgr       *workspace.Manager
	state       *config.State
)

// setupGlobals resolves the project and prepares host state. It runs from
// main(), not init(), so `go test` doesn't need docker compose and never
// touches ~/.alcatraz or the checkout's .env.
func setupGlobals() {
	// Compose resolves ${ALCATRAZ_VERSION:-latest}: a release binary uses the
	// images of its own version, a source build uses the local ones.
	if version.IsRelease() && os.Getenv("ALCATRAZ_VERSION") == "" {
		os.Setenv("ALCATRAZ_VERSION", version.Version)
	}
	var err error
	projectRoot, err = runtimeRoot(tui.ResolveProjectRoot(), os.Args[1:], version.IsRelease(), func() (string, error) {
		return runtime.Ensure(runtime.DefaultHome(), version.Version, runtime.BaseURL(version.Version))
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	compose, err = docker.NewCompose(projectRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	wsMgr = workspace.NewManager(projectRoot)
	state = config.NewState(projectRoot)
	// Create ~/.alcatraz (owned by the user) so the backend's read-only
	// bind-mount source exists before `docker compose up`, avoiding a
	// root-owned directory the CLI later can't write guard rules into.
	_ = guard.EnsureDir()

	// Migration: installs predating modules get the default block injected
	// once, with a notice so nobody loses a feature silently.
	if injected, _ := modules.EnsureBlock(projectRoot); injected {
		fmt.Fprintln(os.Stderr, "ℹ  Module toggles added to .env. Mega Brain, spawn and websearch are")
		fmt.Fprintln(os.Stderr, "   opt-in — enable with ALCATRAZ_MOD_<NAME>=on (or the TUI Modules screen).")
	}
	warnRemovedModules(os.Stderr, projectRoot)
	// Single resolution point: compute module state once and push it into the
	// process environment so any `docker compose up`/`exec` child (and thus the
	// container) sees the exact values the CLI resolved.
	modules.Export(projectRoot)
}

// warnRemovedModules prints one line per removed module still named in .env
// or the environment. It never fails: an upgrade must not break on old config.
func warnRemovedModules(w io.Writer, root string) {
	for _, key := range modules.LeftoverRemoved(root) {
		fmt.Fprintln(w, modules.RemovedMessage(key))
	}
}

// gateModule enforces module state at the CLI level: an OFF module's command is
// hidden from --help and, if invoked directly, prints the friendly off-notice
// instead of running. Core/always-on features never pass through here.
func gateModule(cmd *cobra.Command, key string) *cobra.Command {
	if modules.Enabled(projectRoot, key) {
		return cmd
	}
	cmd.Hidden = true
	cmd.RunE = func(*cobra.Command, []string) error {
		fmt.Println(modules.OffMessage(key))
		return nil
	}
	return cmd
}

// gateModuleAny is gateModule for a command shared by several modules — the
// bridge watcher serves both spawn and websearch, so it stays available while
// either one is on, and names the ones that are off when invoked with none.
func gateModuleAny(cmd *cobra.Command, keys ...string) *cobra.Command {
	for _, key := range keys {
		if modules.Enabled(projectRoot, key) {
			return cmd
		}
	}
	cmd.Hidden = true
	cmd.RunE = func(*cobra.Command, []string) error {
		fmt.Printf("all of %s are off — enable one to use this (e.g. alcatraz modules %s on)\n",
			strings.Join(keys, ", "), keys[0])
		return nil
	}
	return cmd
}

// newRootCmd builds the command tree (the globals must already be set up).
func newRootCmd() *cobra.Command {
	var rootCmd = &cobra.Command{
		SilenceErrors: true,
		Use:           "alcatraz-cli",
		Short:         "Alcatraz - Isolated Sandbox for AI Tools",
		Long: `Alcatraz CLI - Interactive TUI and command-line interface
for managing the Alcatraz isolated sandbox for AI tools.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// No args → launch TUI
			return runTUI()
		},
	}

	rootCmd.AddCommand(
		buildCmd(),
		runCmd(),
		saveCmd(),
		listCmd(),
		removeCmd(),
		execCmd(),
		shellCmd(),
		gateModule(spawnCmd(), "spawn"),
		gateModuleAny(spawnWatchCmd(), "spawn", "websearch"),
		stopCmd(),
		cleanCmd(),
		statusCmd(),
		gateModule(statsCmd(), "stats"),
		gateModule(sessionsCmd(), "sessions"),
		gateModule(checkpointCmd(), "checkpoints"),
		gateModule(checkpointsCmd(), "checkpoints"),
		gateModule(rollbackCmd(), "checkpoints"),
		resourcesCmd(),
		logsCmd(),
		guardCmd(),
		testGuardCmd(),
		testSecurityCmd(),
		modulesCmd(),
		tuiCmd(),
		versionCmd(),
	)
	return rootCmd
}

func main() {
	setupGlobals()
	rootCmd := newRootCmd()
	if err := rootCmd.Execute(); err != nil {
		var ec exitCode
		if errors.As(err, &ec) {
			os.Exit(int(ec)) // the command already said what went wrong
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// modulesCmd lists module state and toggles it from the command line. The TUI
// Modules screen is the graphical equivalent; both edit the same .env block.
func modulesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "modules [NAME on|off]",
		Short: "List optional modules and turn them on/off (edits .env)",
		Long: `Show every optional module and whether it is on.

The core — sandbox, Lighthouse and Guard — is always on and is not listed here.
Safety-net modules (checkpoints, sessions, stats) default on; the rest are
opt-in. Toggle one with:  alcatraz modules spawn on

Changes are written to the .env module block. Runtime modules (megabrain,
spawn, websearch) take effect on the next 'alcatraz run'.`,
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				key := args[0]
				if modules.IsRemoved(key) {
					return errors.New(modules.RemovedMessage(key))
				}
				if _, ok := modules.Get(key); !ok {
					return fmt.Errorf("unknown module %q", key)
				}
				on, valid := map[string]bool{"on": true, "off": false}[strings.ToLower(args[1])]
				if !valid {
					return fmt.Errorf("state must be 'on' or 'off', got %q", args[1])
				}
				if err := modules.SetInEnv(projectRoot, key, on); err != nil {
					return err
				}
				fmt.Printf("✓ %s is now %s (applies on next 'alcatraz run')\n", key, args[1])
				return nil
			}
			state := modules.Resolve(projectRoot)
			fmt.Println("Optional modules (core is always on):")
			fmt.Println()
			lastLayer := modules.Layer("")
			for _, m := range modules.All {
				if m.Layer != lastLayer {
					if m.Layer == modules.LayerSafety {
						fmt.Println("  Safety net (on by default):")
					} else {
						fmt.Println("\n  Opt-in (off by default):")
					}
					lastLayer = m.Layer
				}
				mark := "○ off"
				if state[m.Key] {
					mark = "● on "
				}
				fmt.Printf("    %s  %-12s %s\n", mark, m.Key, m.Desc)
			}
			fmt.Println("\n  Toggle:  alcatraz modules <name> on|off")
			return nil
		},
	}
	return cmd
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the CLI version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("alcatraz", version.Version)
		},
	}
}

func tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Launch the interactive TUI",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI()
		},
	}
}

func buildCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "build",
		Short: "Build the Docker image",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := compose.Build()
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
}

func runCmd() *cobra.Command {
	var rebuild bool
	cmd := &cobra.Command{
		Use:   "run [PATH|ALIAS]",
		Short: "Start the sandbox with a project mounted",
		RunE: func(cmd *cobra.Command, args []string) error {
			path := ""
			if len(args) > 0 {
				path = workspace.NormalizePath(args[0])
			}

			// Resolve
			if path == "" {
				envPath := config.LoadEnvWorkspace(projectRoot)
				if envPath != "" {
					path = envPath
				} else {
					path = state.GetWorkspace()
				}
			} else {
				if resolved, ok := wsMgr.Resolve(path); ok {
					path = resolved
				}
			}

			if path == "" {
				path = filepath.Join(projectRoot, "project")
			}

			if _, err := os.Stat(path); err != nil {
				// A name the user typed that is neither an alias nor a folder
				// is most likely a typo: creating it would mount an empty
				// directory and save it as an alias.
				if len(args) > 0 {
					return fmt.Errorf("%q is not a saved alias or an existing directory", args[0])
				}
				os.MkdirAll(path, 0755)
			}

			absPath, _ := filepath.Abs(path)
			prevWorkspace := state.GetWorkspace()
			state.SetWorkspace(absPath)
			docker.EnsureContextDir(projectRoot)
			checkpoint.Auto(projectRoot, "auto: session start")

			extraPaths := config.LoadProjectPaths(projectRoot)
			if err := compose.GenerateOverride(absPath, extraPaths); err != nil {
				return err
			}

			if len(args) > 0 {
				name := filepath.Base(absPath)
				if ws, _ := wsMgr.Load(); ws[name] == "" {
					_ = wsMgr.Save(name, absPath)
				}
			}

			if compose.IsRunning("alcatraz") && !rebuild {
				if prevWorkspace == absPath {
					// Nothing to restart, but still re-link: this is the path a
					// user hits after adding a skill to the host.
					link := compose.CodexSkillsInit()
					link.Stdout = os.Stdout
					_ = link.Run()
					fmt.Println("✓ Alcatraz is already running with this project")
					fmt.Printf("  Project: %s -> /workspace\n", absPath)
					return nil
				}
				fmt.Println("Stopping current container to remount...")
				compose.Down(false).Run()
			}

			dcCmd := compose.UpForRun(version.Version, rebuild, os.Stdout)
			dcCmd.Stdout = os.Stdout
			dcCmd.Stderr = os.Stderr
			if err := dcCmd.Run(); err != nil {
				return err
			}

			// `up` leaves an unchanged container running, so a rebuild alone
			// would keep whatever skill set existed at the last boot.
			link := compose.CodexSkillsInit()
			link.Stdout = os.Stdout
			_ = link.Run()

			fmt.Println("✓ Alcatraz is running")
			fmt.Printf("  Project: %s -> /workspace\n", absPath)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&rebuild, "rebuild", "b", false, "Force image rebuild")
	return cmd
}

func saveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "save <name> [path]",
		Short: "Save a favorite workspace",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			path := ""
			if len(args) > 1 {
				path = workspace.NormalizePath(args[1])
			} else {
				path = state.GetWorkspace()
			}

			absPath, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			if _, err := os.Stat(absPath); err != nil {
				return fmt.Errorf("directory does not exist: %s", absPath)
			}

			if err := wsMgr.Save(name, absPath); err != nil {
				return err
			}
			fmt.Printf("✓ Workspace '%s' saved -> %s\n", name, absPath)
			return nil
		},
	}
}

func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all workspaces (favorites + PROJECT_PATHS)",
		RunE: func(cmd *cobra.Command, args []string) error {
			workspaces, err := wsMgr.Load()
			if err != nil {
				return err
			}
			detected := config.LoadProjectPaths(projectRoot)

			if len(workspaces) == 0 && len(detected) == 0 {
				fmt.Println("No workspaces found.")
				fmt.Println("  Save a favorite:  alcatraz save <name> [path]")
				fmt.Println("  Or set PROJECT_PATHS in .env")
				return nil
			}

			if len(workspaces) > 0 {
				fmt.Println("⭐ Favorite workspaces:")
				fmt.Println("")
				for name, path := range workspaces {
					icon := "✓"
					if _, err := os.Stat(path); err != nil {
						icon = "⚠"
					}
					fmt.Printf("  %s %-18s %s\n", icon, name, path)
				}
			}

			if len(detected) > 0 {
				if len(workspaces) > 0 {
					fmt.Println("")
				}
				fmt.Println("🔍 Detected from PROJECT_PATHS:")
				fmt.Println("")
				for _, path := range detected {
					name := filepath.Base(path)
					icon := "✓"
					if _, err := os.Stat(path); err != nil {
						icon = "⚠"
					}
					fmt.Printf("  %s %-18s %s  [auto]\n", icon, name, path)
				}
			}
			return nil
		},
	}
}

func removeCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Remove a favorite workspace",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := wsMgr.Remove(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ Workspace '%s' removed.\n", args[0])
			return nil
		},
	}
}

func execCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "exec 'command'",
		Short:        "Run a command inside the container",
		Args:         cobra.MinimumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			command := strings.Join(args, " ")
			checkpoint.Auto(projectRoot, "auto: before exec")
			envArgs := config.CollectAPIEnvArgs()
			c := compose.Exec("alcatraz", command, envArgs...)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			limit := execTimeout()
			fmt.Printf("[INFO] Running: %s\n[INFO] Timeout: %ds\n", command, int(limit.Seconds()))
			if code := runBounded(c, limit, os.Stdout, os.Stderr); code != 0 {
				return exitCode(code)
			}
			return nil
		},
	}
}

// startWithWorkspace regenerates the compose override so absPath is mounted at
// /workspace/projects/<name> and (re)starts the containers. A running container
// cannot gain a new bind mount, so mounting a project always requires a restart.
func startWithWorkspace(absPath string) error {
	docker.EnsureContextDir(projectRoot)
	extraPaths := config.LoadProjectPaths(projectRoot)
	if err := compose.GenerateOverride(absPath, extraPaths); err != nil {
		return err
	}
	if compose.IsRunning("alcatraz") {
		// Snapshot every project before the container dies so in-progress work
		// in any open shell survives (resume with `mega-brain resume`).
		compose.PauseAll().Run()
		compose.Down(false).Run()
	}
	dcCmd := compose.UpForRun(version.Version, false, os.Stdout)
	return dcCmd.Run()
}

func shellCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "shell [PATH|ALIAS]",
		Short: "Open an interactive shell (starts container if needed)",
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			return openShell(arg)
		},
	}
}

// openShell starts the sandbox if needed and replaces this process with an
// interactive shell in it. arg is an optional PATH or workspace alias.
func openShell(arg string) error {
	path := ""
	if arg != "" {
		path = workspace.NormalizePath(arg)
		if resolved, ok := wsMgr.Resolve(path); ok {
			path = resolved
		}
	}

	// Resolve the target workspace: an explicit arg, else the saved one.
	absPath := ""
	if path != "" {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("directory does not exist: %s", path)
		}
		absPath, _ = filepath.Abs(path)
		state.SetWorkspace(absPath)
	} else {
		absPath = state.GetWorkspace()
	}

	workdir := "/workspace"
	if absPath != "" {
		workdir = "/workspace/projects/" + filepath.Base(absPath)
	}

	checkpoint.Auto(projectRoot, "auto: session start")

	// (Re)start only when necessary: the container is down, or the target
	// project isn't mounted in the running one (e.g. the workspace was
	// switched via the TUI without a restart). Otherwise reuse the running
	// container so other active shell sessions survive.
	if running := compose.IsRunning("alcatraz"); !running || !compose.ProjectMounted(absPath) {
		if running {
			fmt.Printf("⚠  Restarting to mount %s — other active shell sessions will close.\n", filepath.Base(absPath))
		}
		if err := startWithWorkspace(absPath); err != nil {
			return err
		}
		if absPath != "" {
			fmt.Printf("✓ Alcatraz running with %s\n\n", absPath)
		}
	}

	envArgs := config.CollectAPIEnvArgs()
	c := compose.ExecInteractive("alcatraz", workdir, envArgs...)

	return execReplace(c)
}

// openShellRunning opens an interactive shell in the sandbox that first runs
// command (e.g. a session-resume command) and then stays open.
func openShellRunning(command string) error {
	absPath := state.GetWorkspace()
	workdir := "/workspace"
	if absPath != "" {
		workdir = "/workspace/projects/" + filepath.Base(absPath)
	}
	if running := compose.IsRunning("alcatraz"); !running || !compose.ProjectMounted(absPath) {
		if err := startWithWorkspace(absPath); err != nil {
			return err
		}
	}
	envArgs := config.CollectAPIEnvArgs()
	return execReplace(compose.ExecInteractiveRun("alcatraz", workdir, command, envArgs...))
}

// runTUI runs the interactive TUI and then, if it asked for one, opens a shell.
func runTUI() error {
	app, err := tui.NewApp(projectRoot, false, nil)
	if err != nil {
		return err
	}
	final, err := tea.NewProgram(app, tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	a, ok := final.(*tui.App)
	if !ok {
		return nil
	}
	return runPostAction(a.Post)
}

func runPostAction(p tui.PostAction) error {
	switch p.Kind {
	case "shell":
		restoreTerminal()
		fmt.Println("\nOpening shell...")
		return openShell("")
	case "shell-run":
		restoreTerminal()
		fmt.Println("\nOpening shell and running:", p.Command)
		return openShellRunning(p.Command)
	}
	return nil
}

func stopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop all containers",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := compose.Down(false)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return err
			}
			fmt.Println("✓ Containers stopped")
			return nil
		},
	}
}

func cleanCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clean",
		Short: "Stop and remove everything including volumes",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := compose.Down(true)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return err
			}
			fmt.Println("✓ Cleanup complete")
			return nil
		},
	}
}

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show container status",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := compose.Ps()
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			_ = c.Run()

			ws := state.GetWorkspace()
			fmt.Printf("\nWorkspace: %s\n", ws)
			fmt.Printf("Mount:     %s -> /workspace\n", ws)
			if compose.IsRunning("alcatraz") {
				for _, m := range compose.MountedProjects() {
					fmt.Printf("Mounted:   %s -> %s\n", m.Source, m.Dest)
				}
			}
			return nil
		},
	}
}

func statsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Token usage/cost report metered by the Guard (per day/model)",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := compose.Stats()
			if err != nil {
				return err
			}
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
}

func sessionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "sessions",
		Short:        "List resumable AI sessions per model (claude --continue etc.)",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !compose.IsRunning("alcatraz") {
				fmt.Println("[WARN] Container is not running, starting...")
				if err := startWithWorkspace(state.GetWorkspace()); err != nil {
					return err
				}
			}
			items, err := sessions.Fetch(compose)
			if err != nil {
				return err
			}
			sessions.Render(os.Stdout, items, time.Local)
			return nil
		},
	}
}

func checkpointCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "checkpoint [message]",
		Short:        "Snapshot the workspace to a host-only shadow repo (auto on run/exec)",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			msg := ""
			if len(args) > 0 {
				msg = args[0]
			}
			return checkpoint.WriteCreate(os.Stdout, checkpoint.ForProject(projectRoot), msg)
		},
	}
}

func checkpointsCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "checkpoints",
		Short:        "List workspace checkpoints (1 = most recent)",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return checkpoint.WriteList(os.Stdout, checkpoint.ForProject(projectRoot))
		},
	}
}

func rollbackCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "rollback [N|HASH]",
		Short:        "Restore workspace files to a checkpoint (default: latest)",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			sel := ""
			if len(args) > 0 {
				sel = args[0]
			}
			return checkpoint.WriteRollback(os.Stdout, checkpoint.ForProject(projectRoot), sel)
		},
	}
}

func resourcesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resources",
		Short: "Show live resource usage",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := compose.Ps()
			out, _ := c.Output()
			lines := strings.Split(string(out), "\n")
			var id string
			for _, line := range lines {
				if strings.Contains(line, "alcatraz") && !strings.Contains(line, "backend") && !strings.Contains(line, "proxy") {
					fields := strings.Fields(line)
					if len(fields) > 0 {
						id = fields[0]
						break
					}
				}
			}
			if id == "" {
				fmt.Println("Container not running")
				return nil
			}
			stats := exec.Command("docker", "stats", "--no-stream", id)
			stats.Stdout = os.Stdout
			stats.Stderr = os.Stderr
			return stats.Run()
		},
	}
}

func logsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logs [SERVICE]",
		Short: "Tail logs (default: alcatraz)",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc := "alcatraz"
			if len(args) > 0 {
				switch args[0] {
				case "guard", "backend", "audit":
					svc = "guard"
				case "squid", "proxy":
					svc = "lighthouse"
				default:
					svc = args[0]
				}
			}
			c := compose.Logs(svc, true, 200)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			fmt.Printf("Tailing logs for '%s' (Ctrl+C to exit)...\n\n", svc)
			return c.Run()
		},
	}
}

func testGuardCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test-guard",
		Short: "Run Guard tests",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := exec.Command("bash", filepath.Join(projectRoot, "test-guard.sh"))
			c.Dir = projectRoot
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
}

func testSecurityCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test-security",
		Short: "Run security isolation tests",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := exec.Command("bash", filepath.Join(projectRoot, "test-security.sh"))
			c.Dir = projectRoot
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
}

// runtimeRoot is the project root to use. A release binary that is not run
// from a source checkout has no compose file around it: it unpacks (once) the
// runtime archive of its own version and uses that. Commands that need no
// project (version, help) never trigger the download.
func runtimeRoot(found string, args []string, release bool, ensure func() (string, error)) (string, error) {
	if _, err := os.Stat(filepath.Join(found, "docker-compose.go.yml")); err == nil || !release {
		return found, nil
	}
	if len(args) > 0 {
		switch args[0] {
		case "version", "help", "-h", "--help", "completion":
			return found, nil
		}
	}
	return ensure()
}

// inheritEnv is the environment a replaced process must get. exec.Command
// leaves Env nil, and syscall.Exec turns a nil environment into an EMPTY one:
// with API keys passed by name, docker would find no value for them.
func inheritEnv(c *exec.Cmd) []string {
	if c.Env != nil {
		return c.Env
	}
	return os.Environ()
}
