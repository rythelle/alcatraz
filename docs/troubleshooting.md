# Troubleshooting

**`'cpus' expected type 'float32', got unconvertible type 'string'`** means you're running Docker Compose V1. Install V2: `sudo apt-get install -y docker-compose-plugin`.

**`Could not pull ghcr.io/...: building locally instead`** means the images for your CLI version were not available (no network, or the release has no images). Nothing is wrong: Alcatraz builds them from the repository, which takes a few minutes the first time. `alcatraz build` forces a local build whenever you want one.

**`this feature is not supported on Windows`**: `spawn` and `websearch` need symlink-safe directory handling that Windows does not have, so those two modules are unavailable there. Everything else works.

**"Cannot connect to Docker daemon"**: run `sudo usermod -aG docker $USER && newgrp docker`.

**The container won't start**: check `alcatraz logs`, then try `alcatraz clean && alcatraz run`.

**A command exceeds the timeout**: raise it with `TIMEOUT_SECONDS=900 alcatraz exec 'long-command'`.

**Memory limit exceeded**: increase `mem_limit` in `docker-compose.go.yml`.

**opencode is slow to start.** Its TUI (opentui) probes the terminal on startup for cursor position, colour palette, Kitty keyboard support and bracketed paste, then waits for the replies. Terminals that answer promptly give you a UI in a second or two; ones that ignore some queries make it fall back to timeouts, and the first frame lands several seconds later. Alcatraz also sets `OPENCODE_DISABLE_AUTOUPDATE=1`, since the release check would otherwise travel through Guard and Lighthouse on every launch, and the sandbox can't self-update anyway with a read-only root and the binary baked into the image. The full TUI is the default and Enter works normally. If you'd rather have the line interface, with no alt-screen and no capability probing, run `ALCATRAZ_OPENCODE_MINI=1 opencode` or `opencode --mini`. Subcommands like `opencode run` and `opencode auth` are never modified. One tip: export a provider key (`ANTHROPIC_API_KEY`, say) on the host before `alcatraz run`, and opencode picks it up from the environment and skips the API-key prompt entirely.
