# Customization

## Resources and extra tools

**Increase resources** by editing `docker-compose.go.yml`:

```yaml
cpus: 2.0       # float, no quotes
mem_limit: 8g
memswap_limit: 8g
```

**Add environment variables:**

```yaml
# docker-compose.go.yml
environment:
    - NODE_ENV=production
    - MY_VAR=value
```

**Mount an extra volume (read-only):**

```yaml
# docker-compose.go.yml
volumes:
    - /external/path:/workspace/data:ro
```

**Install additional tools** by adding `RUN` steps to `Dockerfile.alcatraz`, then running `alcatraz run --rebuild`.

## Swapping the language runtime

The sandbox deliberately ships **one** language runtime: Node. Nothing else, so no Python,
no JDK, no Rust toolchain. Every extra interpreter sitting in the image is another
ready-made tool for a compromised dependency or a prompt-injected agent to reach for, so
the image carries only what your project actually needs.

Which means that if you work in another stack, you change the image. It's three edits and a
rebuild.

**1. The runtime layer in `Dockerfile.alcatraz`.** It's marked with a banner comment,
`LANGUAGE RUNTIME LAYER` through `END LANGUAGE RUNTIME LAYER`. Add your stack inside it.
Java 21 and Maven, for example:

```dockerfile
# --- Add another stack here ---
USER root
RUN apt-get update && apt-get install -y --no-install-recommends \
        openjdk-21-jdk-headless maven \
    && rm -rf /var/lib/apt/lists/*
USER alcatraz_runner
ENV JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64
```

Note the `USER root` and `USER alcatraz_runner` pair. Everything after the switch in the
Dockerfile runs as the unprivileged user, and it has to stay that way, because the
container itself never runs as root.

**Alcatraz itself doesn't care what you put here.** The layer is your development
environment, nothing more. The shims (`spawn`, `websearch`) and the Mega Brain hooks talk
to `alcatraz-helper`, a static, dependency-free binary compiled in a separate build stage
and installed *above* this layer, so replacing Node with a JDK breaks nothing in the
product.

The one thing you lose by removing Node is agents, because **the Gemini CLI and Codex are
npm packages**. Claude Code and opencode are standalone binaries and survive. For a Java
project you'd normally *add* the JDK and keep Node around for those two.

**2. The registry domains in `squid.d/00-base.conf`.** Lighthouse blocks everything not on the
allowlist, so a build that downloads dependencies fails until its registry is listed.
There's a marked block for exactly this:

```squid
acl allowed_domains dstdomain .repo.maven.apache.org
acl allowed_domains dstdomain .repo1.maven.org
```

Common ones: Java `repo.maven.apache.org`, `repo1.maven.org`, `plugins.gradle.org`,
`services.gradle.org` · Python `pypi.org`, `files.pythonhosted.org` · Rust
`crates.io`, `static.crates.io` · Go `proxy.golang.org`, `sum.golang.org` · .NET
`api.nuget.org` · PHP `repo.packagist.org`. Add only the ones you actually build against.
The allowlist is a security control, not a convenience list.

**3. The tool banner** (optional). The `init.sh` block at the end of
`Dockerfile.alcatraz` prints what's available at boot, so add a line for your stack and
both you and the agent can see it's there.

Then rebuild:

```bash
alcatraz run --rebuild
alcatraz shell
java -version    # inside the sandbox
```

If a build hangs or fails on a download, it's almost always the allowlist. Check with
`alcatraz logs proxy` and look for a `TCP_DENIED` line naming the host you forgot to add.

**Going Node-free.** To drop Node entirely, say for a pure Java or Go image, delete the
NVM/Node `RUN` block and the two `npm install -g` steps for the Gemini CLI and Codex, then
remove `.npmjs.com` and `.npmjs.org` from `squid.d/00-base.conf`. Alcatraz's own plumbing keeps
working, for the reason above: everything internal goes through `alcatraz-helper`, which
sits above the runtime layer and has no dependencies. The only real cost is losing the
Gemini CLI and Codex along with Node, while Claude Code and opencode keep working.
