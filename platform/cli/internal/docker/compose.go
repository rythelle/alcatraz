package docker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/alcatraz/alcatraz/cli/internal/config"
)

// Compose wraps docker compose operations.
type Compose struct {
	ProjectRoot  string
	DC           string // "docker compose" or "docker-compose"
	ComposeFile  string
	OverrideFile string
}

// NewCompose auto-detects Docker Compose and returns a wrapper.
func NewCompose(projectRoot string) (*Compose, error) {
	// Try Docker Compose V2 first
	cmd := exec.Command("docker", "compose", "version")
	if err := cmd.Run(); err == nil {
		return &Compose{
			ProjectRoot:  projectRoot,
			DC:           "docker compose",
			ComposeFile:  filepath.Join(projectRoot, "docker-compose.go.yml"),
			OverrideFile: filepath.Join(projectRoot, "docker-compose.override.yml"),
		}, nil
	}

	// Fall back to V1
	if _, err := exec.LookPath("docker-compose"); err == nil {
		return &Compose{
			ProjectRoot:  projectRoot,
			DC:           "docker-compose",
			ComposeFile:  filepath.Join(projectRoot, "docker-compose.go.yml"),
			OverrideFile: filepath.Join(projectRoot, "docker-compose.override.yml"),
		}, nil
	}

	return nil, fmt.Errorf("docker compose not found")
}

// Flags returns the -f flags for docker compose.
func (c *Compose) Flags() []string {
	flags := []string{"-f", c.ComposeFile}
	if _, err := os.Stat(c.OverrideFile); err == nil {
		flags = append(flags, "-f", c.OverrideFile)
	}
	return flags
}

// Build builds the Docker image.
func (c *Compose) Build() *exec.Cmd {
	args := append(c.Flags(), "build", "--no-cache")
	return c.exec(args...)
}

// Up starts the containers.
func (c *Compose) Up(noBuild bool, build bool) *exec.Cmd {
	args := append(c.Flags(), "up", "-d")
	if noBuild {
		args = append(args, "--no-build")
	}
	if build {
		args = append(args, "--build")
	}
	return c.exec(args...)
}

// Down stops and removes containers.
func (c *Compose) Down(volumes bool) *exec.Cmd {
	args := append(c.Flags(), "down")
	if volumes {
		args = append(args, "-v")
	}
	return c.exec(args...)
}

// Ps lists containers.
func (c *Compose) Ps() *exec.Cmd {
	args := append(c.Flags(), "ps")
	return c.exec(args...)
}

// PsService lists a specific service.
func (c *Compose) PsService(service string) *exec.Cmd {
	args := append(c.Flags(), "ps", service)
	return c.exec(args...)
}

// Logs tails logs for a service. tail=0 means no limit; service="" means all services.
func (c *Compose) Logs(service string, follow bool, tail int) *exec.Cmd {
	args := append(c.Flags(), "logs")
	if follow {
		args = append(args, "-f")
	}
	if tail > 0 {
		args = append(args, fmt.Sprintf("--tail=%d", tail))
	}
	if service != "" {
		args = append(args, service)
	}
	return c.exec(args...)
}

// Exec runs a command in a container.
func (c *Compose) Exec(service string, cmd string, envArgs ...string) *exec.Cmd {
	args := append(c.Flags(), "exec", "-T")
	for _, e := range envArgs {
		args = append(args, "-e", e)
	}
	args = append(args, service, "bash", "-c", ". ~/.nvm/nvm.sh 2>/dev/null; "+cmd)
	return c.exec(args...)
}

// ExecRaw runs a command in a service without the interactive/bash wrapper,
// suitable for piping data to stdin (docker compose exec -T <service> <args…>).
func (c *Compose) ExecRaw(service string, cmdArgs ...string) *exec.Cmd {
	args := append(c.Flags(), "exec", "-T", service)
	args = append(args, cmdArgs...)
	return c.exec(args...)
}

// ExecInteractive opens an interactive shell, optionally starting in workdir.
// The -it flags are required so terminal programs (opencode, claude, etc.)
// get a real TTY and raw input mode; docker compose exec's auto-detection is
// unreliable when the Go exec.Command inherits stdin/stdout from a wrapper.
// stty sane is run first because the host TTY may be left in a state that
// breaks raw input mode for some TUIs (opencode ignores Enter otherwise).
func (c *Compose) ExecInteractive(service string, workdir string, envArgs ...string) *exec.Cmd {
	args := append(c.Flags(), "exec", "-it")
	if workdir != "" {
		args = append(args, "--workdir", workdir)
	}
	for _, e := range envArgs {
		args = append(args, "-e", e)
	}
	args = append(args, service, "bash", "-c", "stty sane 2>/dev/null || true; exec bash")
	return c.exec(args...)
}

// ExecInteractiveRun opens an interactive shell that first runs `runCmd`
// (e.g. `claude --continue` to resume a session) and then drops the user into a
// normal interactive bash, so they stay in the container after the command
// exits. Same TTY handling as ExecInteractive.
func (c *Compose) ExecInteractiveRun(service, workdir, runCmd string, envArgs ...string) *exec.Cmd {
	args := append(c.Flags(), "exec", "-it")
	if workdir != "" {
		args = append(args, "--workdir", workdir)
	}
	for _, e := range envArgs {
		args = append(args, "-e", e)
	}
	// Load nvm (needed by the AI CLIs), run the resume command, then exec bash.
	inner := "stty sane 2>/dev/null || true; . ~/.nvm/nvm.sh 2>/dev/null; " + runCmd + "; exec bash"
	args = append(args, service, "bash", "-c", inner)
	return c.exec(args...)
}

// IsRunning checks if a service is running.
// Handles both "running" (newer compose) and "Up" (older/alternate format).
func (c *Compose) IsRunning(service string) bool {
	cmd := c.PsService(service)
	out, _ := cmd.Output()
	s := strings.ToLower(string(out))
	return strings.Contains(s, "running") || strings.Contains(s, " up ")
}

// ProjectMounted reports whether the running alcatraz container has absPath
// itself bind-mounted at /workspace/projects/<name>. Used to skip a needless
// restart when switching to a project that is already mounted — with
// PROJECT_PATHS multi-mount, that's the common case. It compares the host
// source, not just the folder name: another project with the same name
// mounted there would otherwise send the user (and the AI) into the wrong
// repository.
func (c *Compose) ProjectMounted(absPath string) bool {
	if absPath == "" {
		return true
	}
	out, err := exec.Command("docker", "inspect", "-f",
		`{{range .Mounts}}{{.Destination}}{{"\t"}}{{.Source}}{{"\n"}}{{end}}`, "alcatraz").Output()
	if err != nil {
		return false
	}
	return mountedFrom(string(out), "/workspace/projects/"+filepath.Base(absPath), absPath)
}

// mountedFrom reports whether inspect output (destination TAB source per line)
// mounts want at dest.
func mountedFrom(inspect, dest, want string) bool {
	for _, line := range strings.Split(inspect, "\n") {
		d, src, ok := strings.Cut(line, "\t")
		if ok && d == dest {
			return samePath(src, want)
		}
	}
	return false
}

func samePath(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// PauseAll asks Mega Brain to snapshot every mounted project before the
// containers are brought down, so in-progress work in any open shell survives a
// restart (resume with `mega-brain resume`). Best-effort: callers ignore errors.
func (c *Compose) PauseAll() *exec.Cmd {
	return c.Exec("alcatraz", "mega-brain pause-all 'auto: container restart'")
}

// CodexSkillsInit re-links the host's Codex skills into ~/.codex/skills. The
// container-side init only runs at boot, and `up` leaves an unchanged container
// running — so a skill added on the host since the last boot would stay
// invisible until something forced a recreate. Best-effort: callers ignore
// errors (the script itself exits 0 when the host mount is absent).
func (c *Compose) CodexSkillsInit() *exec.Cmd {
	return c.ExecRaw("alcatraz", "codex-skills-init")
}

func (c *Compose) exec(args ...string) *exec.Cmd {
	parts := strings.Fields(c.DC)
	cmd := exec.Command(parts[0], append(parts[1:], args...)...)
	cmd.Dir = c.ProjectRoot
	return cmd
}

// GenerateOverride writes docker-compose.override.yml that mounts all projects
// under /workspace/projects/<name>. activePath is the current workspace;
// extraPaths come from PROJECT_PATHS. Removes the file when there are no paths.
func (c *Compose) GenerateOverride(activePath string, extraPaths []string) error {
	seen := map[string]string{} // mount name -> host path
	var volumes, guardVolumes, vaultVolumes []string

	// Mega Brain vault: only each mounted project's own folder (rw) and
	// _global (ro) reach the sandbox, over an empty read-only tmpfs. The
	// whole vault would let an agent in one repo read and rewrite every
	// other project's memory.
	vault, verr := EnsureContextDir(c.ProjectRoot)
	groupPrefix, groupDir, gerr := vaultGroup(c.ProjectRoot)
	if verr == nil && gerr != nil {
		return gerr
	}

	add := func(p string) error {
		if p == "" {
			return nil
		}
		p = filepath.Clean(p)
		name := filepath.Base(p)
		if prev, ok := seen[name]; ok {
			if samePath(prev, p) {
				return nil
			}
			// Both would mount at /workspace/projects/<name>; silently
			// keeping one hid the other (and its mocks.yml) without a word.
			return fmt.Errorf("two projects share the folder name %q: %s and %s — rename one or drop it from PROJECT_PATHS", name, prev, p)
		}
		seen[name] = p
		volumes = append(volumes, bindVolume(p, "/workspace/projects/"+name, false))
		// The Guard reads each project's committed .alcatraz/mocks.yml (the
		// mock-data allowlist). Read-only, and the whole project rather than
		// just .alcatraz: binding a directory that does not exist yet would
		// make Docker create it, root-owned, inside the user's repo.
		guardVolumes = append(guardVolumes, bindVolume(p, "/etc/alcatraz-projects/"+name, true))
		if verr == nil {
			sub, err := vaultSubdir(name, groupPrefix, groupDir)
			if err != nil {
				return err
			}
			src := filepath.Join(vault, sub)
			if err := os.MkdirAll(src, 0o755); err != nil {
				return fmt.Errorf("memory vault for %s: %w", name, err)
			}
			vaultVolumes = append(vaultVolumes, bindVolume(src, VaultMount+"/"+sub, false))
		}
		return nil
	}

	if err := add(activePath); err != nil {
		return err
	}
	for _, p := range extraPaths {
		if err := add(p); err != nil {
			return err
		}
	}

	if len(volumes) == 0 {
		os.Remove(c.OverrideFile)
		return nil
	}

	lines := []string{
		"# Auto-generated by alcatraz-cli - do not edit manually",
		"services:",
		"  alcatraz:",
		"    volumes:",
	}
	lines = append(lines, volumes...)
	if verr == nil {
		global := filepath.Join(vault, "_global")
		for _, d := range []string{"preferences", "Memory"} {
			if err := os.MkdirAll(filepath.Join(global, d), 0o755); err != nil {
				return fmt.Errorf("memory vault _global: %w", err)
			}
		}
		lines = append(lines, vaultVolumes...)
		lines = append(lines, bindVolume(global, VaultMount+"/_global", true))
	}
	lines = append(lines, "  guard:", "    volumes:")
	lines = append(lines, guardVolumes...)
	return os.WriteFile(c.OverrideFile, []byte(strings.Join(lines, "\n")+"\n"), 0644)
}

// bindVolume renders one bind mount in long syntax with JSON-quoted paths (JSON
// strings are valid YAML), so a path holding ':' or other YAML syntax can't
// break or extend the file.
func bindVolume(source, target string, readOnly bool) string {
	src, _ := json.Marshal(source)
	dst, _ := json.Marshal(target)
	return fmt.Sprintf("      - type: bind\n        source: %s\n        target: %s\n        read_only: %t", src, dst, readOnly)
}

// VaultMount is the Mega Brain vault inside the sandbox. The base compose puts
// an empty root-owned tmpfs there; the override binds each project's folder
// (and _global, read-only) on top of it.
const VaultMount = "/home/alcatraz_runner/.ai-context"

// envOrDotenv mirrors compose interpolation: the shell environment wins, then
// .env.
func envOrDotenv(projectRoot, key string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return config.LoadEnvValue(projectRoot, key)
}

// vaultGroup returns MEGABRAIN_GROUP_PREFIX / MEGABRAIN_GROUP_DIR when both are
// set (grouping is off otherwise, as in mega-brain.sh). The dir must be one
// plain folder name: it becomes a path inside the vault.
func vaultGroup(projectRoot string) (string, string, error) {
	prefix := envOrDotenv(projectRoot, "MEGABRAIN_GROUP_PREFIX")
	dir := envOrDotenv(projectRoot, "MEGABRAIN_GROUP_DIR")
	if prefix == "" || dir == "" {
		return "", "", nil
	}
	if dir != filepath.Base(dir) || dir == "." || dir == ".." || dir == "_global" {
		return "", "", fmt.Errorf("MEGABRAIN_GROUP_DIR must be a plain folder name, got %q", dir)
	}
	return prefix, dir, nil
}

// vaultSubdir is the project's folder inside the vault, the same path
// mega-brain.sh's get_context_path computes for it.
func vaultSubdir(name, groupPrefix, groupDir string) (string, error) {
	if name == "_global" || name == "." || name == ".." || (groupDir != "" && name == groupDir) {
		// Its vault folder would be _global, or a whole group, given rw.
		return "", fmt.Errorf("a project folder named %q clashes with the memory vault layout — rename it", name)
	}
	if groupPrefix != "" && strings.HasPrefix(name, groupPrefix) {
		return groupDir + "/" + name, nil
	}
	return name, nil
}

// EnsureContextDir ensures the AI_CONTEXT_PATH directory exists and returns
// it. Same lookup as compose: environment, then .env, then ./.ai-context;
// relative paths are relative to the Alcatraz checkout.
func EnsureContextDir(projectRoot string) (string, error) {
	p := envOrDotenv(projectRoot, "AI_CONTEXT_PATH")
	if p == "" {
		p = filepath.Join(projectRoot, ".ai-context")
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(projectRoot, p)
	}
	p = filepath.Clean(p)
	return p, os.MkdirAll(p, 0755)
}

// MountedProject is a project bind-mounted at /workspace/projects/<name>.
type MountedProject struct{ Source, Dest string }

const projectsMount = "/workspace/projects/"

func parseMountedProjects(inspect string) []MountedProject {
	var out []MountedProject
	for _, line := range strings.Split(inspect, "\n") {
		dest, src, ok := strings.Cut(line, "\t")
		if ok && strings.HasPrefix(dest, projectsMount) && len(dest) > len(projectsMount) {
			out = append(out, MountedProject{Source: src, Dest: dest})
		}
	}
	return out
}

// MountedProjects lists the projects the running alcatraz container actually
// has mounted (nil when it is not running).
func (c *Compose) MountedProjects() []MountedProject {
	out, err := exec.Command("docker", "inspect", "-f",
		`{{range .Mounts}}{{.Destination}}{{"\t"}}{{.Source}}{{"\n"}}{{end}}`, "alcatraz").Output()
	if err != nil {
		return nil
	}
	return parseMountedProjects(string(out))
}

// ErrGuardDown means the Guard container is not running.
var ErrGuardDown = errors.New("Guard is not running. Start the stack first: alcatraz run")

// Stats returns the command that prints the token-usage report. The
// aggregation runs inside the Guard container, where the stats JSONL lives
// (audit volume): same binary, -stats mode.
func (c *Compose) Stats() (*exec.Cmd, error) {
	if !c.IsRunning("guard") {
		return nil, ErrGuardDown
	}
	return c.ExecRaw("guard", "/alcatraz", "-stats"), nil
}
