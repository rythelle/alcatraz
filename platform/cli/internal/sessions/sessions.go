// Package sessions lists the resumable AI sessions inside the sandbox.
//
// The listing itself is done by `alcatraz-helper sessions` in the container
// (it parses the CLIs' own files); this package runs it, parses its TSV and
// renders it for the terminal.
package sessions

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alcatraz/alcatraz/cli/internal/docker"
)

// Session is one resumable session: one TSV row of `alcatraz-helper sessions`
//
//	TOOL \t ID \t CWD \t EPOCH \t LABEL \t RESUME_CMD [\t TITLE]
type Session struct {
	Tool   string // Claude / Codex / Gemini / opencode
	ID     string // session id or tag ("" when the tool has no stable id)
	Cwd    string // project path the session belongs to ("" when unknown)
	Epoch  int64  // last-modified time, for sorting/display
	Label  string // human summary (project name, tag, or "N session(s)")
	Resume string // exact command to run in the container to resume it
	Title  string // what the session is about
}

// ErrNotRunning means the sandbox container is not up.
var ErrNotRunning = errors.New("Alcatraz is not running. Start it first: alcatraz run")

// Fetch asks the sandbox for its sessions: a direct `docker compose exec -T`
// of the helper, no shell. The helper's stderr is dropped, as the script did.
func Fetch(c *docker.Compose) ([]Session, error) {
	if !c.IsRunning("alcatraz") {
		return nil, ErrNotRunning
	}
	out, err := c.ExecRaw("alcatraz", "alcatraz-helper", "sessions").Output()
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	return Parse(string(out)), nil
}

// Parse turns the tab-separated output into sessions, newest first, skipping
// any non-TSV noise (log or stderr lines mixed in).
func Parse(out string) []Session {
	var items []Session
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) < 6 || f[0] == "" || f[5] == "" {
			continue
		}
		ep, _ := strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64)
		it := Session{Tool: f[0], ID: f[1], Cwd: f[2], Epoch: ep, Label: f[4], Resume: f[5]}
		// The 7th column is optional: older containers don't send one.
		if len(f) > 6 {
			it.Title = strings.TrimSpace(f[6])
		}
		if it.Title == "" {
			it.Title = it.Label
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Epoch > items[j].Epoch })
	return items
}

// tools is the display order with each CLI's heading and how to resume.
var tools = []struct{ Tool, Heading, None string }{
	{"Claude", "Claude Code   resume with: claude --continue (latest) | claude --resume (picker)", "(none)"},
	{"Codex", "Codex         resume with: codex resume", "(none)"},
	{"Gemini", "Gemini CLI    resume with: gemini, then /chat resume <tag> (save with /chat save <tag>)", "(none - save one inside gemini with /chat save <tag>)"},
	{"opencode", "opencode      resume with: opencode --continue (latest) | opencode --session <id>", "(none)"},
}

// Render prints the sessions grouped by CLI, the way `alcatraz sessions` shows
// them. Times are shown in loc.
func Render(w io.Writer, items []Session, loc *time.Location) {
	fmt.Fprintln(w, "Resumable AI sessions (survive stop/run cycles; wiped by 'clean'):")
	for _, t := range tools {
		fmt.Fprintln(w)
		fmt.Fprintln(w, t.Heading)
		n := 0
		for _, s := range items {
			if s.Tool != t.Tool {
				continue
			}
			n++
			when := time.Unix(s.Epoch, 0).In(loc).Format("2006-01-02 15:04")
			if s.Title == s.Label {
				fmt.Fprintf(w, "  %s  (last %s)\n", s.Label, when)
			} else {
				fmt.Fprintf(w, "  %s  (%s, last %s)\n", s.Title, s.Label, when)
			}
		}
		if n == 0 {
			fmt.Fprintf(w, "  %s\n", t.None)
		}
	}
}
