<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./logo.png">
    <source media="(prefers-color-scheme: light)" srcset="./logo-light.png">
    <img src="./logo-light.png" alt="Alcatraz" width="420">
  </picture>
</p>

<p align="center">
  <b>English</b> · <a href="README.pt-BR.md">Português</a>
</p>

# Alcatraz: an isolated sandbox for AI tools

Alcatraz runs AI coding agents (Claude Code, Gemini CLI, OpenAI Codex and opencode) inside a Docker container, so they can work on your code without having the run of your machine.

Everything the container sends out passes through two proxies. First comes **Guard**, a Go MITM proxy that strips secrets from the payload before any AI provider sees them. It does that reversibly: the model only ever gets an opaque token, and the real value is put back on the way home. Then comes **Lighthouse**, a Squid proxy that only lets through domains on an explicit list.

---

## Why

AI coding agents read your whole codebase, write files and call external APIs. That power has risks that are easy to overlook:

- **Secrets leak into prompts.** An agent that reads your project reads `.env` files, tokens and private keys, and sends them to the provider verbatim. Guard redacts roughly 100 categories of secrets before they leave your machine, even when encoded or split up.
- **Unlimited filesystem access.** The agent can touch anything your user can. In Alcatraz the root filesystem is read-only and only `/workspace` (your project) is writable.
- **Supply-chain attacks.** A compromised package can exfiltrate your environment from a `postinstall` script. Inside Alcatraz it can't read your home directory or make host-level syscalls.
- **Open network.** The sandbox has no route out. Every request goes through Lighthouse, which allows only the domains the tools need. This holds even against a process that ignores the proxy.

The agent still does its job (read your code, install dependencies, call the AI provider), while its reach stays inside `/workspace` and its traffic is filtered and scrubbed. The details are in [Security](docs/security.md).

---

## The core, and the modules around it

Alcatraz is one idea, running an AI agent safely, plus optional features you turn on when you want them.

```
 host                       Docker
┌──────────────┐   ┌───────────────────────────────────────────┐
│ alcatraz CLI │──▶│ sandbox ──▶ Guard ──▶ Lighthouse ──▶ web  │
│ project, .env│   │ (agent)    (redact)   (allowlist)         │
└──────────────┘   └───────────────────────────────────────────┘
```

- **Core, always on:** the **sandbox** (read-only container, `/workspace` writable), **Lighthouse** (internal-only network plus domain allowlist) and **Guard** (reversible secret redaction).
- **Safety net, on by default:** **checkpoints** (file undo), **sessions** (resume a conversation) and **stats** (token and cost report).
- **Optional modules, off by default:** [Mega Brain](docs/modules/mega-brain.md) (per-project memory), [spawn](docs/modules/spawn.md) (disposable sibling sandboxes) and [websearch](docs/modules/websearch.md) (host-fetched web lookups).

Turn modules on and off from the TUI **Modules** screen, with `alcatraz modules spawn on`, or in the `ALCATRAZ_MOD_*` block of `.env`. See [Configuration](docs/configuration.md).

---

## Install

You need Docker 20.10+ with the Compose V2 plugin (not the old standalone `docker-compose`, which fails on Docker Engine 25+).

- **Linux:** `sudo apt-get install -y docker.io docker-compose-plugin`, then `sudo usermod -aG docker $USER && newgrp docker`.
- **macOS:** `brew install docker docker-compose`, or Docker Desktop.
- **Windows:** use WSL2 with Docker Desktop and run everything from the WSL shell.

Then:

```bash
curl -fsSL https://raw.githubusercontent.com/rythelle/alcatraz/main/install.sh | bash
```

The installer downloads the binary for your OS and architecture (Linux and macOS; Windows builds are on the [releases page](https://github.com/rythelle/alcatraz/releases)), checks it against `checksums.txt` and puts it in `~/.local/bin`. If the checksum does not match it stops and installs nothing. Run it again to update. Contributors can build from source with `./install.sh --from-source`.

The first `alcatraz run` pulls the images for your version, or builds them if they can't be pulled, which takes a few minutes. After that, starting the container takes seconds.

---

## Quick start

```bash
alcatraz run ~/projects/my-app      # mount a project and start the sandbox
alcatraz shell                      # open a shell inside it
alcatraz exec 'claude "refactor the auth module"'
alcatraz stop                       # stop when you're done
```

Run `alcatraz` with no arguments for the interactive TUI, the easiest way to start. You can also save a project once (`alcatraz save myapp ~/projects/my-app`) and use the short name from then on (`alcatraz run myapp`). Log in to each AI tool once inside the shell: logins persist across `stop` and `run`. See [Configuration](docs/configuration.md#credentials).

---

## Documentation

| Page | What is in it |
|---|---|
| [Commands](docs/commands.md) | every command, the TUI, checkpoints, sessions |
| [Configuration](docs/configuration.md) | `.env`, modules, credentials, git identity |
| [Guard](docs/guard.md) | rules, mock data, what it does and doesn't do, the stats report |
| [Security](docs/security.md) | layers, allowed domains, how sanitization works, verifying isolation |
| [Customization](docs/customization.md) | swapping the language runtime and other changes |
| [Upgrading](docs/upgrading.md) | updating, and what survives |
| [Troubleshooting](docs/troubleshooting.md) | common problems |
| [Building on Alcatraz](docs/building-on-alcatraz.md) | the stable interface for tools built on its images |
| Modules | [Mega Brain](docs/modules/mega-brain.md), [spawn](docs/modules/spawn.md), [websearch](docs/modules/websearch.md) |

---

## Contributing

Contributions are welcome. The project is deliberately focused, a sandbox for AI tools rather than a general-purpose container framework, so the best contributions stay within that scope: new Guard patterns, support for more AI tools, security hardening, and bug fixes.

1. Fork the repo and branch from `main`.
2. Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat(scope): ...`, lowercase).
3. Run `go test ./...` in `platform/backend`, `platform/cli` and `platform/sandbox-helper`, and the suites in `tests/`. New Guard patterns need test cases in `platform/backend/internal/proxy/`.
4. Docs live in `docs/` and `docs/pt-BR/`: change both together (a CI check enforces it).

To add a new AI model to Mega Brain, see `mega-brain/ADDING-NEW-MODEL.md`.
