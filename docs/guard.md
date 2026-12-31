# Guard

Every JSON request the AI tools send upstream passes through a MITM proxy that redacts
secrets and PII **before** they reach the provider. The built-in coverage is on by
default and needs no configuration. On top of that, a single file on the host lets you
add your own redactions, hide proprietary code and tune how sensitive it is.

**Built-in coverage (roughly 100 categories, always on):** API keys and tokens, cloud
credentials, SSH and PGP private keys, database URLs, emails, credit cards, and
national ID or document numbers. The high-value document and card patterns are
**checksum-validated**: Luhn for cards, Canada's SIN and IMEI; mod-11 for Brazil's
CPF, CNPJ and PIS and Portugal's NIF; mod-97 for IBAN; the Dutch 11-test for BSN; the
Spanish DNI control letter; and Verhoeff for India's Aadhaar. Only structurally valid
numbers get redacted, so random look-alikes are left alone.

**Anti-evasion (always on).** Detection also catches data rewritten to slip past the
literal patterns: base64 and hex encoding (including one nested layer), digits split
by separators or zero-width characters, full-width and non-ASCII digits, and reversed
digit strings. The same checksums still apply, so fake data still passes through. The
one thing a stateless proxy can't catch is a value split across *separate* requests.

**Reversible tokenization (on by default).** Rather than destroying a value with a
`[REDACTED]` marker, Guard swaps it for an opaque token and keeps the mapping in memory
**inside the container**. The provider only ever sees the token. When the model echoes
it back, Guard restores the real value on the response path (gzip gets decompressed and
the text is reassembled across SSE deltas) before the AI CLI reads it. So redaction
stops breaking workflows that need the value, and nothing sensitive ever leaves the
box. Set `ALCATRAZ_VAULT=0` to fall back to destructive markers. The `allow` list is
unchanged, and it's still the opt-out for values that may legitimately leave in
cleartext.

## Configuration: `~/.alcatraz/guard-rules.yml`

Your custom rules live in `~/.alcatraz/guard-rules.yml`. The file is mounted
**read-only into the backend** and hot-reloaded within about a second of saving. It is
**never** mounted into the sandbox, so your list of secrets never travels with your
code. If the YAML fails to parse, the backend keeps the last valid version and logs the
problem, so protection is never dropped. If it is already broken when Guard starts, there
is no valid version to keep: Guard refuses JSON requests with a 415 until you fix the file.

The file is created for you on first use. Edit it directly, or manage it from the CLI:

```bash
alcatraz guard add --name formula --literal "k = 1.4423" --replace "[FORMULA]"
alcatraz guard add --name acme --regex 'AcmeAlgo(V[0-9]+)?'
alcatraz guard list                 # show custom rules (values masked)
alcatraz guard mode strict          # balanced (default) | strict
alcatraz guard test "my CPF is 529.982.247-25"   # run text through the live engine
alcatraz guard status               # rule count, mode, backend reload state
alcatraz guard audit                # summary of what has been redacted (values never shown)
```

You can also use the Guard screen in the TUI: press `g` from the main menu.

**The file has four sections.**

**1. `redact`, your own rules** for hiding proprietary code, constants and internal names.

Each rule needs a `name` and exactly one of `literal` (an exact string match) or `regex` (Go RE2 syntax):

```yaml
redact:
  - name: proprietary-formula
    literal: "correction_factor = 1.4423"
    replace: "[PROPRIETARY_FORMULA]"
  
  - name: acme-algorithm
    regex: 'AcmeAlgo(V[0-9]+)?'
    replace: "[INTERNAL_ALGORITHM]"
  
  - name: customer-ids
    regex: 'customer_id["\']?\s*[:=]\s*["\']?([A-Z]{3}[0-9]{6})'
    replace: "[CUSTOMER_ID]"
```

Leave out `replace` and it defaults to `[REDACTED_BY_ALCATRAZ_CUSTOM]`.

**2. `allow`, values that should never be redacted.**

Handy for structurally valid fake data in test fixtures that would otherwise trip a built-in pattern:

```yaml
allow:
  - "111.444.777-35"              # fake Brazilian CPF (would trip the built-in pattern)
  - "4111 1111 1111 1111"         # fake credit card (would trip the Luhn validator)
  - "test.user@example.com"       # test fixture email to never redact
```

Only exact matches work here. No regex.

**3. `markers`, for hiding code inline** so it stays in the sandbox but never reaches the provider.

Wrap a block of code between the start and end markers. It gets replaced before the payload goes upstream, but still runs normally inside the container:

```yaml
markers:
  enabled: true
  start: "alcatraz:hide-start"
  end: "alcatraz:hide-end"
  replace: "[CODE_HIDDEN_BY_ALCATRAZ]"
```

In your code, using any comment style:

```python
# alcatraz:hide-start
SECRET_API_KEY = "sk-super-secret-key-12345"
INTERNAL_FORMULA = 42 * 1.4423
# alcatraz:hide-end
result = INTERNAL_FORMULA * input_value
```

The block shows up as `[CODE_HIDDEN_BY_ALCATRAZ]` in the prompt sent to the AI provider, but runs normally in the sandbox. **An unclosed start marker fails closed**, meaning everything from the marker to the end of the value gets redacted. So does an end marker with no start before it, which is what a partial read that begins inside the block looks like: everything from the start of the value to that marker is redacted. A search that prints single lines from inside a block (`grep`, for instance) shows no marker at all, so markers can't cover it; use a `redact` rule for values that must never leave.

**4. `mode`, the sensitivity level.**

- `balanced` (the default) redacts well-structured secrets such as API keys and checksum-valid cards and documents, plus the anti-evasion transforms
- `strict` also redacts context-free look-alikes such as bare SSNs, Mercosul plates and hyphenated CEPs, at the cost of more false positives

```yaml
mode: balanced
```

Change it from the CLI with `alcatraz guard mode strict`, or press `m` in the TUI Guard screen.

## A full `~/.alcatraz/guard-rules.yml`

```yaml
redact:
  - name: datadog-key
    regex: 'dd_trace_id["\']?\s*[:=]\s*["\']?[a-f0-9]{32}'
    replace: "[DATADOG_KEY]"
  
  - name: internal-endpoint
    literal: "https://internal.acme.local/api"
    replace: "[INTERNAL_ENDPOINT]"

allow:
  - "529.982.247-25"  # fake CPF for testing

markers:
  enabled: true
  start: "alcatraz:hide-start"
  end: "alcatraz:hide-end"
  replace: "[CODE_HIDDEN]"

mode: balanced
```

## Mock data: test values that pass through

AIs love to invent realistic fixtures: a checksum-valid CPF, a Luhn-valid card. Guard
redacts those, and the test the AI just wrote breaks for no visible reason. So Guard
always lets three sets of **exact literals** through (never regexes, which would open a
predictable bypass):

- a **built-in pack** of publicly documented test data: brand test cards
  (`4111111111111111`, `5555555555554444`, …), a few widely published checksum-valid
  CPFs/CNPJs, RFC 2606 emails (`user@example.com`), reserved fictitious phones and
  test-shaped keys ([`pack.yml`](../platform/backend/internal/mocks/pack.yml));
- each mounted project's **`.alcatraz/mocks.yml`**, committed in the repo so the whole
  team shares it:
  ```yaml
  mocks:
    cpf:   ["529.982.247-25"]
    email: ["qa.team@example.org"]
  ```
- the global `allow:` list in `guard-rules.yml`.

Every AI session is told the effective list for its project at start, with the rule to
use only those values in mocks, fixtures and tests. Need another one?

```bash
alcatraz guard allow "529.982.247-25" --type cpf   # current project's mocks.yml
alcatraz guard allow "x@corp.com" --global         # guard-rules.yml
alcatraz guard mocks                               # effective list, by origin
alcatraz guard mocks --approve                     # review and approve PENDING project values
```

Only add **fictitious** values: once allowed, a value is no longer protected, in every
project (the proxy can't tell which project a request comes from, so it allows the union).
Edits to `mocks.yml` are picked up within a few seconds; a broken file is skipped, which
means more redaction, never less.

A project's `mocks.yml` sits in a repository the sandbox can write to, so a cloned repo or
an agent could edit it. The Guard therefore keeps a value from it only when it would redact
that **exact value on its own, as one piece**: a complete card, CPF, CNPJ, email, phone or
key. Fragments (`-`, `@`, `sk-ant-`), context words (`password=`, `Bearer`) and anything
shorter are ignored and logged. Mock values also only pass as a **whole word**: never as
part of a longer number, address or key. Anything else goes in the global list, which
only the host can edit.

That shape check alone can't tell a fictitious key from a real one, so project values also
need **host approval**: the Guard honors a value only if its SHA-256 is listed in
`~/.alcatraz/mock-approvals`, a host file mounted read-only into the Guard and never into
the sandbox. `guard allow` approves the value it writes. Anything that lands in
`mocks.yml` another way (an agent copying a key out of `.env`, a teammate's commit after
`git pull`) shows as **PENDING** in `guard mocks` and stays redacted until you approve it,
one value at a time, with `guard mocks --approve`. Sessions may still list a pending value
to the AI; the Guard just keeps redacting it.

## What Guard does and doesn't do

**✅ What it covers:**
- JSON request bodies, meaning the prompts and payloads sent to AI providers
- Every proxied host (Claude, Gemini, OpenAI, GitHub and the rest)
- Inline code markers, custom rules, and the anti-evasion transforms (base64, hex, split, reversed)
- Provider responses, but only to **restore** vault tokens. They are never redacted

**❌ What it doesn't cover:**
- Request and response headers, so auth headers like `x-api-key` are never broken
- Non-JSON uploads such as npm tarballs and binary blobs
- Files or code you run entirely inside the sandbox
- A value split across *separate* requests, since a stateless proxy has nothing to correlate

Guard is a best-effort content filter, not a hard egress control. See [Security layers](security.md#security-layers) for the full defense-in-depth picture.

> **Tip:** run `alcatraz guard test "your text here"` to check whether something will be redacted before it reaches the provider.

## Token usage report (`alcatraz stats`)

Guard sits on the wire between every AI CLI and its provider, so it also meters token
usage. No cooperation from the CLIs is needed, and it works the same for Claude Code,
Gemini, Codex and opencode:

```bash
alcatraz stats
```

```
DATE        MODEL                  REQS       INPUT      OUTPUT  CACHE READ  CACHE WRITE
2026-07-04  claude-sonnet-4-5        42       81.3k       12.4k        1.2M        18.9k
2026-07-04  gemini-2.5-flash          5        10.2k        3.1k          0            0
TOTAL                                47       91.5k       15.5k        1.2M        18.9k
```

The `usage` fields from each response (in Anthropic, OpenAI or Gemini format) get
recorded to `stats.jsonl` in the audit volume and aggregated per day and model. **Only
token counts are reported.** They're parsed verbatim from the provider's own response,
so they're exact. There's deliberately no dollar figure: only the provider can price a
request accurately, given live pricing, volume and batch discounts, and per-provider
cache multipliers. Response bodies are scanned in transit and never stored.
