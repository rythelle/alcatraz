package proxy

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/alcatraz/alcatraz/internal/mocks"
	"github.com/alcatraz/alcatraz/internal/rules"
	"github.com/rs/zerolog"
)

type Proxy struct {
	mitm  *MITMProxy
	ca    *CA
	audit *AuditLogger
	stats *StatsLogger
	rules *rules.Watcher
	vault *Vault
	log   zerolog.Logger

	mocksDir      string
	approvalsPath string
}

// vaultEnabled reports whether reversible tokenization is on. It defaults to ON
// (global): the response path decompresses gzip and reassembles model text
// across SSE deltas, so a token the model echoes — even split into fragments by
// SSE framing — is restored reliably (verified end-to-end against a live model).
// Disable with ALCATRAZ_VAULT=0 to fall back to destructive [REDACTED] markers.
func vaultEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ALCATRAZ_VAULT"))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

type ProxyConfig struct {
	Port          int
	Upstream      string
	CertDir       string
	KeyDir        string // CA key; defaults to CertDir
	AuditLogPath  string
	StatsLogPath  string
	RulesPath     string
	MocksDir      string // one read-only mount per project, each may hold .alcatraz/mocks.yml; empty = mocks.DefaultProjectsDir
	ApprovalsPath string // host-approved mock hashes; empty = mocks.DefaultApprovalsPath
	DryRun        bool
}

func NewProxy(cfg ProxyConfig, log zerolog.Logger) (*Proxy, error) {
	keyDir := cfg.KeyDir
	if keyDir == "" {
		keyDir = cfg.CertDir
	}
	ca, err := NewCAWithKeyDir(cfg.CertDir, keyDir)
	if err != nil {
		return nil, fmt.Errorf("ca: %w", err)
	}

	audit, err := NewAuditLogger(cfg.AuditLogPath, cfg.DryRun)
	if err != nil {
		return nil, fmt.Errorf("audit: %w", err)
	}

	// Telemetry is best-effort: a broken stats file must never take the
	// proxy (and with it all AI traffic) down.
	stats, err := NewStatsLogger(cfg.StatsLogPath)
	if err != nil {
		log.Warn().Err(err).Msg("token stats disabled")
		stats = nil
	}

	if cfg.MocksDir == "" {
		cfg.MocksDir = mocks.DefaultProjectsDir
	}
	rulesWatcher := rules.NewWatcher(cfg.RulesPath, log)
	// Mock literals are allowlisted before the first request is served; Start
	// keeps them fresh as projects edit their .alcatraz/mocks.yml.
	if cfg.ApprovalsPath == "" {
		cfg.ApprovalsPath = mocks.DefaultApprovalsPath
	}
	mockVals, mockErrs := mocks.Load(cfg.MocksDir, cfg.ApprovalsPath, AcceptProjectMock)
	for f, err := range mockErrs {
		log.Warn().Err(err).Str("file", f).Msg("mocks: project values skipped (they stay redacted)")
	}
	rulesWatcher.SetExtraAllow(mockVals)

	var vault *Vault
	if vaultEnabled() {
		vault = NewVault(0)
		log.Info().Int("max", DefaultVaultMax).Msg("reversible tokenization (vault) enabled")
	}

	mitm := NewMITMProxy(ca, audit, stats, rulesWatcher, vault, cfg.Upstream, cfg.Port, cfg.DryRun, log)

	return &Proxy{
		mitm:  mitm,
		ca:    ca,
		audit: audit,
		stats: stats,
		rules: rulesWatcher,
		vault: vault,
		log:   log,

		mocksDir:      cfg.MocksDir,
		approvalsPath: cfg.ApprovalsPath,
	}, nil
}

func (p *Proxy) Start(ctx context.Context) error {
	p.log.Info().Msg("MITM proxy + sanitizer starting")
	go func() {
		if err := p.rules.Start(ctx); err != nil {
			p.log.Error().Err(err).Msg("guard rules watcher stopped")
		}
	}()
	go mocks.Watch(ctx, p.mocksDir, p.approvalsPath, mocks.PollInterval, AcceptProjectMock, p.log, p.rules.SetExtraAllow)
	return p.mitm.Start(ctx)
}

func (p *Proxy) Close() {
	p.audit.Close()
	if p.stats != nil {
		p.stats.Close()
	}
}
