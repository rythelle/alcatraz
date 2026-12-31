package proxy

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestIsWebSocketUpgrade(t *testing.T) {
	tests := []struct {
		name       string
		connection string
		upgrade    string
		want       bool
	}{
		// The canonical handshake Codex sends.
		{"canonical", "Upgrade", "websocket", true},
		// Header values are case-insensitive per RFC 6455 §4.1, and clients
		// vary. Missing any of these means the tunnel hangs instead of
		// upgrading, so the match must not be case-sensitive.
		{"lowercase", "upgrade", "websocket", true},
		{"mixed case token", "Upgrade", "WebSocket", true},
		// Browsers and proxies routinely send "keep-alive, Upgrade".
		{"multi-value connection", "keep-alive, Upgrade", "websocket", true},
		// Plain HTTP requests must keep taking the normal MITM path.
		{"no upgrade headers", "", "", false},
		{"keep-alive only", "keep-alive", "", false},
		// Connection: Upgrade with a non-websocket protocol (e.g. h2c) is not
		// ours to relay as WebSocket frames.
		{"h2c upgrade", "Upgrade", "h2c", false},
		// Upgrade header without the Connection token is not a valid
		// handshake and must not be treated as one.
		{"upgrade without connection", "", "websocket", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "https://chatgpt.com/ws", nil)
			if tt.connection != "" {
				req.Header.Set("Connection", tt.connection)
			}
			if tt.upgrade != "" {
				req.Header.Set("Upgrade", tt.upgrade)
			}
			if got := isWebSocketUpgrade(req); got != tt.want {
				t.Errorf("isWebSocketUpgrade() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFrameRoundTrip(t *testing.T) {
	// Payload length is encoded three different ways depending on size
	// (7-bit, 16-bit extended, 64-bit extended). A codec that only handles
	// the small case corrupts every large message, so all three boundaries
	// are exercised here.
	tests := []struct {
		name    string
		opcode  byte
		payload []byte
		masked  bool
	}{
		{"empty", wsOpText, []byte{}, false},
		{"short text", wsOpText, []byte(`{"type":"hello"}`), false},
		{"7-bit max", wsOpBinary, bytes.Repeat([]byte("a"), 125), false},
		{"16-bit min", wsOpBinary, bytes.Repeat([]byte("b"), 126), false},
		{"16-bit max", wsOpBinary, bytes.Repeat([]byte("c"), 65535), false},
		{"64-bit min", wsOpBinary, bytes.Repeat([]byte("d"), 65536), false},
		// Client-to-server frames MUST be masked (RFC 6455 §5.3). Masking has
		// to survive the round trip or the origin reads garbage.
		{"masked short", wsOpText, []byte(`{"secret":"x"}`), true},
		{"masked 16-bit", wsOpBinary, bytes.Repeat([]byte("e"), 1000), true},
		{"masked empty", wsOpText, []byte{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			out := &wsFrame{fin: true, opcode: tt.opcode, masked: tt.masked, payload: tt.payload}
			if err := writeFrame(&buf, out); err != nil {
				t.Fatalf("writeFrame: %v", err)
			}

			got, err := readFrame(bufio.NewReader(&buf), wsMaxMessageBytes)
			if err != nil {
				t.Fatalf("readFrame: %v", err)
			}

			if got.opcode != tt.opcode {
				t.Errorf("opcode = %#x, want %#x", got.opcode, tt.opcode)
			}
			if !got.fin {
				t.Error("fin = false, want true")
			}
			if got.masked != tt.masked {
				t.Errorf("masked = %v, want %v", got.masked, tt.masked)
			}
			// readFrame must return the *unmasked* payload — callers inspect
			// plaintext, they should never see the on-wire masked bytes.
			if !bytes.Equal(got.payload, tt.payload) {
				t.Errorf("payload len = %d, want %d", len(got.payload), len(tt.payload))
			}
		})
	}
}

func TestWriteFrameMasksOnTheWire(t *testing.T) {
	// A masked frame must not carry its payload in clear on the wire, and the
	// mask key must be random per frame. Reusing a fixed key would leak the
	// plaintext via XOR of two frames.
	payload := bytes.Repeat([]byte("A"), 64)

	var a, b bytes.Buffer
	for _, buf := range []*bytes.Buffer{&a, &b} {
		if err := writeFrame(buf, &wsFrame{fin: true, opcode: wsOpText, masked: true, payload: payload}); err != nil {
			t.Fatalf("writeFrame: %v", err)
		}
	}

	if bytes.Contains(a.Bytes(), payload) {
		t.Error("masked frame leaked plaintext payload on the wire")
	}
	if bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two masked frames are byte-identical: mask key is not random")
	}
}

func TestReadFrameRejectsOversizedPayload(t *testing.T) {
	// The relay buffers a whole message to sanitize it. Without a cap, a
	// hostile or buggy peer can drive Guard out of memory by declaring a
	// 64-bit length, which would take the whole jail down.
	var buf bytes.Buffer
	buf.Write([]byte{0x82, 127}) // binary, FIN, 64-bit length
	buf.Write([]byte{0, 0, 0, 0, 0xFF, 0xFF, 0xFF, 0xFF})

	if _, err := readFrame(bufio.NewReader(&buf), wsMaxMessageBytes); err == nil {
		t.Fatal("readFrame accepted an oversized payload, want error")
	}
}

func TestReadFrameRejectsOversizedControlFrame(t *testing.T) {
	// RFC 6455 §5.5: control frames carry at most 125 bytes and must not be
	// fragmented. Relaying a malformed one would desync the stream.
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 126}) // ping, FIN, 16-bit length
	buf.Write([]byte{0x01, 0x00})
	buf.Write(bytes.Repeat([]byte("x"), 256))

	if _, err := readFrame(bufio.NewReader(&buf), wsMaxMessageBytes); err == nil {
		t.Fatal("readFrame accepted a 256-byte control frame, want error")
	}
}

func TestSanitizeFramePayloadScrubsSecrets(t *testing.T) {
	// The whole point of routing WebSocket through Guard rather than tunneling
	// it raw: a secret sent over a WS text frame must be scrubbed exactly like
	// one sent over a normal POST body.
	p := newTestProxy(t)
	body := `{"prompt":"deploy with sk-ant-api03-` + strings.Repeat("A", 80) + `"}`

	got, modified := p.sanitizeFramePayload([]byte(body), wsOpText, "chatgpt.com:443")
	if !modified {
		t.Fatal("sanitizeFramePayload did not modify a payload containing an API key")
	}
	if bytes.Contains(got, []byte("sk-ant-api03-")) {
		t.Error("sanitized payload still contains the raw API key")
	}
}

func TestSanitizeFramePayloadLeavesBinaryAlone(t *testing.T) {
	// Binary frames are not JSON. Running the JSON sanitizer over them would
	// corrupt the message without protecting anything.
	p := newTestProxy(t)
	raw := []byte{0x00, 0x01, 0x02, 0xFF, 0xFE}

	got, modified := p.sanitizeFramePayload(raw, wsOpBinary, "chatgpt.com:443")
	if modified {
		t.Error("sanitizeFramePayload modified a binary frame")
	}
	if !bytes.Equal(got, raw) {
		t.Error("binary frame payload was altered")
	}
}

// wsRelayFixture builds a reader over a sequence of frames as they would
// arrive on the wire.
func wsRelayFixture(t *testing.T, frames ...*wsFrame) *bufio.Reader {
	t.Helper()
	var buf bytes.Buffer
	for _, f := range frames {
		if err := writeFrame(&buf, f); err != nil {
			t.Fatalf("fixture writeFrame: %v", err)
		}
	}
	return bufio.NewReader(&buf)
}

// wsDrain reads every frame the relay produced.
func wsDrain(t *testing.T, b *bytes.Buffer) []*wsFrame {
	t.Helper()
	r := bufio.NewReader(b)
	var out []*wsFrame
	for {
		f, err := readFrame(r, wsMaxMessageBytes)
		if err != nil {
			return out
		}
		out = append(out, f)
	}
}

func newTestProxy(t *testing.T) *MITMProxy {
	t.Helper()
	audit, err := NewAuditLogger(filepath.Join(t.TempDir(), "audit.jsonl"), false)
	if err != nil {
		t.Fatalf("audit logger: %v", err)
	}
	return &MITMProxy{log: zerolog.New(io.Discard), audit: audit}
}

func TestRelayFramesSanitizesFragmentedMessage(t *testing.T) {
	// A secret split across two fragments is invisible to any per-frame scan.
	// The relay must reassemble the message before scanning, otherwise
	// fragmenting a payload is a trivial way to smuggle a key past Guard.
	secret := "sk-ant-api03-" + strings.Repeat("A", 80)
	head := `{"prompt":"` + secret[:20]
	tail := secret[20:] + `"}`

	src := wsRelayFixture(t,
		&wsFrame{fin: false, opcode: wsOpText, masked: true, payload: []byte(head)},
		&wsFrame{fin: true, opcode: wsOpContinuation, masked: true, payload: []byte(tail)},
	)

	var dst bytes.Buffer
	newTestProxy(t).relayFrames(src, &dst, false, "chatgpt.com:443")

	got := wsDrain(t, &dst)
	if len(got) != 1 {
		t.Fatalf("relay emitted %d frames, want 1 recomposed message", len(got))
	}
	if got[0].opcode != wsOpText || !got[0].fin {
		t.Errorf("recomposed frame = opcode %#x fin %v, want text/FIN", got[0].opcode, got[0].fin)
	}
	if bytes.Contains(got[0].payload, []byte("sk-ant-api03-")) {
		t.Error("secret split across fragments survived the relay")
	}
}

func TestRelayFramesForwardsInterleavedControlFrame(t *testing.T) {
	// RFC 6455 §5.4 allows a control frame between fragments. Buffering it
	// with the message would stall the peer's keepalive and drop the
	// connection — exactly the hang this whole change exists to remove.
	src := wsRelayFixture(t,
		&wsFrame{fin: false, opcode: wsOpText, masked: true, payload: []byte(`{"a":`)},
		&wsFrame{fin: true, opcode: wsOpPing, masked: true, payload: []byte("hb")},
		&wsFrame{fin: true, opcode: wsOpContinuation, masked: true, payload: []byte(`1}`)},
	)

	var dst bytes.Buffer
	newTestProxy(t).relayFrames(src, &dst, false, "chatgpt.com:443")

	got := wsDrain(t, &dst)
	if len(got) != 2 {
		t.Fatalf("relay emitted %d frames, want ping + recomposed message", len(got))
	}
	if got[0].opcode != wsOpPing || !bytes.Equal(got[0].payload, []byte("hb")) {
		t.Errorf("first frame = opcode %#x %q, want ping \"hb\" forwarded ahead of the message", got[0].opcode, got[0].payload)
	}
	if !bytes.Equal(got[1].payload, []byte(`{"a":1}`)) {
		t.Errorf("message = %q, want the two fragments joined", got[1].payload)
	}
}

func TestRelayFramesMasksTowardOrigin(t *testing.T) {
	// Client-to-server frames MUST be masked (RFC 6455 §5.3); servers drop
	// unmasked ones. Guard re-frames every message, so it owns this.
	src := wsRelayFixture(t, &wsFrame{fin: true, opcode: wsOpText, masked: true, payload: []byte(`{"x":1}`)})

	var dst bytes.Buffer
	newTestProxy(t).relayFrames(src, &dst, true, "chatgpt.com:443")

	if got := wsDrain(t, &dst); len(got) != 1 || !got[0].masked {
		t.Error("frame relayed toward the origin was not masked")
	}
}

func TestRelayFramesStopsOnClose(t *testing.T) {
	// The close frame must be forwarded so the peer tears down cleanly, and
	// the relay must then stop rather than block reading a dead connection.
	src := wsRelayFixture(t,
		&wsFrame{fin: true, opcode: wsOpClose, masked: true, payload: []byte{0x03, 0xE8}},
		&wsFrame{fin: true, opcode: wsOpText, masked: true, payload: []byte(`{"after":"close"}`)},
	)

	var dst bytes.Buffer
	newTestProxy(t).relayFrames(src, &dst, false, "chatgpt.com:443")

	got := wsDrain(t, &dst)
	if len(got) != 1 || got[0].opcode != wsOpClose {
		t.Fatalf("relay emitted %d frames, want only the close frame", len(got))
	}
}

func TestRelayFramesRejectsOrphanContinuation(t *testing.T) {
	// A continuation with no message in progress means the stream is desynced.
	// Continuing to relay from a desynced stream would forward attacker-framed
	// bytes as if Guard had inspected them.
	src := wsRelayFixture(t, &wsFrame{fin: true, opcode: wsOpContinuation, masked: true, payload: []byte("orphan")})

	var dst bytes.Buffer
	if err := newTestProxy(t).relayFrames(src, &dst, false, "chatgpt.com:443"); err == nil {
		t.Fatal("relayFrames accepted an orphan continuation frame, want error")
	}
}

// wsHalfConn pairs a scripted peer response with a buffer capturing what Guard
// sent that peer.
type wsHalfConn struct {
	io.Reader
	sent bytes.Buffer
}

func (c *wsHalfConn) Write(b []byte) (int, error) { return c.sent.Write(b) }

func TestRelayWebSocketForwardsHandshakeVerbatim(t *testing.T) {
	// This is the regression the whole change exists for. The old path sent
	// the upgrade through http.Client, which strips Connection and Upgrade as
	// hop-by-hop headers — so the origin saw a plain GET, never answered 101,
	// and Codex hung until it gave up and fell back to HTTPS. The handshake
	// must reach the origin byte-intact, Sec-WebSocket-Key included, because
	// the client verifies Sec-WebSocket-Accept against its own nonce.
	const clientKey = "dGhlIHNhbXBsZSBub25jZQ=="
	const originAccept = "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="

	raw := "GET /backend-api/codex HTTP/1.1\r\n" +
		"Host: chatgpt.com\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + clientKey + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Authorization: Bearer token-abc\r\n\r\n"

	req, err := http.ReadRequest(bufio.NewReader(strings.NewReader(raw)))
	if err != nil {
		t.Fatalf("fixture ReadRequest: %v", err)
	}

	upstream := &wsHalfConn{Reader: strings.NewReader(
		"HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\n" +
			"Connection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: " + originAccept + "\r\n\r\n",
	)}
	client := &wsHalfConn{Reader: strings.NewReader("")}

	err = newTestProxy(t).relayWebSocket(client, bufio.NewReader(client.Reader), upstream, req, "chatgpt.com:443")
	if err != nil {
		t.Fatalf("relayWebSocket: %v", err)
	}

	forwarded := upstream.sent.String()
	for _, want := range []string{
		"Upgrade: websocket",
		"Connection: Upgrade",
		"Sec-WebSocket-Key: " + clientKey,
		"Sec-WebSocket-Version: 13",
		"Authorization: Bearer token-abc",
	} {
		if !strings.Contains(forwarded, want) {
			t.Errorf("handshake forwarded to origin is missing %q\ngot:\n%s", want, forwarded)
		}
	}

	// req.Write would inject "User-Agent: Go-http-client/1.1" when the client
	// sent none, advertising Guard to the Cloudflare bot check that already
	// blocks it on the OpenAI hosts.
	if strings.Contains(forwarded, "Go-http-client") {
		t.Errorf("handshake leaked Go's default User-Agent to the origin\ngot:\n%s", forwarded)
	}

	// The client must receive the origin's own Accept value; recomputing or
	// dropping it makes the client reject the upgrade.
	got := client.sent.String()
	if !strings.HasPrefix(got, "HTTP/1.1 101 Switching Protocols\r\n") {
		t.Errorf("client response = %q, want a 101 status line", got)
	}
	if !strings.Contains(got, "Sec-WebSocket-Accept: "+originAccept) {
		t.Errorf("client response dropped the origin's Sec-WebSocket-Accept\ngot:\n%s", got)
	}
}

func TestRelayWebSocketPassesThroughRefusedUpgrade(t *testing.T) {
	// When the origin declines the upgrade the client must see the real
	// status, not a hang — the failure mode this change removes.
	raw := "GET /ws HTTP/1.1\r\nHost: chatgpt.com\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"
	req, _ := http.ReadRequest(bufio.NewReader(strings.NewReader(raw)))

	upstream := &wsHalfConn{Reader: strings.NewReader(
		"HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n",
	)}
	client := &wsHalfConn{Reader: strings.NewReader("")}

	if err := newTestProxy(t).relayWebSocket(client, bufio.NewReader(client.Reader), upstream, req, "chatgpt.com:443"); err != nil {
		t.Fatalf("relayWebSocket: %v", err)
	}

	if got := client.sent.String(); !strings.Contains(got, "403 Forbidden") {
		t.Errorf("client response = %q, want the origin's 403 passed through", got)
	}
}
