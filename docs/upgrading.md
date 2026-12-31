# Upgrading

Run the installer again. It downloads the latest release, checks it against `checksums.txt`
and replaces the binary:

```bash
curl -fsSL https://raw.githubusercontent.com/rythelle/alcatraz/main/install.sh | bash
```

The CLI and its images always share a version. The next `alcatraz run` pulls the images of
the new version; if they cannot be pulled, it says so in one line and builds them locally.
Your settings (`.env`, the saved workspace and aliases) are carried over to the new runtime
folder, `~/.alcatraz/runtime/<version>/`.

## From a source checkout

Contributors who installed with `./install.sh --from-source` update with:

```bash
cp -r .ai-context ~/alcatraz-vault-backup   # cheap insurance (see below)
git pull
./install.sh --from-source                  # rebuilds the CLI
alcatraz run --rebuild                      # or -b
```

**`--rebuild` is not optional there.** Parts of Alcatraz are baked into the images, notably
`alcatraz-helper` (the static binary the shims and Mega Brain hooks call) and, since the
allowlist moved into the Lighthouse image, `squid.d/00-base.conf`. The scripts themselves
are bind-mounted and update the instant you `git pull`. Skip the rebuild and the updated
scripts go looking for a binary that isn't there yet. They fail loudly rather than silently
(`alcatraz-helper not found — rebuild the image`), but Mega Brain won't record anything
until you do.

## What survives, and what doesn't

Nothing in the update path touches your data. It's worth knowing *why*, so you can tell a
safe command from a destructive one:

| What | Where it lives | Survives |
|---|---|---|
| Mega Brain vault | host directory: `.ai-context/`, or `AI_CONTEXT_PATH` | `git pull`, rebuild, `down` |
| `.env` | host, git-ignored | `git pull`, rebuild, `down` |
| Agent logins (Claude, Gemini, Codex, opencode) | Docker named volumes | rebuild, `down` |
| Shell history (`~/.bash_history` in the jail) | Docker named volume (sandbox home) | rebuild, `down` |
| Your projects | bind-mounted from the host | everything |

The vault and `.env` are in `.gitignore`, so `git pull` can't clobber them. The backup in
the snippet above is for the other scenario: cloning Alcatraz fresh somewhere else instead
of pulling. Then you copy `.ai-context/` across yourself, or point `AI_CONTEXT_PATH` at the
old location.

> **Never run `docker compose down -v`.** The `-v` deletes the named volumes and takes
> every agent login with it. Plain `down` is safe, and so is `alcatraz stop`.

## If something looks wrong afterwards

```bash
alcatraz status              # containers, modules, egress stack
alcatraz modules             # which modules resolved on/off, and from where
alcatraz logs proxy          # TCP_DENIED lines name the domain you're missing
ls .ai-context/              # the vault should be right where it was
```
