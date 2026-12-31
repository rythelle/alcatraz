package proxy

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"

	"github.com/alcatraz/alcatraz/internal/rules"
)

// WebSocket frame opcodes (RFC 6455 §5.2).
const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

// wsMaxMessageBytes caps how much of a single (possibly fragmented) message
// the relay will buffer in order to sanitize it. Guard has to hold a whole
// message in memory to scan it, so without a ceiling a peer declaring a 64-bit
// length would OOM the Guard container and take the jail's egress with it.
const wsMaxMessageBytes = 8 << 20 // 8 MiB

// wsMaxControlPayload is the hard limit RFC 6455 §5.5 puts on control frames.
const wsMaxControlPayload = 125

type wsFrame struct {
	fin     bool
	opcode  byte
	masked  bool
	payload []byte
}

// isControl reports whether the frame is a close/ping/pong. Control frames
// carry protocol state rather than application data, so the relay forwards
// them verbatim instead of buffering them into a message.
func (f *wsFrame) isControl() bool { return f.opcode&0x08 != 0 }

// isWebSocketUpgrade reports whether req is a WebSocket handshake. Both header
// checks matter: Upgrade names the protocol, and the Connection token is what
// makes it an upgrade request rather than a stray header. Values are matched
// case-insensitively (RFC 6455 §4.1) and Connection is comma-delimited, since
// "keep-alive, Upgrade" is common in the wild.
func isWebSocketUpgrade(req *http.Request) bool {
	if !strings.EqualFold(strings.TrimSpace(req.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, tok := range strings.Split(req.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
			return true
		}
	}
	return false
}

// wsMask applies the XOR mask in place. Masking is symmetric, so the same
// call both masks and unmasks.
func wsMask(b []byte, key [4]byte) {
	for i := range b {
		b[i] ^= key[i%4]
	}
}

// readFrame reads one frame and returns it with the payload already unmasked,
// so callers only ever handle plaintext. maxPayload bounds a single frame.
func readFrame(r *bufio.Reader, maxPayload int64) (*wsFrame, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}

	f := &wsFrame{
		fin:    hdr[0]&0x80 != 0,
		opcode: hdr[0] & 0x0F,
		masked: hdr[1]&0x80 != 0,
	}

	length := int64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return nil, err
		}
		length = int64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return nil, err
		}
		u := binary.BigEndian.Uint64(ext[:])
		if u > math.MaxInt64 {
			return nil, fmt.Errorf("websocket: payload length %d overflows int64", u)
		}
		length = int64(u)
	}

	if f.isControl() {
		if length > wsMaxControlPayload {
			return nil, fmt.Errorf("websocket: control frame payload %d exceeds %d bytes", length, wsMaxControlPayload)
		}
		if !f.fin {
			return nil, fmt.Errorf("websocket: control frame must not be fragmented")
		}
	}
	if length > maxPayload {
		return nil, fmt.Errorf("websocket: payload %d exceeds %d-byte cap", length, maxPayload)
	}

	var maskKey [4]byte
	if f.masked {
		if _, err := io.ReadFull(r, maskKey[:]); err != nil {
			return nil, err
		}
	}

	f.payload = make([]byte, length)
	if _, err := io.ReadFull(r, f.payload); err != nil {
		return nil, err
	}
	if f.masked {
		wsMask(f.payload, maskKey)
	}
	return f, nil
}

// writeFrame serializes f. When f.masked is set a fresh random key is drawn
// per frame — a fixed key would let anyone recover plaintext by XORing two
// captured frames.
func writeFrame(w io.Writer, f *wsFrame) error {
	b0 := f.opcode
	if f.fin {
		b0 |= 0x80
	}
	hdr := []byte{b0}

	var maskBit byte
	if f.masked {
		maskBit = 0x80
	}

	length := len(f.payload)
	switch {
	case length < 126:
		hdr = append(hdr, maskBit|byte(length))
	case length <= math.MaxUint16:
		hdr = append(hdr, maskBit|126)
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(length))
		hdr = append(hdr, ext[:]...)
	default:
		hdr = append(hdr, maskBit|127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(length))
		hdr = append(hdr, ext[:]...)
	}

	payload := f.payload
	if f.masked {
		var key [4]byte
		if _, err := rand.Read(key[:]); err != nil {
			return fmt.Errorf("websocket: mask key: %w", err)
		}
		hdr = append(hdr, key[:]...)
		// Copy before masking: the caller's buffer must not be mutated, and
		// the same payload may be written to both peers.
		masked := make([]byte, length)
		copy(masked, payload)
		wsMask(masked, key)
		payload = masked
	}

	if _, err := w.Write(hdr); err != nil {
		return err
	}
	if length == 0 {
		return nil
	}
	_, err := w.Write(payload)
	return err
}

// sanitizeFramePayload runs the same secret-scrubbing pipeline used for HTTP
// bodies over a WebSocket message. Only text frames are scanned: binary frames
// are not JSON, and running the sanitizer over them would corrupt the message
// without protecting anything.
func (p *MITMProxy) sanitizeFramePayload(payload []byte, opcode byte, host string) ([]byte, bool) {
	if opcode != wsOpText || len(payload) == 0 {
		return payload, false
	}

	var rs *rules.RuleSet
	if p.rules != nil {
		rs = p.rules.Current()
	}

	result := SanitizeJSONWithVault(string(payload), rs, p.vault, p.dryRun)
	if !result.Modified {
		return payload, false
	}
	p.logSanitize(host, "WEBSOCKET", "", result.Detections, len(payload))
	return []byte(result.Output), true
}

// wsHeaderSpelling maps Go's canonical header names back to the spelling
// RFC 6455 uses. Field names are case-insensitive per RFC 7230 §3.2, so a
// compliant peer accepts either, but origins and middleboxes are tested
// against the RFC spelling and some match it literally.
var wsHeaderSpelling = map[string]string{
	"Sec-Websocket-Key":        "Sec-WebSocket-Key",
	"Sec-Websocket-Version":    "Sec-WebSocket-Version",
	"Sec-Websocket-Protocol":   "Sec-WebSocket-Protocol",
	"Sec-Websocket-Extensions": "Sec-WebSocket-Extensions",
	"Sec-Websocket-Accept":     "Sec-WebSocket-Accept",
}

func wsHeaderName(canonical string) string {
	if rfc, ok := wsHeaderSpelling[canonical]; ok {
		return rfc
	}
	return canonical
}

// writeHandshakeRequest serializes the upgrade by hand rather than through
// req.Write, which would inject "User-Agent: Go-http-client/1.1" when the
// client sent none. Guard already fails Cloudflare's bot check in front of
// the OpenAI hosts (see mitmBypassHosts); advertising a Go HTTP client on the
// handshake would only make that worse.
func writeHandshakeRequest(w io.Writer, req *http.Request) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\n", req.Method, req.URL.RequestURI())
	fmt.Fprintf(&b, "Host: %s\r\n", req.Host)
	for k, vs := range req.Header {
		for _, v := range vs {
			fmt.Fprintf(&b, "%s: %s\r\n", wsHeaderName(k), v)
		}
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// relayFrames pumps one direction of a WebSocket conversation, scrubbing
// secrets on the way through.
//
// Messages are reassembled before scanning. A fragmented message is the
// obvious way to smuggle a key past a per-frame scanner — half the secret in
// one frame, half in the next — so the relay buffers until FIN and scans the
// whole thing, then re-emits it as a single unfragmented frame (legal per
// RFC 6455, and what the sanitizer needs anyway).
//
// maskOutbound follows RFC 6455 §5.3: frames heading to the origin must be
// masked, frames heading to the client must not.
func (p *MITMProxy) relayFrames(src *bufio.Reader, dst io.Writer, maskOutbound bool, host string) error {
	var (
		msg   []byte
		msgOp byte
		inMsg bool
	)

	for {
		f, err := readFrame(src, wsMaxMessageBytes)
		if err != nil {
			return err
		}

		// Control frames may be interleaved inside a fragmented message
		// (RFC 6455 §5.4) and carry keepalive state. Buffering them with the
		// message would stall the peer's heartbeat, so they go out at once.
		if f.isControl() {
			if err := writeFrame(dst, &wsFrame{fin: true, opcode: f.opcode, masked: maskOutbound, payload: f.payload}); err != nil {
				return err
			}
			if f.opcode == wsOpClose {
				return nil
			}
			continue
		}

		if f.opcode == wsOpContinuation {
			// A continuation with nothing in progress means the stream is
			// desynced. Relaying on would forward bytes Guard never framed
			// correctly, so fail instead of guessing.
			if !inMsg {
				return fmt.Errorf("websocket: continuation frame outside a message")
			}
		} else {
			if inMsg {
				return fmt.Errorf("websocket: opcode %#x started before the previous message finished", f.opcode)
			}
			inMsg, msgOp, msg = true, f.opcode, nil
		}

		if len(msg)+len(f.payload) > wsMaxMessageBytes {
			return fmt.Errorf("websocket: message exceeds %d-byte cap", wsMaxMessageBytes)
		}
		msg = append(msg, f.payload...)

		if !f.fin {
			continue
		}

		payload, _ := p.sanitizeFramePayload(msg, msgOp, host)
		if err := writeFrame(dst, &wsFrame{fin: true, opcode: msgOp, masked: maskOutbound, payload: payload}); err != nil {
			return err
		}
		inMsg, msg = false, nil
	}
}

// dialUpstreamTLS opens a TLS connection to host through Lighthouse, so the
// origin's whitelist check still happens. Unlike the pooled http.Client this
// hands back the raw connection, which is what a protocol upgrade needs.
func (p *MITMProxy) dialUpstreamTLS(host string) (net.Conn, error) {
	conn, err := net.Dial("tcp", p.upstream)
	if err != nil {
		return nil, fmt.Errorf("dial lighthouse: %w", err)
	}

	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("upstream CONNECT: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("upstream CONNECT: %s", resp.Status)
	}
	// Nothing may follow the CONNECT response: the TLS ClientHello is ours to
	// send. Buffered bytes here would be silently dropped by tls.Client.
	if br.Buffered() > 0 {
		conn.Close()
		return nil, fmt.Errorf("upstream CONNECT: %d unexpected bytes before TLS", br.Buffered())
	}

	hostname, _, err := net.SplitHostPort(host)
	if err != nil {
		hostname = host
	}

	tlsConn := tls.Client(conn, &tls.Config{ServerName: hostname, MinVersion: tls.VersionTLS12})
	if err := tlsConn.Handshake(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("upstream TLS handshake: %w", err)
	}
	return tlsConn, nil
}

// handleWebSocket completes a WebSocket upgrade through Guard and then relays
// frames in both directions with inspection.
//
// The handshake is forwarded verbatim rather than rebuilt: Sec-WebSocket-Key
// is a per-connection nonce and the origin's Sec-WebSocket-Accept is derived
// from it, so passing the client's own key through keeps the client able to
// verify the response. This is also why the upgrade cannot go through
// http.Client — Go strips Connection and Upgrade as hop-by-hop headers, so the
// origin never sees a handshake and never answers 101.
func (p *MITMProxy) handleWebSocket(clientConn io.ReadWriter, clientReader *bufio.Reader, req *http.Request, host string) error {
	upstream, err := p.dialUpstreamTLS(host)
	if err != nil {
		return err
	}
	defer upstream.Close()

	return p.relayWebSocket(clientConn, clientReader, upstream, req, host)
}

// relayWebSocket performs the upgrade over an already-connected upstream and
// then pumps both directions. Split from handleWebSocket so the handshake can
// be exercised without a TLS origin.
func (p *MITMProxy) relayWebSocket(clientConn io.ReadWriter, clientReader *bufio.Reader, upstream io.ReadWriter, req *http.Request, host string) error {
	if err := writeHandshakeRequest(upstream, req); err != nil {
		return fmt.Errorf("forward handshake: %w", err)
	}

	upReader := bufio.NewReader(upstream)
	resp, err := http.ReadResponse(upReader, req)
	if err != nil {
		return fmt.Errorf("read handshake response: %w", err)
	}

	if resp.StatusCode != http.StatusSwitchingProtocols {
		// The origin declined the upgrade. Pass its answer back unchanged so
		// the client sees the real reason instead of a hang.
		resp.Write(clientConn)
		resp.Body.Close()
		return nil
	}
	resp.Body.Close()

	// Write the 101 by hand: http.Response.Write would try to serialize a body
	// that does not exist for a protocol switch.
	var hdr strings.Builder
	hdr.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	for k, vs := range resp.Header {
		for _, v := range vs {
			fmt.Fprintf(&hdr, "%s: %s\r\n", wsHeaderName(k), v)
		}
	}
	hdr.WriteString("\r\n")
	if _, err := clientConn.Write([]byte(hdr.String())); err != nil {
		return err
	}

	p.log.Info().Str("host", host).Msg("WebSocket upgraded (inspected)")

	// Whichever side ends first tears the pair down: the deferred Close on the
	// upstream unblocks the origin-to-client pump, and handleHTTPS closing the
	// client connection unblocks the other.
	done := make(chan error, 2)
	go func() { done <- p.relayFrames(clientReader, upstream, true, host) }()
	go func() { done <- p.relayFrames(upReader, clientConn, false, host) }()
	<-done
	return nil
}
