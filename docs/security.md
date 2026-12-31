# Security

## Architecture

```
Host
 └── isolated-network (bridge 172.30.0.0/16)
      ├── lighthouse    (Squid, port 3128)
      ├── guard   (Go binary)
      │    └── :8080  Guard: MITM secret redaction
      └── alcatraz           (sandbox container)
           ├── /workspace/projects/<name>   <- active project, rw
           ├── /workspace/projects/<name>   <- PROJECT_PATHS entries, rw
           └── http_proxy -> guard:8080
```

The sandbox has **no route to the internet**. It lives on an `internal: true` Docker network. Its only path out is Guard, which scrubs secrets from JSON request bodies, and then Lighthouse, which blocks non-whitelisted domains. Lighthouse is the sole container bridged to the outside. Because the boundary is enforced at the network layer, it holds even against code that tries to ignore the proxy. See [Security layers](#security-layers) for details.

## Allowed domains

`github.com`, `githubusercontent.com`, `npmjs.com`, `npmjs.org`, `archive.ubuntu.com`, `security.ubuntu.com`, `docs.aws.amazon.com`, `awscli.amazonaws.com`, `claude.ai`, `claude.com`, `claudecode.com`, `claudeusercontent.com`, `anthropic.com`, `openai.com`, `chatgpt.com`, `oaiusercontent.com`, `statsigapi.net`, `opencode.ai`, `models.dev`, and from Google only the Gemini hosts (`generativelanguage`, `cloudcode-pa`, `oauth2`, `www` and `aiplatform`, plus regional `*-aiplatform`, all under `googleapis.com`)

`storage.googleapis.com` and `sentry.io` are deliberately left out: anyone can create a bucket or a Sentry project, so either would be a drop box for stolen data. HTTPS tunnels are allowed to port 443 only.

Plus `ALCATRAZ_GITLAB_HOST`, but only while `ALCATRAZ_GIT_TOKEN_GITLAB` is set (see [Git identity and repo tokens](configuration.md#git-identity-and-repo-tokens)).

Lighthouse (Squid) also explicitly blocks known DNS-over-HTTPS endpoints, to stop tools from resolving DNS out-of-band, along with the `PUT`, `DELETE` and `PATCH` methods on plain-HTTP requests. To add a domain, edit `squid.d/00-base.conf` and rebuild with `alcatraz build`, since the allowlist is baked into the Lighthouse image.

## Security layers

| Layer        | Mechanism                                                                              |
| ------------ | -------------------------------------------------------------------------------------- |
| Network      | Sandbox on an **internal-only** Docker network with no route out. All egress forced through Guard and Lighthouse (allowlist). DoH blocked |
| Filesystem   | Root FS `read_only: true`. Only `/workspace` and a few tmpfs mounts are writable        |
| User         | Runs as `uid 1000` (`alcatraz_runner`), `no-new-privileges: true`                      |
| Capabilities | `cap_drop: ALL`, then adds back only `CHOWN`, `SETUID`, `SETGID`, `KILL`               |
| Syscalls     | **Default-deny** seccomp profile: only an explicit allowlist gets through. `ptrace`, `mount`, `BPF`, `io_uring`, `perf_event_open`, kernel modules, namespaces and so on are blocked |
| Resources    | 1.5 CPUs, 4 GB RAM, swap disabled, `pids_limit` 2048, 5-minute command timeout          |

> **How the network boundary works.** The sandbox and the backend sit on a Docker network
> marked `internal: true`, which has **no route to the internet**. Lighthouse is the only
> container attached to a second, external-facing network, so the *only* way out is
> sandbox → Guard (MITM redaction) → Lighthouse (domain allowlist). Lighthouse accepts
> clients from Guard's fixed address only, so pointing a tool straight at
> `lighthouse:3128` to skip the redaction is refused too. Ignoring the proxy
> with `curl --noproxy '*'` or a raw TCP socket to an IP has nowhere to route and fails,
> and raw packet sockets are blocked on top of that, since `NET_RAW` is dropped. This is
> enforced at the **network layer**, not merely via `http_proxy` environment variables, so
> it holds even against a process that deliberately tries to bypass the proxy.

## How Guard sanitization works

**Guard** is the MITM proxy. It intercepts every JSON request body the AI tools send
upstream and, before the payload reaches the provider, replaces each matching secret with
either a reversible vault token (the default) or a `[REDACTED_BY_ALCATRAZ_*]` marker (with
`ALCATRAZ_VAULT=0`). With tokens on, provider responses get processed on the way back too,
decompressed and reassembled across SSE deltas, so the original value can be **restored**.
Responses are never redacted.

**What is and isn't touched:**

| Touched                                           | Not touched                                                    |
| ------------------------------------------------- | -------------------------------------------------------------- |
| JSON request bodies (`Content-Type: *json*`)      | Request and response headers, so auth (`x-api-key`) is never broken |
| The prompt/conversation payload sent to the model | Non-JSON bodies (npm tarballs, binary downloads)               |
| Provider responses, only to restore vault tokens  | A value split across separate requests                         |

A compressed JSON request body (`gzip` or `deflate`) is decompressed, scanned and sent on
uncompressed. Any other encoding (`zstd`, `br`) is refused with a 415, because a body Guard
can't read can't be redacted.

**Categories covered (roughly 100 patterns):**

- API keys and tokens: OpenAI, Anthropic, Google, GitHub, Slack, Discord, AWS, Stripe, JWT
- AI/LLM providers: Groq, Perplexity, Replicate, HuggingFace, OpenRouter, Cohere, Mistral
- Cloud credentials: AWS (account, ARN, session), Azure (subscription, tenant, secret), GCP (service account, OAuth), Cloudflare, Firebase, DigitalOcean, Terraform, Kubernetes
- PII (Brazil): CPF, CNPJ, PIS/NIS (all mod-11 checksum-validated), CNS/SUS, CNH, título eleitoral, RENAVAM, RG, CEP, phone, PIX, bank account, Mercosul and old vehicle plates
- National IDs (global, context-keyed plus checksum): Canada SIN, IMEI, Netherlands BSN, Portugal NIF, Spain DNI, India Aadhaar
- PII (global): email, credit card (Luhn plus issuer prefix), IBAN (mod-97), IP address, passport
- Cryptographic keys: SSH, PGP/GPG private keys
- Env vars: `*_SECRET`, `*_TOKEN`, `*_PASSWORD` patterns, SMTP and IMAP credentials
- Git, CI and packages: GitHub (all token formats), GitLab, npm tokens, Docker, Atlassian
- Email, SMS and monitoring: SendGrid, Mailgun, Twilio, Telegram, Sentry, New Relic

**Anti-evasion:** every string is also checked for values hidden by base64 or hex encoding
(one nested layer), separators or zero-width characters between digits, full-width and
non-ASCII digits, and reversed digit strings. All of it is still gated by the same
checksums.

**Adding your own redactions (no rebuild):** for project- or user-specific secrets, add a
rule to `~/.alcatraz/guard-rules.yml` with `alcatraz guard add`. It hot-reloads in about a
second and needs no code change. See [Guard](guard.md#guard).

**Adding a built-in pattern (for everyone):**

The shipped patterns are Go regexes (RE2, so linear-time with no catastrophic
backtracking) in [`platform/backend/internal/proxy/patterns.go`](../platform/backend/internal/proxy/patterns.go).
Patterns whose shape isn't unique are gated by a checksum validator, so only valid
documents get redacted:

```go
// Fixed prefix (high precision):
{"my_service_key", re(`\bmysvc_[a-zA-Z0-9]{32}\b`), "[REDACTED_BY_ALCATRAZ_MYSVC]"},

// Context-gated (for secrets without a unique shape):
{"captcha_key", re(`(?i)(?:2captcha|capmonster)\s*[:=]\s*['"]?[a-zA-Z0-9]{20,}`), "[REDACTED_BY_ALCATRAZ_CAPTCHA]"},
```

Put specific rules above the generic catch-alls at the bottom of the file. Test before rebuilding:

```bash
cd platform/backend
go test ./internal/proxy/
go build ./internal/proxy/
```

Then rebuild with `alcatraz run --rebuild`.

## Verify isolation

```bash
alcatraz shell
# Inside the container:
curl https://example.com          # fails: proxy denies the non-whitelisted domain
curl --noproxy '*' https://1.1.1.1   # also fails: no route out (internal network)
whoami                            # alcatraz_runner
id                                # uid=1000
touch /etc/test                   # fails: root filesystem is read-only

# Or run the full automated suite:
exit
alcatraz test-security
```
