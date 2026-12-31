package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// State holds persistent state.
type State struct {
	ProjectRoot string
	StateFile   string
}

// NewState creates state manager.
func NewState(projectRoot string) *State {
	return &State{
		ProjectRoot: projectRoot,
		StateFile:   filepath.Join(projectRoot, ".alcatraz-state"),
	}
}

// GetWorkspace returns the active workspace: the one saved in the state file,
// else $ALCATRAZ_WORKSPACE, else <root>/project (the order alcatraz.sh used).
func (s *State) GetWorkspace() string {
	if ws, ok := s.SavedWorkspace(); ok {
		return ws
	}
	if ws := os.Getenv("ALCATRAZ_WORKSPACE"); ws != "" {
		return ws
	}
	return filepath.Join(s.ProjectRoot, "project")
}

// SavedWorkspace returns the workspace recorded in the state file, without
// GetWorkspace's ./project default.
func (s *State) SavedWorkspace() (string, bool) {
	data, err := os.ReadFile(s.StateFile)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "ALCATRAZ_WORKSPACE=") {
			ws := strings.TrimPrefix(line, "ALCATRAZ_WORKSPACE=")
			return ws, ws != ""
		}
	}
	return "", false
}

// SetWorkspace saves the workspace path.
func (s *State) SetWorkspace(path string) error {
	return os.WriteFile(s.StateFile, []byte(fmt.Sprintf("ALCATRAZ_WORKSPACE=%s\n", path)), 0644)
}

// LoadEnvWorkspace reads ALCATRAZ_WORKSPACE from .env.
func LoadEnvWorkspace(projectRoot string) string {
	envFile := filepath.Join(projectRoot, ".env")
	data, err := os.ReadFile(envFile)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "ALCATRAZ_WORKSPACE=") {
			v := strings.TrimPrefix(line, "ALCATRAZ_WORKSPACE=")
			v = strings.TrimSpace(v)
			if !filepath.IsAbs(v) {
				v = filepath.Join(projectRoot, v)
			}
			return v
		}
	}
	return ""
}

// LoadEnvValue reads a single KEY=value line from .env, stripping an inline
// comment and surrounding quotes. The CLI runs as a plain binary and does not
// source .env the way a shell would, so host-side settings kept there (search
// provider keys, for instance) need this to be seen.
func LoadEnvValue(projectRoot, key string) string {
	data, err := os.ReadFile(filepath.Join(projectRoot, ".env"))
	if err != nil {
		return ""
	}
	prefix := key + "="
	value := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		v := strings.TrimPrefix(line, prefix)
		if i := strings.Index(v, " #"); i >= 0 {
			v = v[:i]
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		value = v // last assignment wins, matching shell semantics
	}
	return value
}

// LoadProjectPaths reads PROJECT_PATHS from .env (comma-separated).
func LoadProjectPaths(projectRoot string) []string {
	envFile := filepath.Join(projectRoot, ".env")
	data, err := os.ReadFile(envFile)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PROJECT_PATHS=") {
			v := strings.TrimPrefix(line, "PROJECT_PATHS=")
			v = strings.TrimSpace(v)
			if v == "" {
				return nil
			}
			var paths []string
			for _, p := range strings.Split(v, ",") {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if !filepath.IsAbs(p) {
					p = filepath.Join(projectRoot, p)
				}
				if _, err := os.Stat(p); err == nil {
					paths = append(paths, p)
				}
			}
			return paths
		}
	}
	return nil
}

// apiKeyNames are the host variables forwarded into the sandbox.
var apiKeyNames = []string{"ANTHROPIC_API_KEY", "GOOGLE_API_KEY", "OPENAI_API_KEY", "OPENCODE_API_KEY"}

// CollectAPIEnvArgs returns the NAMES of the API keys set in the host
// environment. Callers pass each as `-e NAME` with no value: docker then reads
// it from its own environment, so a key never appears in argv (ps,
// /proc/<pid>/cmdline).
func CollectAPIEnvArgs() []string {
	var names []string
	for _, k := range apiKeyNames {
		if os.Getenv(k) != "" {
			names = append(names, k)
		}
	}
	return names
}

// NextAction file for post-TUI actions.
const nextActionFile = ".alcatraz-next-action"

// WriteNextAction writes a post-TUI action. target may itself contain '|'
// (e.g. a shell-run command); the alcatraz wrapper preserves everything after
// the first separator.
func WriteNextAction(projectRoot, action, target string) error {
	path := filepath.Join(projectRoot, nextActionFile)
	return os.WriteFile(path, []byte(fmt.Sprintf("%s|%s", action, target)), 0644)
}
