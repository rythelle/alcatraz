package proxy

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A value with a quote, a backslash and a newline: restoring it raw inside
// JSON breaks the document, so it proves the escaping.
const trickyValue = "pa\"ss\\word\nline2"

func readAllSSE(v *Vault, stream string) string {
	out, _ := io.ReadAll(v.NewSSEDetokReader(&dribble{data: []byte(stream)}))
	return string(out)
}

// eventPayloads returns the JSON payload of every data line.
func eventPayloads(t *testing.T, stream string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(stream, "\n") {
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m); err != nil {
			t.Fatalf("event is not valid JSON after restore: %v\n%s", err, line)
		}
		out = append(out, m)
	}
	return out
}

func anthropicToolDelta(partial string) string {
	esc, _ := json.Marshal(partial)
	return "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":" + string(esc) + "}}\n\n"
}

func TestSSE_AnthropicToolInputRestoredAndEscaped(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize(trickyValue)
	args := `{"command": "echo ` + tok + `"}`

	var sb strings.Builder
	for _, part := range splitToken(args, 7) {
		sb.WriteString(anthropicToolDelta(part))
	}
	sb.WriteString("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":1}\n\n")

	var partial strings.Builder
	for _, ev := range eventPayloads(t, readAllSSE(v, sb.String())) {
		if d, ok := ev["delta"].(map[string]any); ok {
			partial.WriteString(d["partial_json"].(string))
		}
	}
	var input map[string]string
	if err := json.Unmarshal([]byte(partial.String()), &input); err != nil {
		t.Fatalf("reassembled tool input is not valid JSON: %v\n%s", err, partial.String())
	}
	if input["command"] != "echo "+trickyValue {
		t.Fatalf("tool input = %q", input["command"])
	}
}

func TestSSE_AnthropicThinkingRestored(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize("s3cr3t-value")
	var sb strings.Builder
	for _, part := range splitToken("using "+tok, 4) {
		esc, _ := json.Marshal(part)
		sb.WriteString("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":" + string(esc) + "}}\n\n")
	}
	sb.WriteString(evBlockStop)
	var got strings.Builder
	for _, ev := range eventPayloads(t, readAllSSE(v, sb.String())) {
		if d, ok := ev["delta"].(map[string]any); ok {
			got.WriteString(d["thinking"].(string))
		}
	}
	if got.String() != "using s3cr3t-value" {
		t.Fatalf("thinking = %q", got.String())
	}
}

func TestSSE_OpenAIResponsesFunctionArgs(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize(trickyValue)
	args := `{"cmd":"` + tok + `"}`
	var sb strings.Builder
	for _, part := range splitToken(args, 5) {
		esc, _ := json.Marshal(part)
		sb.WriteString("event: response.function_call_arguments.delta\ndata: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"fc_1\",\"output_index\":1,\"delta\":" + string(esc) + "}\n\n")
	}
	sb.WriteString("event: response.function_call_arguments.done\ndata: {\"type\":\"response.function_call_arguments.done\",\"item_id\":\"fc_1\"}\n\n")
	var got strings.Builder
	for _, ev := range eventPayloads(t, readAllSSE(v, sb.String())) {
		if ev["type"] == "response.function_call_arguments.delta" {
			got.WriteString(ev["delta"].(string))
		}
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(got.String()), &parsed); err != nil || parsed["cmd"] != trickyValue {
		t.Fatalf("arguments = %q (%v)", got.String(), err)
	}
}

func TestSSE_OpenAIChatToolCallArgs(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize("hunter2hunter2")
	args := `{"q":"` + tok + `"}`
	var sb strings.Builder
	for _, part := range splitToken(args, 4) {
		esc, _ := json.Marshal(part)
		sb.WriteString("data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":" + string(esc) + "}}]}}]}\n\n")
	}
	sb.WriteString(evDone)
	out := readAllSSE(v, sb.String())
	var got strings.Builder
	for _, ev := range eventPayloads(t, out) {
		ch := ev["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)
		tc := ch["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)
		got.WriteString(tc["arguments"].(string))
	}
	if got.String() != `{"q":"hunter2hunter2"}` {
		t.Fatalf("arguments = %q", got.String())
	}
}

func TestSSE_GeminiFunctionCallArgsRestoredInPlace(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize(trickyValue)
	stream := `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"run","args":{"command":"echo ` + tok + `"}}}]}}]}` + "\n\n"
	evs := eventPayloads(t, readAllSSE(v, stream))
	part := evs[0]["candidates"].([]any)[0].(map[string]any)["content"].(map[string]any)["parts"].([]any)[0].(map[string]any)
	args := part["functionCall"].(map[string]any)["args"].(map[string]any)
	if args["command"] != "echo "+trickyValue {
		t.Fatalf("gemini args = %q", args["command"])
	}
}

func TestSSE_TextAndToolChannelsDoNotMix(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize("abc-secret")
	parts := splitToken(tok, 2)
	var sb strings.Builder
	sb.WriteString(anthropicDelta("x " + parts[0]))
	sb.WriteString(anthropicToolDelta(`{"a":1}`))
	sb.WriteString(anthropicDelta(parts[1] + " y"))
	sb.WriteString(evBlockStop)
	var text strings.Builder
	for _, ev := range eventPayloads(t, readAllSSE(v, sb.String())) {
		if d, ok := ev["delta"].(map[string]any); ok && d["type"] == "text_delta" {
			text.WriteString(d["text"].(string))
		}
	}
	if text.String() != "x abc-secret y" {
		t.Fatalf("text channel corrupted by a tool delta in between: %q", text.String())
	}
}

// Non-streaming JSON: a value with a quote or newline restored raw made the
// body invalid JSON (and could inject fields).
func TestRestoreBody_JSONIsEscaped(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize(trickyValue)
	body := `{"content":[{"type":"text","text":"v=` + tok + `"},{"type":"tool_use","input":{"cmd":"` + tok + `"}}],"args":"{\"k\":\"` + tok + `\"}"}`
	out := restoreBody(v, body, "application/json")
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("restored body is not valid JSON: %v\n%s", err, out)
	}
	if m["content"].([]any)[0].(map[string]any)["text"] != "v="+trickyValue {
		t.Fatalf("text not restored: %s", out)
	}
	if m["content"].([]any)[1].(map[string]any)["input"].(map[string]any)["cmd"] != trickyValue {
		t.Fatalf("tool input not restored: %s", out)
	}
	var inner map[string]string
	if err := json.Unmarshal([]byte(m["args"].(string)), &inner); err != nil || inner["k"] != trickyValue {
		t.Fatalf("nested arguments not restored: %v %q", err, m["args"])
	}
	if got := restoreBody(v, "plain "+tok, "text/plain"); got != "plain "+trickyValue {
		t.Fatalf("plain body = %q", got)
	}
}

// A later pattern can tokenize a region that already holds a token; one
// substitution pass would leave the inner token in place.
func TestDetokenize_NestedTokens(t *testing.T) {
	v := NewVault(0)
	inner, _ := v.Tokenize("sk-ant-inner")
	outer, _ := v.Tokenize("token: " + inner)
	if got := v.Detokenize("x " + outer); got != "x token: sk-ant-inner" {
		t.Fatalf("nested restore = %q", got)
	}
}

// Text held back because it could start a token ("[") must come out before
// the block terminator, not after it.
func TestSSE_HeldBackTextFlushedBeforeTerminator(t *testing.T) {
	v := NewVault(0)
	stream := anthropicDelta("see [") + evBlockStop + evMsgStop
	out := readAllSSE(v, stream)
	stop := strings.Index(out, "content_block_stop")
	last := strings.LastIndex(out, `"text":"[`)
	if last < 0 || stop < 0 || last > stop {
		t.Fatalf("held-back text not flushed before the terminator:\n%s", out)
	}
}

func TestDetokenizeResponse_GzipFixedLengthIsSentAsIdentity(t *testing.T) {
	v := NewVault(0)
	tok, _ := v.Tokenize("value-1")
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(`{"text":"` + tok + `"}`))
	zw.Close()
	resp := &http.Response{Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(gz.Bytes())), ContentLength: int64(gz.Len())}
	resp.Header.Set("Content-Encoding", "gzip")
	resp.Header.Set("Content-Type", "application/json")
	p := &MITMProxy{vault: v}
	p.detokenizeResponse(resp, "api.anthropic.com")
	body, _ := io.ReadAll(resp.Body)
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("Content-Encoding kept on a decompressed body")
	}
	if string(body) != `{"text":"value-1"}` || resp.ContentLength != int64(len(body)) {
		t.Fatalf("body %q, length %d", body, resp.ContentLength)
	}
}

func TestSSE_UndelimitedStreamIsNotBufferedForever(t *testing.T) {
	v := NewVault(0)
	big := strings.Repeat("x", maxSSEEvent+1024)
	r := v.NewSSEDetokReader(io.NopCloser(io.MultiReader(strings.NewReader(big), blockingReader{})))
	buf := make([]byte, 1024)
	n, err := r.Read(buf)
	if n == 0 || err != nil {
		t.Fatalf("no output before the delimiter: n=%d err=%v", n, err)
	}
}

// blockingReader stands in for a stream that stays open: it fails the test
// harness quickly instead of blocking forever.
type blockingReader struct{}

func (blockingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
