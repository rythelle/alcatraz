package main

// sessions — the resumable-session list behind the TUI Sessions screen.
//
// Free-text fields (prompts, titles) break `grep -o` on JSON as soon as they
// contain a quote, so the parsing lives here. One TSV row per session:
//
//	TOOL \t ID \t CWD \t EPOCH \t LABEL \t RESUME_CMD \t TITLE
//
// TITLE follows a cascade, most explicit first: a manual title (/rename), the
// Mega Brain task the session worked on, the CLI's own generated summary, the
// first user message, and finally the project name. A corrupt file or missing
// field falls through to the next level — a session is always listed.

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const (
	titleRunes       = 60
	sessionLineLimit = 16 << 20
)

type sessionRow struct {
	Tool, ID, Cwd string
	Epoch         int64
	Label, Resume string
	Title         string
}

func cmdSessions(args []string) error {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	home := fs.String("home", os.Getenv("HOME"), "home directory holding ~/.claude and ~/.codex")
	vault := fs.String("vault", "", "Mega Brain vault (default $MEGABRAIN_CONTEXT_BASE or ~/.ai-context)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	v := *vault
	if v == "" {
		v = os.Getenv("MEGABRAIN_CONTEXT_BASE")
	}
	if v == "" {
		v = filepath.Join(*home, ".ai-context")
	}
	tasks := loadSessionTasks(v)
	rows := append(claudeSessions(*home, tasks), codexSessions(*home, tasks)...)
	rows = append(rows, geminiSessions(*home)...)
	rows = append(rows, opencodeSessions(*home)...)
	return writeSessionRows(os.Stdout, rows)
}

func writeSessionRows(w io.Writer, rows []sessionRow) error {
	for _, r := range rows {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n",
			r.Tool, r.ID, clean(r.Cwd), r.Epoch, clean(r.Label), r.Resume, clean(r.Title)); err != nil {
			return err
		}
	}
	return nil
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// sessionIDRe is what a Claude or Codex session id looks like (UUIDs and
// friends). Anything else is skipped rather than written to a TSV row and a
// resume command.
var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// safeCwd returns cwd, or /workspace when it is empty or holds a control
// character (a newline would split the TSV row the resume command sits in).
func safeCwd(cwd string) string {
	if cwd == "" || strings.ContainsFunc(cwd, unicode.IsControl) {
		return "/workspace"
	}
	return cwd
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// loadSessionTasks reads every Context/sessions.tsv in the vault (written by
// the session-end/precompact hooks: "session_id \t task") into id -> task. The
// vault nests projects one level (vault/<project>) or two when prefix grouping
// is on (vault/<group>/<project>); session ids are UUIDs, so one global map is
// unambiguous. The last line for an id wins.
func loadSessionTasks(vault string) map[string]string {
	out := map[string]string{}
	var files []string
	for _, pattern := range []string{"*/Context/sessions.tsv", "*/*/Context/sessions.tsv"} {
		m, _ := filepath.Glob(filepath.Join(vault, pattern))
		files = append(files, m...)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			id, task, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t")
			if ok && id != "" && strings.TrimSpace(task) != "" {
				out[id] = strings.TrimSpace(task)
			}
		}
	}
	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v = clean(v); v != "" {
			return v
		}
	}
	return ""
}

// ── Claude Code ─────────────────────────────────────────────────────────────

func claudeSessions(home string, tasks map[string]string) []sessionRow {
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	sort.Strings(files)
	var rows []sessionRow
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.IsDir() {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if !sessionIDRe.MatchString(id) {
			continue
		}
		info := scanClaude(f)
		cwd := safeCwd(info.cwd)
		label := filepath.Base(cwd)
		rows = append(rows, sessionRow{
			Tool: "Claude", ID: id, Cwd: cwd, Epoch: st.ModTime().Unix(), Label: label,
			Resume: fmt.Sprintf("cd %s 2>/dev/null; claude --resume %s", shellQuote(cwd), id),
			Title: firstNonEmptyStr(info.custom, tasks[id], info.summary,
				clipRunes(clean(info.firstPrompt), titleRunes), label),
		})
	}
	return rows
}

type claudeInfo struct {
	cwd, custom, summary, firstPrompt string
}

// scanClaude walks one transcript. /rename writes {"type":"custom-title",
// "customTitle":…}; Claude's own summary is {"type":"ai-title","aiTitle":…}
// (older versions: {"type":"summary","summary":…}). The last of each wins, so
// a second /rename replaces the first.
func scanClaude(path string) claudeInfo {
	var info claudeInfo
	f, err := os.Open(path)
	if err != nil {
		return info
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), sessionLineLimit)
	for sc.Scan() {
		var e struct {
			Type        string `json:"type"`
			Cwd         string `json:"cwd"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
			Summary     string `json:"summary"`
			IsMeta      bool   `json:"isMeta"`
			Message     struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue // one bad line never hides the session
		}
		if info.cwd == "" && e.Cwd != "" {
			info.cwd = e.Cwd
		}
		switch e.Type {
		case "custom-title":
			if e.CustomTitle != "" {
				info.custom = e.CustomTitle
			}
		case "ai-title":
			if e.AITitle != "" {
				info.summary = e.AITitle
			}
		case "summary":
			if e.Summary != "" && info.summary == "" {
				info.summary = e.Summary
			}
		case "user":
			if info.firstPrompt == "" && !e.IsMeta && e.Message.Role == "user" {
				if text, ok := contentText(e.Message.Content); ok && isHumanPrompt(text) {
					info.firstPrompt = text
				}
			}
		}
	}
	return info
}

// isHumanPrompt filters out the wrapper messages the CLIs inject as "user"
// turns: slash-command echoes, caveats, environment context, skill bodies.
func isHumanPrompt(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !strings.HasPrefix(s, "<") && !strings.HasPrefix(s, "# AGENTS.md")
}

// ── Codex ───────────────────────────────────────────────────────────────────

func codexSessions(home string, tasks map[string]string) []sessionRow {
	root := filepath.Join(home, ".codex", "sessions")
	names := codexThreadNames(filepath.Join(home, ".codex", "session_index.jsonl"))
	var rows []sessionRow
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info := scanCodex(p)
		if !sessionIDRe.MatchString(info.id) {
			// Read from the session file, which a tool in the sandbox can
			// write: a newline or ';' here would forge rows or commands.
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		cwd := safeCwd(info.cwd)
		label := filepath.Base(cwd)
		rows = append(rows, sessionRow{
			Tool: "Codex", ID: info.id, Cwd: cwd, Epoch: st.ModTime().Unix(), Label: label,
			Resume: fmt.Sprintf("cd %s 2>/dev/null; codex resume %s", shellQuote(cwd), info.id),
			Title: firstNonEmptyStr(names[info.id], tasks[info.id],
				clipRunes(clean(info.firstPrompt), titleRunes), label),
		})
		return nil
	})
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

// codexThreadNames reads Codex's ~/.codex/session_index.jsonl, where a
// renamed thread is recorded as {"id":…,"thread_name":…}. Last entry wins.
func codexThreadNames(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), sessionLineLimit)
	for sc.Scan() {
		var e struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ID != "" && e.ThreadName != "" {
			out[e.ID] = e.ThreadName
		}
	}
	return out
}

type codexInfo struct {
	id, cwd, firstPrompt string
}

// scanCodex reads the session_meta record (id, cwd) and the first real user
// message. Codex records user turns as response_item/message/role=user with
// input_text parts; the injected ones (environment context, AGENTS.md, skill
// bodies) start with a tag and are skipped.
func scanCodex(path string) codexInfo {
	var info codexInfo
	f, err := os.Open(path)
	if err != nil {
		return info
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), sessionLineLimit)
	for sc.Scan() {
		var e struct {
			Type    string `json:"type"`
			Payload struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				SessionID string `json:"session_id"`
				Cwd       string `json:"cwd"`
				Role      string `json:"role"`
				Message   string `json:"message"`
				Content   []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch {
		case e.Type == "session_meta":
			if info.id == "" {
				info.id = firstNonEmptyStr(e.Payload.SessionID, e.Payload.ID)
				info.cwd = e.Payload.Cwd
			}
		case info.firstPrompt == "" && e.Type == "response_item" && e.Payload.Type == "message" && e.Payload.Role == "user":
			for _, c := range e.Payload.Content {
				if c.Type == "input_text" && isHumanPrompt(c.Text) {
					info.firstPrompt = c.Text
					break
				}
			}
		case info.firstPrompt == "" && e.Type == "event_msg" && e.Payload.Type == "user_message":
			if isHumanPrompt(e.Payload.Message) {
				info.firstPrompt = e.Payload.Message
			}
		}
		if info.id != "" && info.firstPrompt != "" {
			break
		}
	}
	return info
}

// geminiSessions lists Gemini CLI's saved chats (/chat save <tag>), one row
// per checkpoint-<tag>.json under ~/.gemini/tmp. Only regular files count (a
// symlink there could point anywhere), and a tag with a control character is
// dropped: it would split the TSV row.
func geminiSessions(home string) []sessionRow {
	var rows []sessionRow
	_ = filepath.WalkDir(filepath.Join(home, ".gemini", "tmp"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "checkpoint-") || !strings.HasSuffix(name, ".json") {
			return nil
		}
		tag := strings.TrimSuffix(strings.TrimPrefix(name, "checkpoint-"), ".json")
		if tag == "" || strings.ContainsFunc(tag, unicode.IsControl) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rows = append(rows, sessionRow{
			Tool: "Gemini", ID: tag, Epoch: info.ModTime().Unix(),
			Label: "tag: " + tag, Resume: "gemini",
		})
		return nil
	})
	return rows
}

// opencodeSessions summarizes opencode's session files (ses_*) as one row that
// resumes the latest.
func opencodeSessions(home string) []sessionRow {
	n, last := 0, int64(0)
	_ = filepath.WalkDir(filepath.Join(home, ".local", "state", "opencode"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), "ses_") {
			return nil
		}
		n++
		if info, err := d.Info(); err == nil && info.ModTime().Unix() > last {
			last = info.ModTime().Unix()
		}
		return nil
	})
	if n == 0 {
		return nil
	}
	return []sessionRow{{
		Tool: "opencode", Epoch: last,
		Label: fmt.Sprintf("%d session(s) — latest", n), Resume: "opencode --continue",
	}}
}
