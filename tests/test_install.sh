# install.sh (--from-source) links the Go binary, and the linked binary finds its repo from any
# directory (no wrapper script sets ALCATRAZ_ROOT any more).
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pass=0; fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ✓ $1"; pass=$((pass+1)); else echo "  ✗ $1 (want '$2', got '$3')"; fail=$((fail+1)); fi; }

# A throwaway HOME must not make go download its module cache into it.
export GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/home" "$T/elsewhere"
printf '#!/bin/sh\nexit 0\n' > "$T/bin/docker"; chmod +x "$T/bin/docker"

HOME="$T/home" PATH="$T/bin:$PATH" BIN_DIR="$T/link" bash "$ROOT/install.sh" --from-source >"$T/out" 2>&1
expect "install.sh succeeds" "0" "$?"
expect "the link points at the Go binary" "$ROOT/platform/cli/alcatraz-cli" "$(readlink "$T/link/alcatraz")"
expect "the old wrapper is gone" "no" "$([ -e "$ROOT/alcatraz" ] && echo yes || echo no)"

out="$(cd "$T/elsewhere" && HOME="$T/home" PATH="$T/bin:$PATH" "$T/link/alcatraz" modules 2>&1)"
expect "runs from any directory" "0" "$?"
case "$out" in *odules*) expect "lists the modules" ok ok ;; *) expect "lists the modules" ok "$out" ;; esac


# ── download mode: a fake release served over HTTP ───────────────────────────
case "$(uname -s)" in Linux) os=linux ;; Darwin) os=darwin ;; *) os=unsupported ;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) arch=unsupported ;; esac
asset="alcatraz-$os-$arch"

mkdir -p "$T/rel"
printf '#!/bin/sh\necho "fake alcatraz $*"\n' > "$T/rel/$asset"
sum="$(sha256sum "$T/rel/$asset" | cut -d' ' -f1)"
printf '%s  %s\n%s  %s\n' "$(printf 0%.0s $(seq 64))" "alcatraz-other" "$sum" "$asset" > "$T/rel/checksums.txt"
port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')"
python3 -m http.server "$port" --bind 127.0.0.1 --directory "$T/rel" >"$T/http.log" 2>&1 &
HTTP_PID=$!
trap 'kill $HTTP_PID 2>/dev/null; rm -rf "$T"' EXIT
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$port/" >/dev/null 2>&1 && break; sleep 0.1; done

dl() { HOME="$T/home" PATH="$T/bin:$PATH" BIN_DIR="$T/dl-bin" ALCATRAZ_RELEASE_URL="http://127.0.0.1:$port" bash "$ROOT/install.sh" >"$T/dl.out" 2>&1; }

dl
expect "download: installs" "0" "$?"
expect "download: the binary is in place and runs" "fake alcatraz hi" "$("$T/dl-bin/alcatraz" hi 2>&1)"
expect "download: it needs neither go nor git" "0" "$(grep -c 'go\b.*required\|Missing required' "$T/dl.out")"

rm -rf "$T/dl-bin"
printf '%s  %s\n' "$(printf a%.0s $(seq 64))" "$asset" > "$T/rel/checksums.txt"
dl
expect "download: a checksum mismatch stops" "1" "$([ $? -ne 0 ] && echo 1 || echo 0)"
expect "download: and installs nothing" "no" "$([ -e "$T/dl-bin/alcatraz" ] && echo yes || echo no)"

rm -rf "$T/dl-bin"
printf '%s  %s\n' "$sum" "alcatraz-other" > "$T/rel/checksums.txt"
dl
expect "download: an asset with no checksum line stops" "1" "$([ $? -ne 0 ] && echo 1 || echo 0)"
expect "download: and installs nothing (no checksum)" "no" "$([ -e "$T/dl-bin/alcatraz" ] && echo yes || echo no)"

echo; echo "install: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
