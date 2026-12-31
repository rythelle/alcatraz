#!/usr/bin/env bash
# Structural checks of .github/workflows/release.yml (it cannot be run locally):
# the tag trigger, the three multi-arch images, the five CLI binaries, the
# version stamp, the checksums and the runtime archive the CLI downloads.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WF="$ROOT/.github/workflows/release.yml"
[ -f "$WF" ] || { echo "  ✗ $WF is missing"; exit 1; }
python3 - "$WF" <<'PY'
import sys, yaml
wf = yaml.safe_load(open(sys.argv[1]))
text = open(sys.argv[1]).read()
ok = fail = 0
def check(name, cond):
    global ok, fail
    print(("  ✓ " if cond else "  ✗ ") + name)
    if cond: ok += 1
    else: fail += 1

on = wf.get(True) or wf.get("on")           # PyYAML reads `on:` as True
check("triggered by a pushed v* tag only", on == {"push": {"tags": ["v*"]}})
check("no workflow-wide permissions", wf.get("permissions") == {})
jobs = wf["jobs"]
check("images may write packages, nothing else writes", jobs["images"]["permissions"].get("packages") == "write" and jobs["release"]["permissions"].get("contents") == "write" and "write" not in str(jobs["test"]["permissions"]) + str(jobs["binaries"]["permissions"]))
check("has test, images, binaries and release jobs", {"test", "images", "binaries", "release"} <= set(jobs))
check("images wait for the tests", "test" in jobs["images"].get("needs", []) or jobs["images"].get("needs") == "test")
check("release waits for images and binaries", set(jobs["release"]["needs"]) == {"images", "binaries"})

m = jobs["images"]["strategy"]["matrix"]["include"]
by = {i["name"]: i for i in m}
check("three images", set(by) == {"alcatraz-guard", "alcatraz-lighthouse", "alcatraz"})
check("guard from platform/backend/Dockerfile", by["alcatraz-guard"]["context"] == "platform/backend" and by["alcatraz-guard"]["file"] == "platform/backend/Dockerfile")
check("lighthouse from Dockerfile.lighthouse", by["alcatraz-lighthouse"]["file"] == "Dockerfile.lighthouse")
check("sandbox from Dockerfile.alcatraz", by["alcatraz"]["file"] == "Dockerfile.alcatraz")
check("multi-arch amd64+arm64", "linux/amd64,linux/arm64" in text)
check("pushes the tag (and latest) to ghcr", "ghcr.io/" in text and ":latest" in text and "github.ref_name" in text)
check("logs in to ghcr with the job token", "registry: ghcr.io" in text and "secrets.GITHUB_TOKEN" in text)

b = jobs["binaries"]["strategy"]["matrix"]["include"]
targets = {(x["goos"], x["goarch"]) for x in b}
check("five CLI targets", targets == {("linux","amd64"),("linux","arm64"),("darwin","amd64"),("darwin","arm64"),("windows","amd64")})
check("version stamped with -ldflags -X", "-X github.com/alcatraz/alcatraz/cli/internal/version.Version=" in text)

check("checksums.txt is produced", "checksums.txt" in text and "sha256sum" in text)
check("runtime archive is a git archive of the tag", "git archive" in text and "alcatraz-runtime.tar.gz" in text)
check("assets are attached with gh release", "gh release create" in text)
check("the tag never sits inside a run: script", "${{ github.ref_name }}" not in "".join(st.get("run", "") for j in jobs.values() for st in j["steps"]))
check("latest only for stable tags; prereleases flagged", "--prerelease" in text and "$repo:latest" in text and "^v[0-9]+" in text)
check("no action pinned to a floating branch", "@main" not in text and "@master" not in text)
print(f"\nrelease workflow: {ok} passed, {fail} failed")
sys.exit(1 if fail else 0)
PY
