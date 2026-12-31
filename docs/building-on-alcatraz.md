# Building on Alcatraz

You can build your own tool on top of Alcatraz's images instead of forking this repository. This page lists the interface that stays stable. **Anything not listed here is internal** and can change in any release.

Images are published to GHCR for linux/amd64 and linux/arm64, tagged `vX.Y.Z` and `latest`:

| Image | What it is |
|---|---|
| `ghcr.io/<owner>/alcatraz-guard` | Guard, the sanitizing proxy |
| `ghcr.io/<owner>/alcatraz-lighthouse` | Lighthouse, the egress proxy (Squid) with the Alcatraz allowlist |
| `ghcr.io/<owner>/alcatraz` | the sandbox with the AI CLIs |

Pin an exact tag in anything you ship. Tags follow semver: breaking any item below needs a major version.

## Guard

- Listens on port 8080 as an HTTP(S) proxy. Point clients at it with `HTTP_PROXY` / `HTTPS_PROXY`.
- Rules come from `$ALCATRAZ_CONFIG_DIR/guard-rules.yml`. In the stock compose file that directory is `~/.alcatraz`, mounted read-only at `/etc/alcatraz`. The file is hot-reloaded. Never mount that directory into the sandbox.
- It generates a CA and exports **the certificate only** to `/shared-certs` (`ca-cert.pem`). Mount that volume read-only in clients and trust it (`SSL_CERT_FILE`, `NODE_EXTRA_CA_CERTS`). The private key lives in a separate volume (`ca-private`) that only Guard mounts, and it never goes in `/shared-certs`.
- Two modes besides the proxy:
  - `-check` reads a payload on stdin and writes the sanitized result to stdout, using the same engine and rules file as the live proxy. Use it to test your rules.
  - `-stats` prints the aggregated token-usage report and exits.

## Lighthouse

- Accepts clients from Guard only. Every other source address is refused, so put nothing between your client and Guard that skips it.
- The base allowlist is baked into the image. To allow more domains, mount your own fragments in `/etc/squid/alcatraz.d/*.conf`. Each is plain Squid configuration, for example:

  ```
  acl allowed_domains dstdomain .example.com
  ```

  Mount a directory at that path; it replaces the image's empty placeholder, which is harmless. The base list lives elsewhere in the image and is never hidden by your mount.

## What is not part of the interface

The compose file's service names and layout, the volume names, the files inside the images, the Go packages (`internal/` is internal), the CLI's own state files, and the TUI. If you need one of them, open an issue and it can be promoted to this page.
