package rules

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/rs/zerolog"
)

const reloadDebounce = 500 * time.Millisecond

// Status is a snapshot of the watcher's health, for CLI/TUI reporting.
type Status struct {
	Path       string
	RuleCount  int
	AllowCount int
	Strict     bool
	LastReload time.Time
	LastError  string
}

// Watcher holds the current compiled RuleSet and hot-reloads it when the rules
// file changes. Reloads are fail-safe: a parse error keeps the last valid set
// and records the error rather than degrading to zero rules.
type Watcher struct {
	path    string
	log     zerolog.Logger
	current atomic.Pointer[RuleSet] // base + extra allow, what requests use

	// base is the rules file as parsed; extraAllow are literals merged into
	// its allowlist (the mock pack and projects' mocks.yml). Both are only
	// touched under mu, and every change recomposes current.
	base       *RuleSet
	extraAllow []string

	mu         sync.Mutex
	lastReload time.Time
	lastError  string
	// noValidSet is true while the file exists but has never parsed: there
	// is no "last valid version" to fall back on, so requests must not run
	// on an empty rule set as if the user had written none.
	noValidSet atomic.Bool
}

// NewWatcher creates a watcher for path and loads the initial RuleSet
// synchronously. A missing file yields an empty RuleSet (built-in patterns
// only). An invalid one also yields an empty set, but Unusable reports it
// until a valid version is saved, so the proxy can refuse requests instead of
// silently dropping the user's rules, markers and strict mode.
func NewWatcher(path string, log zerolog.Logger) *Watcher {
	w := &Watcher{path: path, log: log}
	rs, err := Load(path)
	if err != nil {
		log.Error().Err(err).Str("path", path).Msg("guard rules: initial load failed — refusing JSON requests until the file is fixed")
		rs = &RuleSet{}
		w.lastError = err.Error()
		w.noValidSet.Store(true)
	}
	w.base = rs
	w.current.Store(rs)
	w.lastReload = time.Now()
	log.Info().Str("path", path).Int("rules", rs.RuleCount()).Bool("strict", rs.Strict).Msg("guard rules loaded")
	return w
}

// Unusable returns an error while the rules file is invalid and no valid
// version has been loaded since start. Nil otherwise.
func (w *Watcher) Unusable() error {
	if !w.noValidSet.Load() {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return fmt.Errorf("%s is invalid and no earlier version was loaded: %s", w.path, w.lastError)
}

// Current returns the active RuleSet. Never nil after NewWatcher.
func (w *Watcher) Current() *RuleSet {
	return w.current.Load()
}

// Status returns a health snapshot.
func (w *Watcher) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	rs := w.current.Load()
	return Status{
		Path:       w.path,
		RuleCount:  rs.RuleCount(),
		AllowCount: rs.AllowCount(),
		Strict:     rs.Strict,
		LastReload: w.lastReload,
		LastError:  w.lastError,
	}
}

// Start watches the rules file's directory for changes and reloads on save,
// with debouncing. It blocks until ctx is cancelled. Watching the directory
// (not the file) survives editor atomic-rename saves and file creation.
func (w *Watcher) Start(ctx context.Context) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()

	dir := filepath.Dir(w.path)
	if err := watcher.Add(dir); err != nil {
		// Directory may not exist (rules never configured). Not fatal —
		// the Guard runs on built-in patterns.
		w.log.Warn().Err(err).Str("dir", dir).Msg("guard rules: cannot watch directory, hot-reload disabled")
		<-ctx.Done()
		return nil
	}

	var timer *time.Timer
	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if filepath.Clean(event.Name) != filepath.Clean(w.path) {
				continue
			}
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(reloadDebounce, w.reload)
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			w.log.Warn().Err(err).Msg("guard rules: fsnotify error")
		}
	}
}

func (w *Watcher) reload() {
	rs, err := Load(w.path)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.lastError = err.Error()
		w.log.Error().Err(err).Str("path", w.path).Msg("rules_reload_failed — keeping last valid rule set")
		return
	}
	w.base = rs
	w.current.Store(compose(rs, w.extraAllow))
	w.lastReload = time.Now()
	w.lastError = ""
	w.noValidSet.Store(false)
	w.log.Info().Str("path", w.path).Int("rules", rs.RuleCount()).Bool("strict", rs.Strict).Msg("rules_reloaded")
}

// SetExtraAllow replaces the literals merged into the allowlist on top of the
// rules file (the mock pack plus projects' mocks.yml) and publishes the
// recomposed set. Safe to call concurrently with Current and reloads.
func (w *Watcher) SetExtraAllow(vals []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.extraAllow = append([]string(nil), vals...)
	w.current.Store(compose(w.base, w.extraAllow))
}

// compose returns base with extra as its MockAllow list (deduplicated, minus
// values the rules file already allows). Extra values are whole-token
// matches only, see RuleSet.MockAllow. base itself is never mutated, since a
// RuleSet is an immutable snapshot other goroutines may hold.
func compose(base *RuleSet, extra []string) *RuleSet {
	if base == nil {
		base = &RuleSet{}
	}
	if len(extra) == 0 {
		return base
	}
	out := *base
	seen := make(map[string]bool, len(base.Allow)+len(extra))
	for _, a := range base.Allow {
		seen[a] = true
	}
	out.MockAllow = make([]string, 0, len(extra))
	for _, a := range extra {
		if a != "" && !seen[a] {
			seen[a] = true
			out.MockAllow = append(out.MockAllow, a)
		}
	}
	return &out
}

// WithExtraAllow is compose for one-shot callers (the -check CLI path) that
// have no Watcher.
func WithExtraAllow(base *RuleSet, extra []string) *RuleSet {
	return compose(base, extra)
}
