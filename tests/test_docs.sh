#!/usr/bin/env bash
# Documentation checks (run in CI):
#  1. every page in docs/ has a pt-BR counterpart at the same relative path, and
#     the other way round (README.md <-> README.pt-BR.md too);
#  2. the pages the spec lists exist;
#  3. both READMEs stay short (<= 200 lines);
#  4. every relative link and #anchor in the docs and READMEs resolves.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec python3 - "$ROOT" <<'PY'
import os, re, sys, unicodedata
root = sys.argv[1]
ok = fail = 0
def check(name, cond, detail=""):
    global ok, fail
    print(("  ✓ " if cond else "  ✗ ") + name + ("" if cond else (" " + detail if detail else "")))
    if cond: ok += 1
    else: fail += 1

SKIP = {"specs", "plans"}      # workflow scratch, never published
def pages(base):
    out = set()
    for d, dirs, files in os.walk(os.path.join(root, base)):
        rel = os.path.relpath(d, os.path.join(root, base))
        dirs[:] = [x for x in dirs if not (rel == "." and (x in SKIP or x == "pt-BR" and base == "docs"))]
        for f in files:
            if f.endswith(".md"):
                out.add(os.path.normpath(os.path.join(rel, f)))
    return out

en, pt = pages("docs"), pages("docs/pt-BR")
check("every EN page has a pt-BR twin", not (en - pt), f"missing in pt-BR: {sorted(en - pt)}")
check("every pt-BR page has an EN twin", not (pt - en), f"missing in EN: {sorted(pt - en)}")
check("README.md and README.pt-BR.md both exist", all(os.path.exists(os.path.join(root, f)) for f in ("README.md", "README.pt-BR.md")))

required = ["guard.md", "commands.md", "configuration.md", "security.md", "customization.md", "upgrading.md",
            "troubleshooting.md", "building-on-alcatraz.md", "modules/mega-brain.md", "modules/spawn.md", "modules/websearch.md"]
check("every page the spec lists exists", all(p in en for p in required), f"missing: {[p for p in required if p not in en]}")

for f in ("README.md", "README.pt-BR.md"):
    n = len(open(os.path.join(root, f)).read().splitlines())
    check(f"{f} is at most 200 lines ({n})", n <= 200)

def shape(path):
    out, fence = [], False
    for line in open(path, encoding="utf-8"):
        if line.startswith("```"): fence = not fence; out.append("```"); continue
        m = None if fence else re.match(r"^(#{1,6})\s", line)
        if m: out.append(m.group(1))
    return out
drift = [p for p in sorted(en & pt)
         if shape(os.path.join(root, "docs", p)) != shape(os.path.join(root, "docs", "pt-BR", p))]
if shape(os.path.join(root, "README.md")) != shape(os.path.join(root, "README.pt-BR.md")): drift.append("README")
check("EN and pt-BR pages have the same heading and code-block layout", not drift, f"differ: {drift}")

def slug(title):
    t = re.sub(r"`", "", title.strip().lower())
    t = unicodedata.normalize("NFC", t)
    t = re.sub(r"[^\w\- ]", "", t, flags=re.UNICODE)
    return t.replace(" ", "-")

def anchors(path):
    out, fence, seen = set(), False, {}
    for line in open(path, encoding="utf-8"):
        if line.startswith("```"): fence = not fence
        m = None if fence else re.match(r"^#{1,6}\s+(.*?)\s*#*\s*$", line)
        if m:
            s = slug(m.group(1))
            n = seen.get(s, 0); seen[s] = n + 1
            out.add(s if n == 0 else f"{s}-{n}")
    return out

docs = [os.path.join(root, "README.md"), os.path.join(root, "README.pt-BR.md")]
for base in ("docs", "docs/pt-BR"):
    for p in pages(base):
        docs.append(os.path.join(root, base, p))
bad = []
link = re.compile(r"(?<!\!)\[[^\]]*\]\(([^)\s]+)\)")
for d in sorted(set(docs)):
    if not os.path.exists(d): continue
    fence = False
    for i, line in enumerate(open(d, encoding="utf-8"), 1):
        if line.startswith("```"): fence = not fence
        if fence: continue
        for target in link.findall(re.sub(r"`[^`]*`", "", line)):
            if re.match(r"^(https?:|mailto:)", target): continue
            path, _, frag = target.partition("#")
            dest = d if path == "" else os.path.normpath(os.path.join(os.path.dirname(d), path))
            rel = os.path.relpath(d, root)
            if not os.path.exists(dest):
                bad.append(f"{rel}:{i} -> {target} (no such file)"); continue
            if frag and dest.endswith(".md") and frag not in anchors(dest):
                bad.append(f"{rel}:{i} -> {target} (no such anchor)")
check("every relative link and anchor resolves", not bad, "\n      " + "\n      ".join(bad[:25]) + (f"\n      ... and {len(bad)-25} more" if len(bad) > 25 else ""))
ci = os.path.join(root, ".github", "workflows", "ci.yml")
check("CI runs this docs check", os.path.exists(ci) and "tests/test_docs.sh" in open(ci).read())
print(f"\ndocs: {ok} passed, {fail} failed")
sys.exit(1 if fail else 0)
PY
