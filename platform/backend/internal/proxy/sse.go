package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

// SSE-aware detokenization.
//
// The plain byte-level detokenizer (detokReader) cannot restore a token the
// model echoes because a streaming response splits that token across several
// SSE events — "[[", "ALCZ", "-9f…", each inside its own `data: {…"text":"…"}`
// event, with JSON/SSE framing in between. A byte regex on the wire never sees
// the whole token.
//
// sseDetok reassembles each delta stream ACROSS events: it pulls the fragment
// out of each delta event, feeds it through a text-level detokenizer that holds
// back only a trailing run that could still become a token, restores any
// complete token, and re-emits the (possibly shorter or expanded) fragment in
// place — keeping every other field and the event framing intact.
//
// Model text, thinking and tool-call arguments are separate streams
// ("channels"), each with its own held-back text. Tool-call arguments are a
// JSON document streamed as a string, so a value restored there is escaped
// twice: once for the arguments' own JSON, once for the event's. Held-back text
// is flushed before a block/message terminator and at EOF, so nothing is ever
// dropped. Any other event that carries a whole token (Gemini's functionCall
// args, for instance) is restored in place through its JSON.
type sseDetok struct {
	src      io.ReadCloser
	vault    *Vault
	in       bytes.Buffer // raw bytes not yet split into whole events
	out      bytes.Buffer // rewritten bytes ready to emit
	channels map[string]*sseChannel
	order    []string // channel keys in first-seen order, for flushing
	eof      bool
}

// sseChannel is one delta stream: its held-back text and the framing of its
// last event, reused to emit that text on flush.
type sseChannel struct {
	pending string
	tmplPre []byte
	tmplSuf []byte
	// nested: fragments are pieces of a JSON document (tool arguments), so a
	// restored value is JSON-escaped before the event-level escape.
	nested bool
}

// maxSSEEvent caps how much of one event is buffered while waiting for its
// delimiter.
const maxSSEEvent = 8 << 20

// NewSSEDetokReader wraps a decompressed text/event-stream body so vault tokens
// the model echoed — even split across SSE deltas — are restored before the
// AI CLI reads them.
func (v *Vault) NewSSEDetokReader(src io.ReadCloser) io.ReadCloser {
	return &sseDetok{src: src, vault: v, channels: map[string]*sseChannel{}}
}

func (r *sseDetok) Read(p []byte) (int, error) {
	for r.out.Len() == 0 && !r.eof {
		buf := make([]byte, 32*1024)
		n, err := r.src.Read(buf)
		if n > 0 {
			r.in.Write(buf[:n])
			r.process(false)
		}
		if err == io.EOF {
			r.eof = true
			r.process(true)
		} else if err != nil {
			if r.out.Len() == 0 {
				return 0, err
			}
			break
		}
	}
	if r.out.Len() > 0 {
		return r.out.Read(p)
	}
	if r.eof {
		return 0, io.EOF
	}
	return 0, nil
}

func (r *sseDetok) Close() error { return r.src.Close() }

// process consumes every complete event currently buffered. On final it also
// handles a trailing event with no delimiter and flushes any held-back text.
func (r *sseDetok) process(final bool) {
	data := r.in.Bytes()
	consumed := 0
	for {
		end, ok := nextEventBoundary(data[consumed:])
		if !ok {
			break
		}
		r.out.Write(r.handleEvent(data[consumed : consumed+end]))
		consumed += end
	}
	rem := append([]byte(nil), data[consumed:]...)
	r.in.Reset()
	r.in.Write(rem)

	// A stream that never sends an event delimiter would grow the buffer
	// without bound; past the cap, pass the bytes through as they are.
	if !final && r.in.Len() > maxSSEEvent {
		r.out.Write(r.flushAll())
		r.out.Write(r.in.Bytes())
		r.in.Reset()
	}

	if final {
		if r.in.Len() > 0 {
			r.out.Write(r.handleEvent(r.in.Bytes()))
			r.in.Reset()
		}
		r.out.Write(r.flushAll())
	}
}

// handleEvent rewrites one SSE event (including its trailing delimiter).
// Deltas get their fragment reassembled/detokenized; a terminator first
// flushes any held-back text so each block is complete; any other event with
// a whole token in it is restored through its JSON.
func (r *sseDetok) handleEvent(ev []byte) []byte {
	d, ok := findDelta(ev)
	if !ok {
		var prefix []byte
		if isTerminator(ev) {
			prefix = r.flushAll()
		}
		if vaultTokenRe.Match(ev) {
			ev = r.vault.detokenizeEventData(ev)
		}
		return append(prefix, ev...)
	}

	ch := r.channels[d.key]
	if ch == nil {
		ch = &sseChannel{nested: d.nested}
		r.channels[d.key] = ch
		r.order = append(r.order, d.key)
	}
	frag := jsonUnescapeInner(string(ev[d.start:d.end]))
	safe := r.push(ch, frag)

	ch.tmplPre = append(ch.tmplPre[:0], ev[:d.start]...)
	ch.tmplSuf = append(ch.tmplSuf[:0], ev[d.end:]...)

	newEsc := jsonEscapeInner(safe)
	out := make([]byte, 0, d.start+len(newEsc)+len(ev)-d.end)
	out = append(out, ev[:d.start]...)
	out = append(out, newEsc...)
	out = append(out, ev[d.end:]...)
	return out
}

func (r *sseDetok) restore(ch *sseChannel, s string) string {
	if ch.nested {
		return r.vault.DetokenizeEscaped(s)
	}
	return r.vault.Detokenize(s)
}

// push appends a fragment, restores complete tokens in the assembled text,
// and returns the part safe to emit now, holding back a suffix that could still
// grow into a token. Tokens hold no characters JSON escapes, so the suffix
// check works on nested fragments too.
func (r *sseDetok) push(ch *sseChannel, frag string) string {
	ch.pending += frag
	det := r.restore(ch, ch.pending)
	keep := incompleteTokenSuffix(det)
	safe := det[:len(det)-keep]
	ch.pending = det[len(det)-keep:]
	return safe
}

// flushAll emits every channel's held-back text as a synthetic copy of that
// channel's last event (same framing/fields, replaced text).
func (r *sseDetok) flushAll() []byte {
	var out []byte
	for _, key := range r.order {
		ch := r.channels[key]
		if ch.pending == "" {
			continue
		}
		esc := jsonEscapeInner(r.restore(ch, ch.pending))
		ch.pending = ""
		out = append(out, ch.tmplPre...)
		out = append(out, esc...)
		out = append(out, ch.tmplSuf...)
	}
	return out
}

// detokenizeEventData restores whole tokens in the data lines of one event.
// A JSON payload is rewritten string by string, so a restored value is escaped
// for wherever it sits, nested JSON included; anything else is restored as is.
func (v *Vault) detokenizeEventData(ev []byte) []byte {
	lines := bytes.SplitAfter(ev, []byte("\n"))
	for i, line := range lines {
		body := bytes.TrimRight(line, "\r\n")
		eol := line[len(body):]
		if !bytes.HasPrefix(body, []byte("data:")) || !vaultTokenRe.Match(body) {
			continue
		}
		payload := body[len("data:"):]
		lead := ""
		if bytes.HasPrefix(payload, []byte(" ")) {
			lead, payload = " ", payload[1:]
		}
		restored, err := v.DetokenizeJSON(string(payload))
		if err != nil {
			restored = v.Detokenize(string(payload))
		}
		lines[i] = []byte("data:" + lead + restored + string(eol))
	}
	return bytes.Join(lines, nil)
}

// ── helpers ──────────────────────────────────────────────────────────────────

// nextEventBoundary returns the index just past the first SSE event delimiter
// (a blank line, either "\n\n" or "\r\n\r\n"), or ok=false if none yet.
func nextEventBoundary(b []byte) (int, bool) {
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\n':
			if i+1 < len(b) && b[i+1] == '\n' {
				return i + 2, true
			}
		case '\r':
			if i+3 < len(b) && b[i+1] == '\n' && b[i+2] == '\r' && b[i+3] == '\n' {
				return i + 4, true
			}
		}
	}
	return 0, false
}

// sseDelta is the streamed fragment inside one delta event.
type sseDelta struct {
	start, end int    // span of the still-escaped string contents
	key        string // channel the fragment belongs to
	nested     bool   // fragment is part of a JSON document (tool arguments)
}

// findDelta locates the streamed fragment of a delta event. It keys off a
// provider-specific discriminator, matched with its quotes so text inside a
// string (where quotes are escaped) can't fake it, and never rewrites any
// other field.
func findDelta(ev []byte) (sseDelta, bool) {
	type kind struct {
		typ, field, channel string
		nested              bool
	}
	// Anthropic content_block_delta, then OpenAI Responses API events.
	for _, k := range []kind{
		{"input_json_delta", "partial_json", "a:tool", true},
		{"thinking_delta", "thinking", "a:think", false},
		{"text_delta", "text", "a:text", false},
		{"response.function_call_arguments.delta", "delta", "o:args", true},
		{"response.output_text.delta", "delta", "o:text", false},
		{"response.reasoning_summary_text.delta", "delta", "o:reason", false},
		{"response.reasoning_text.delta", "delta", "o:reason", false},
	} {
		if !hasJSONPair(ev, "type", k.typ) {
			continue
		}
		s, e, ok := jsonStringSpan(ev, k.field)
		if !ok {
			return sseDelta{}, false
		}
		id := jsonScalar(ev, "index")
		if k.channel[0] == 'o' {
			id = jsonScalar(ev, "item_id") + "/" + jsonScalar(ev, "output_index")
		}
		return sseDelta{s, e, k.channel + ":" + id, k.nested}, true
	}
	switch {
	case bytes.Contains(ev, []byte(`"choices"`)): // OpenAI Chat Completions
		if i := bytes.Index(ev, []byte(`"tool_calls"`)); i >= 0 {
			if s, e, ok := jsonStringSpan(ev[i:], "arguments"); ok {
				return sseDelta{i + s, i + e, "c:tool:" + jsonScalar(ev[i:], "index"), true}, true
			}
			return sseDelta{}, false
		}
		if s, e, ok := jsonStringSpan(ev, "content"); ok {
			return sseDelta{s, e, "c:text", false}, true
		}
	case bytes.Contains(ev, []byte(`"parts"`)): // Gemini
		if s, e, ok := jsonStringSpan(ev, "text"); ok {
			return sseDelta{s, e, "g:text", false}, true
		}
	}
	return sseDelta{}, false
}

// findTextValue returns the span of an event's streamed fragment.
func findTextValue(ev []byte) (start, end int, ok bool) {
	d, ok := findDelta(ev)
	return d.start, d.end, ok
}

// jsonKeyValue returns the index just past `"key"`, optional spaces, a colon
// and optional spaces, i.e. the first byte of the value; -1 when absent.
func jsonKeyValue(ev []byte, key string) int {
	pat := []byte(`"` + key + `"`)
	from := 0
	for {
		i := bytes.Index(ev[from:], pat)
		if i < 0 {
			return -1
		}
		j := from + i + len(pat)
		for j < len(ev) && (ev[j] == ' ' || ev[j] == '\t') {
			j++
		}
		if j < len(ev) && ev[j] == ':' {
			j++
			for j < len(ev) && (ev[j] == ' ' || ev[j] == '\t') {
				j++
			}
			return j
		}
		from = from + i + 1
	}
}

// hasJSONPair reports whether ev holds "key": "value" exactly.
func hasJSONPair(ev []byte, key, value string) bool {
	from := 0
	for {
		j := jsonKeyValue(ev[from:], key)
		if j < 0 {
			return false
		}
		j += from
		if bytes.HasPrefix(ev[j:], []byte(`"`+value+`"`)) {
			return true
		}
		from = j
	}
}

// jsonStringSpan finds key and returns the span of the JSON-escaped string
// contents of its value, up to the matching unescaped closing quote.
func jsonStringSpan(ev []byte, key string) (start, end int, ok bool) {
	j := jsonKeyValue(ev, key)
	if j < 0 || j >= len(ev) || ev[j] != '"' {
		return 0, 0, false
	}
	j++
	for k := j; k < len(ev); k++ {
		if ev[k] == '\\' {
			k++
			continue
		}
		if ev[k] == '"' {
			return j, k, true
		}
	}
	return 0, 0, false
}

// jsonScalar returns the raw text of key's number or string value ("" when
// absent), used only to tell channels apart.
func jsonScalar(ev []byte, key string) string {
	j := jsonKeyValue(ev, key)
	if j < 0 {
		return ""
	}
	if j < len(ev) && ev[j] == '"' {
		if s, e, ok := jsonStringSpan(ev, key); ok {
			return string(ev[s:e])
		}
		return ""
	}
	k := j
	for k < len(ev) && strings.IndexByte("0123456789-", ev[k]) >= 0 {
		k++
	}
	return string(ev[j:k])
}

// isTerminator reports whether an event ends a content block or the message, at
// which point held-back text must be flushed.
func isTerminator(ev []byte) bool {
	return bytes.Contains(ev, []byte("content_block_stop")) ||
		bytes.Contains(ev, []byte("message_stop")) ||
		bytes.Contains(ev, []byte("[DONE]")) ||
		bytes.Contains(ev, []byte(`"finish_reason":"`)) ||
		bytes.Contains(ev, []byte("finishReason")) ||
		bytes.Contains(ev, []byte(".done\"")) ||
		bytes.Contains(ev, []byte("response.completed"))
}

// incompleteTokenSuffix returns the length of the longest suffix of s that is a
// proper (incomplete) prefix of a vault token — the run to hold back so a token
// split across events is not emitted half-formed.
func incompleteTokenSuffix(s string) int {
	max := vaultTokenLen - 1
	if max > len(s) {
		max = len(s)
	}
	for l := max; l >= 1; l-- {
		if isTokenPrefix(s[len(s)-l:]) {
			return l
		}
	}
	return 0
}

// isTokenPrefix reports whether s matches the leading characters of a vault
// token and is shorter than a full one.
func isTokenPrefix(s string) bool {
	if len(s) >= vaultTokenLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !tokenCharOK(i, s[i]) {
			return false
		}
	}
	return true
}

func tokenCharOK(pos int, c byte) bool {
	switch {
	case pos <= 1:
		return c == '['
	case pos == 2:
		return c == 'A'
	case pos == 3:
		return c == 'L'
	case pos == 4:
		return c == 'C'
	case pos == 5:
		return c == 'Z'
	case pos == 6:
		return c == '-'
	case pos >= 7 && pos <= 22:
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
	case pos == 23:
		return c == ']'
	}
	return false
}

func jsonUnescapeInner(esc string) string {
	var s string
	if err := json.Unmarshal([]byte(`"`+esc+`"`), &s); err != nil {
		return esc
	}
	return s
}

func jsonEscapeInner(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // don't turn < > & into \u00xx — keep bytes minimal
	if err := enc.Encode(s); err != nil {
		return s
	}
	b := bytes.TrimRight(buf.Bytes(), "\n")
	if len(b) < 2 {
		return s
	}
	return string(b[1 : len(b)-1])
}
