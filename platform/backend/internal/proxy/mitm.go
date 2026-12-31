package proxy

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/alcatraz/alcatraz/internal/rules"
	"github.com/rs/zerolog"
)

type MITMProxy struct {
	ca       *CA
	audit    *AuditLogger
	stats    *StatsLogger
	rules    *rules.Watcher
	vault    *Vault
	log      zerolog.Logger
	upstream string
	client   *http.Client
	port     int
	dryRun   bool
	reqID    uint64
	mu       sync.Mutex
}

func NewMITMProxy(ca *CA, audit *AuditLogger, stats *StatsLogger, rulesWatcher *rules.Watcher, vault *Vault, upstream string, port int, dryRun bool, log zerolog.Logger) *MITMProxy {
	return &MITMProxy{
		ca:       ca,
		audit:    audit,
		stats:    stats,
		rules:    rulesWatcher,
		vault:    vault,
		log:      log,
		upstream: upstream,
		client:   newUpstreamClient(upstream),
		port:     port,
		dryRun:   dryRun,
	}
}

func (p *MITMProxy) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p.port))
	if err != nil {
		return fmt.Errorf("mitm listen: %w", err)
	}

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	p.log.Info().Int("port", p.port).Str("upstream", p.upstream).Msg("MITM proxy listening")

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
				p.log.Error().Err(err).Msg("Accept failed")
				continue
			}
		}
		go p.handleConn(conn)
	}
}

func (p *MITMProxy) handleConn(clientConn net.Conn) {
	defer clientConn.Close()

	reader := bufio.NewReader(clientConn)
	req, err := http.ReadRequest(reader)
	if err != nil {
		return
	}

	if req.Method == http.MethodConnect {
		p.handleHTTPS(clientConn, reader, req)
	} else {
		p.handleHTTPRequest(clientConn, reader, req)
	}
}

// mitmBypassHosts lists hosts whose TLS must reach the origin byte-for-byte
// untouched, instead of being terminated and re-established by Guard's own
// HTTP client. Guard's outbound TLS handshake doesn't carry a real browser's
// fingerprint, which trips Cloudflare's bot challenge in front of
// auth.openai.com: it answers with an HTML "Just a moment..." page instead of
// the JSON the Codex CLI's device-code login expects, and the CLI's decode
// fails. This host only carries OAuth/device-auth handshake traffic (never
// model or code content), so skipping inspection here doesn't weaken secret
// scrubbing on real AI provider traffic.
var mitmBypassHosts = map[string]bool{
	"auth.openai.com": true,
}

func shouldBypassMITM(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return mitmBypassHosts[host]
}

func (p *MITMProxy) handleHTTPS(clientConn net.Conn, reader *bufio.Reader, connectReq *http.Request) {
	host := connectReq.Host
	p.log.Debug().Str("host", host).Msg("CONNECT")

	if shouldBypassMITM(host) {
		p.tunnelRaw(clientConn, host)
		return
	}

	clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	tlsCert, err := p.ca.GenerateCertForHost(host)
	if err != nil {
		p.log.Error().Err(err).Str("host", host).Msg("Failed to generate cert")
		return
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{*tlsCert},
		MinVersion:   tls.VersionTLS12,
	}

	tlsConn := tls.Server(clientConn, tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		return
	}
	// Close the TLS layer, not just the socket: tls.Conn.Close sends a
	// close_notify alert first. Without it the client sees the stream end
	// abruptly, and strict TLS stacks (rustls, as used by Codex) reject the
	// body instead of accepting it — "error decoding response body" on any
	// response whose length isn't known up front.
	defer tlsConn.Close()

	client := p.client
	tlsReader := bufio.NewReader(tlsConn)

	for {
		req, err := http.ReadRequest(tlsReader)
		if err != nil {
			break
		}

		// Checked before the URL is rewritten: handleWebSocket forwards the
		// handshake verbatim, which needs the request in origin-form.
		// A protocol switch ends this connection's life as HTTP, so the
		// keep-alive loop must not run again afterwards.
		if isWebSocketUpgrade(req) {
			if err := p.handleWebSocket(tlsConn, tlsReader, req, host); err != nil {
				p.log.Error().Err(err).Str("host", host).Msg("WebSocket relay failed")
			}
			return
		}

		req.URL.Scheme = "https"
		req.URL.Host = host
		req.RequestURI = ""

		model, refuse := p.sanitizeRequest(req, host)
		if refuse != nil {
			p.log.Warn().Err(refuse).Str("host", host).Msg("Request refused: body can't be inspected")
			writeRefusal(tlsConn, refuse)
			break
		}
		preferGzip(req, host)

		resp, err := client.Do(req)
		if err != nil {
			p.log.Error().Err(withoutURL(err)).Str("host", host).Msg("Upstream HTTPS request failed")
			fmt.Fprintf(tlsConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			break
		}

		p.meterResponse(resp, host, model)
		p.detokenizeResponse(resp, host)

		// Downgrade HTTP/2 responses to HTTP/1.1 — Node.js's HTTP parser
		// rejects "HTTP/2.0" in the status line as Malformed_HTTP_Response.
		resp.Proto = "HTTP/1.1"
		resp.ProtoMajor = 1
		resp.ProtoMinor = 1

		// For streaming responses (unknown Content-Length, no explicit
		// Transfer-Encoding), use Connection: close so the body is forwarded
		// directly without chunked encoding. Chunked encoding can delay SSE
		// event delivery when buffers fill slowly.
		streaming := resp.ContentLength < 0 && len(resp.TransferEncoding) == 0
		if streaming {
			resp.Close = true
		}

		writeErr := resp.Write(tlsConn)
		resp.Body.Close()
		if writeErr != nil || streaming {
			break
		}
	}
}

// tunnelRaw relays the CONNECT tunnel byte-for-byte through Lighthouse to
// host, without terminating TLS. Used for hosts in mitmBypassHosts, where
// inspecting the traffic costs more (a broken login) than it protects.
func (p *MITMProxy) tunnelRaw(clientConn net.Conn, host string) {
	upstreamConn, err := net.Dial("tcp", p.upstream)
	if err != nil {
		p.log.Error().Err(err).Str("host", host).Msg("MITM bypass: dial upstream failed")
		fmt.Fprintf(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer upstreamConn.Close()

	fmt.Fprintf(upstreamConn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
	upReader := bufio.NewReader(upstreamConn)
	resp, err := http.ReadResponse(upReader, nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		p.log.Error().Err(err).Str("host", host).Msg("MITM bypass: upstream CONNECT failed")
		fmt.Fprintf(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}

	if _, err := clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}

	p.log.Info().Str("host", host).Msg("MITM bypass: tunneling raw TLS (no inspection)")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		io.Copy(upstreamConn, clientConn)
	}()
	go func() {
		defer wg.Done()
		// upReader, not upstreamConn: http.ReadResponse may have buffered
		// bytes past the CONNECT response line that a raw read would miss.
		io.Copy(clientConn, upReader)
	}()
	wg.Wait()
}

func (p *MITMProxy) handleHTTPRequest(clientConn net.Conn, reader *bufio.Reader, req *http.Request) {
	req.RequestURI = ""
	if _, refuse := p.sanitizeRequest(req, req.Host); refuse != nil {
		p.log.Warn().Err(refuse).Str("host", req.Host).Msg("Request refused: body can't be inspected")
		writeRefusal(clientConn, refuse)
		return
	}

	resp, err := p.client.Do(req)
	if err != nil {
		p.log.Error().Err(withoutURL(err)).Str("host", req.Host).Msg("Upstream HTTP request failed")
		fmt.Fprintf(clientConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer resp.Body.Close()
	resp.Write(clientConn)
}

// oauthTokenEndpoints maps auth hosts to path prefixes of their OAuth token
// endpoints. Their JSON bodies carry credentials by design (refresh_token /
// authorization_code grants); redacting them breaks token refresh and forces
// the AI CLIs to re-login after every token expiry.
var oauthTokenEndpoints = map[string][]string{
	"platform.claude.com":   {"/v1/oauth"},
	"console.anthropic.com": {"/v1/oauth"},
	"claude.ai":             {"/v1/oauth"},
	// Codex's device-code grant lives under /api/accounts/deviceauth, not
	// /oauth — same class of endpoint, same credential-carrying bodies.
	"auth.openai.com":       {"/oauth", "/api/accounts/deviceauth"},
	"oauth2.googleapis.com": {"/token"},
	"accounts.google.com":   {"/o/oauth2"},
}

func isOAuthTokenEndpoint(host, path string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	for _, prefix := range oauthTokenEndpoints[host] {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// maxRequestBody caps a decompressed request body (a zip bomb guard).
const maxRequestBody = 64 << 20

// sanitizeRequest scrubs the request body in place and returns the "model"
// field observed in it (empty when absent), which feeds token telemetry.
// A non-nil error means the body could not be inspected and must not be sent:
// the caller answers the client with a refusal instead (fail closed).
func (p *MITMProxy) sanitizeRequest(req *http.Request, host string) (string, error) {
	if req.Body == nil {
		return "", nil
	}

	if isOAuthTokenEndpoint(host, req.URL.Path) {
		p.log.Debug().Str("host", host).Str("path", req.URL.Path).Msg("OAuth token endpoint — skipping sanitization")
		return "", nil
	}

	contentType := req.Header.Get("Content-Type")
	if !IsJSON(contentType) {
		return "", nil
	}
	if p.rules != nil {
		if err := p.rules.Unusable(); err != nil {
			return "", err
		}
	}

	raw, err := io.ReadAll(io.LimitReader(req.Body, maxRequestBody+1))
	req.Body.Close()
	if err != nil {
		return "", fmt.Errorf("reading request body: %w", err)
	}
	// A compressed body is opaque to the pipeline: it used to be scanned as
	// binary, match nothing and go upstream intact. Decompress what the
	// standard library can and forward it as identity; refuse the rest.
	body, err := decodeRequestBody(raw, req.Header.Get("Content-Encoding"))
	if err != nil {
		return "", err
	}
	if len(body) > maxRequestBody {
		return "", fmt.Errorf("request body over %d bytes", maxRequestBody)
	}
	if len(body) != len(raw) || req.Header.Get("Content-Encoding") != "" {
		req.Header.Del("Content-Encoding")
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	}
	if len(body) == 0 {
		req.Body = io.NopCloser(bytes.NewReader(body))
		return "", nil
	}

	model := ExtractModel(body)
	originalLen := len(body)
	var rs *rules.RuleSet
	if p.rules != nil {
		rs = p.rules.Current()
	}
	result := SanitizeJSONWithVault(string(body), rs, p.vault, p.dryRun)

	if result.Modified {
		req.Body = io.NopCloser(strings.NewReader(result.Output))
		req.ContentLength = int64(len(result.Output))
		req.Header.Set("Content-Length", fmt.Sprintf("%d", len(result.Output)))
		p.logSanitize(host, req.Method, req.URL.Path, result.Detections, originalLen)
	} else {
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	return model, nil
}

// decodeRequestBody undoes a request Content-Encoding: gzip and deflate are
// decompressed, identity passes through, anything else (zstd, br, stacked
// encodings) is an error, because a body Guard can't read can't be redacted.
func decodeRequestBody(raw []byte, contentEncoding string) ([]byte, error) {
	switch ce := strings.ToLower(strings.TrimSpace(contentEncoding)); ce {
	case "", "identity":
		return raw, nil
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("bad gzip request body: %w", err)
		}
		defer zr.Close()
		return readCapped(zr)
	case "deflate":
		// RFC 9110 deflate is zlib-wrapped; some clients send raw deflate.
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			defer zr.Close()
			return readCapped(zr)
		}
		fr := flate.NewReader(bytes.NewReader(raw))
		defer fr.Close()
		return readCapped(fr)
	default:
		return nil, fmt.Errorf("unsupported request Content-Encoding %q", ce)
	}
}

func readCapped(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxRequestBody+1))
	if err != nil {
		return nil, fmt.Errorf("decompressing request body: %w", err)
	}
	if len(b) > maxRequestBody {
		return nil, fmt.Errorf("decompressed request body over %d bytes", maxRequestBody)
	}
	return b, nil
}

// withoutURL drops the request URL from a client error before it is logged:
// a query string can carry a key (?key=AIza...).
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}

// writeRefusal answers a request Guard would not forward.
func writeRefusal(w io.Writer, reason error) {
	msg := "Alcatraz Guard refused this request: " + reason.Error() + "\n"
	fmt.Fprintf(w, "HTTP/1.1 415 Unsupported Media Type\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(msg), msg)
}

// preferGzip narrows Accept-Encoding on AI provider requests to gzip, the
// only compression the response path can open to restore vault tokens. A br
// or zstd response would reach the CLI with its tokens still in place.
func preferGzip(req *http.Request, host string) {
	if DetectProvider(host) == "unknown" {
		return
	}
	if ae := req.Header.Get("Accept-Encoding"); ae != "" && ae != "gzip" && ae != "identity" {
		req.Header.Set("Accept-Encoding", "gzip")
	}
}

// meterResponse wraps AI-provider response bodies so token usage is recorded
// once the response finishes streaming. Bytes pass through untouched.
func (p *MITMProxy) meterResponse(resp *http.Response, host, model string) {
	if p.stats == nil || resp.Body == nil {
		return
	}
	provider := DetectProvider(host)
	if provider == "unknown" {
		return
	}
	resp.Body = newUsageScanner(resp.Body, resp.Header.Get("Content-Encoding"), func(u TokenUsage) {
		p.stats.Log(StatsEntry{
			Provider:   provider,
			Model:      model,
			Host:       host,
			TokenUsage: u,
		})
	})
}

// detokenizeResponse restores vault tokens the model echoed back into their
// original values before the response reaches the AI CLI — so redaction is
// reversible and doesn't break workflows that need the real value. Only AI
// provider responses can contain tokens.
//
// Provider responses are usually gzip-compressed SSE, so a byte-level regex
// can't see the tokens: the body is decompressed first, detokenized, and
// re-sent as identity (the Content-Encoding header is dropped). Non-streaming
// bodies are buffered and length-corrected; streaming bodies flow through a
// boundary-safe wrapper. Unsupported encodings (br/zstd/deflate) are skipped —
// the token stays literal (degraded UX) but is never leaked.
func (p *MITMProxy) detokenizeResponse(resp *http.Response, host string) {
	if p.vault == nil || resp.Body == nil {
		return
	}
	if DetectProvider(host) == "unknown" {
		return
	}
	ce := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	gzipped := ce == "gzip"
	if ce != "" && ce != "identity" && !gzipped {
		return
	}
	isSSE := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "event-stream")

	// SSE: tokens are split across delta events, so reassemble the model text
	// across events. Always stream (drop any fixed length) and send identity.
	if isSSE {
		src, ok := p.plaintextBody(resp, gzipped)
		if !ok {
			return
		}
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
		resp.Body = p.vault.NewSSEDetokReader(src)
		return
	}

	// Non-SSE, fixed length: buffer, restore, correct length.
	if resp.ContentLength >= 0 {
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			return
		}
		data := raw
		if gzipped {
			d, derr := gunzipAll(raw)
			if derr != nil {
				resp.Body = io.NopCloser(bytes.NewReader(raw))
				return
			}
			data = d
		}
		out := restoreBody(p.vault, string(data), resp.Header.Get("Content-Type"))
		if gzipped {
			resp.Header.Del("Content-Encoding")
		}
		resp.Body = io.NopCloser(strings.NewReader(out))
		resp.ContentLength = int64(len(out))
		resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(out)))
		return
	}

	// Non-SSE streaming: a contiguous token is caught by the byte-level wrapper.
	src, ok := p.plaintextBody(resp, gzipped)
	if !ok {
		return
	}
	if IsJSON(resp.Header.Get("Content-Type")) {
		resp.Body = p.vault.NewJSONDetokReader(src)
		return
	}
	resp.Body = p.vault.NewDetokReader(src)
}

// restoreBody restores vault tokens in a buffered response. In JSON each value
// is escaped for its place (raw insertion of a value holding a quote or a
// newline broke the document, or could add fields to it); other bodies get
// the values as they are.
func restoreBody(v *Vault, body, contentType string) string {
	if !IsJSON(contentType) {
		return v.Detokenize(body)
	}
	if out, err := v.DetokenizeJSON(body); err == nil {
		return out
	}
	return v.DetokenizeEscaped(body)
}

// plaintextBody returns a reader over the (decompressed) response body, dropping
// the Content-Encoding header when it unwraps gzip. ok is false only when a
// declared gzip body can't be opened, in which case the caller leaves the
// response untouched.
func (p *MITMProxy) plaintextBody(resp *http.Response, gzipped bool) (io.ReadCloser, bool) {
	if !gzipped {
		return resp.Body, true
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, false
	}
	resp.Header.Del("Content-Encoding")
	return &gzReadCloser{zr: zr, under: resp.Body}, true
}

// gzReadCloser reads a gzip stream and closes both the decompressor and the
// underlying body.
type gzReadCloser struct {
	zr    *gzip.Reader
	under io.ReadCloser
}

func (g *gzReadCloser) Read(p []byte) (int, error) { return g.zr.Read(p) }
func (g *gzReadCloser) Close() error {
	g.zr.Close()
	return g.under.Close()
}

func gunzipAll(b []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

// newUpstreamClient builds the single client every proxied request shares.
//
// It must be built once and reused: an http.Transport owns its own connection
// pool, so creating one per request leaked a pool per request. None was ever
// reused, and each sat on an idle connection to Lighthouse until Squid dropped
// it at its 300s request_timeout. Reusing a connection Squid had already closed
// surfaced as `Post ".../codex/responses": unexpected EOF` — a POST body is not
// replayable, so Go could not silently retry it.
//
// IdleConnTimeout stays well under that 300s so this side always closes first.
func newUpstreamClient(upstream string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: func(_ *http.Request) (*url.URL, error) {
				return &url.URL{Scheme: "http", Host: upstream}, nil
			},
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (p *MITMProxy) logSanitize(host, method, path string, detections []Detection, reqSize int) {
	if len(detections) == 0 {
		return
	}

	provider := DetectProvider(host)

	detStr := make([]string, len(detections))
	for i, d := range detections {
		detStr[i] = fmt.Sprintf("%s(%d)", d.Pattern, d.Count)
	}

	p.log.Info().
		Str("host", host).
		Str("provider", provider).
		Strs("detections", detStr).
		Int("request_size", reqSize).
		Msg("GUARD sanitized")

	p.mu.Lock()
	p.reqID++
	id := p.reqID
	p.mu.Unlock()

	p.audit.Log(AuditEntry{
		RequestID:   fmt.Sprintf("req-%d", id),
		Host:        host,
		Path:        path,
		Method:      method,
		Provider:    provider,
		Detections:  detections,
		RequestSize: reqSize,
	})
}
