#!/usr/bin/env bash
# Alcatraz installer
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/rythelle/alcatraz/main/install.sh | bash
#       downloads the latest release binary, verifies it against checksums.txt
#       and installs it into ~/.local/bin (or $BIN_DIR). Run it again to update.
#   ./install.sh --from-source     (contributors) build the CLI with local Go
#       and link it; update with: git pull && ./install.sh --from-source
#
# Environment: BIN_DIR (install dir), ALCATRAZ_RELEASE_URL (release asset base
# URL; default: the latest GitHub release).

set -euo pipefail

SOURCE_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" 2>/dev/null && pwd || pwd)"
BIN_DIR="${BIN_DIR:-$HOME/.local/bin}"
BIN_LINK="$BIN_DIR/alcatraz"
RELEASE_URL="${ALCATRAZ_RELEASE_URL:-https://github.com/rythelle/alcatraz/releases/latest/download}"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
YELLOW=$'\033[1;33m'
BLUE=$'\033[0;34m'
NC=$'\033[0m'

log_info()    { echo -e "${BLUE}[INFO]${NC} $1"; }
log_success() { echo -e "${GREEN}[✓]${NC} $1"; }
log_warn()    { echo -e "${YELLOW}[WARN]${NC} $1"; }
log_error()   { echo -e "${RED}[✗]${NC} $1" >&2; }

check_deps() {
    local mode="$1"
    local missing=()
    command -v docker &>/dev/null || missing+=("docker")
    if [ "$mode" = source ]; then
        command -v git &>/dev/null || missing+=("git")
        command -v go  &>/dev/null || missing+=("go")
    else
        command -v curl &>/dev/null || missing+=("curl")
    fi

    if [ ${#missing[@]} -gt 0 ]; then
        log_error "Missing required dependencies: ${missing[*]}"
        echo ""
        [ -z "${missing[*]##*docker*}" ] && echo "  Docker:     https://docs.docker.com/engine/install/"
        [ -z "${missing[*]##*go*}" ]     && echo "  Go:         https://go.dev/doc/install"
        exit 1
    fi

    if ! docker compose version &>/dev/null 2>&1 && ! command -v docker-compose &>/dev/null; then
        log_error "Docker Compose not found."
        echo "  Install: sudo apt-get install docker-compose-plugin"
        exit 1
    fi

    log_success "Dependencies OK"
}

build_cli() {
    local cli_dir="$SOURCE_DIR/platform/cli"
    local cli_bin="$cli_dir/alcatraz-cli"

    if [ ! -d "$cli_dir" ]; then
        log_warn "Go CLI source not found at $cli_dir — skipping build"
        return
    fi

    # Rebuild when ANY Go source is newer, not just main.go (TUI code lives
    # in pkg/, internal/ — comparing only main.go left stale binaries).
    if [ ! -f "$cli_bin" ] || \
       [ -n "$(find "$cli_dir" \( -name '*.go' -o -name 'go.mod' -o -name 'go.sum' \) -newer "$cli_bin" -print -quit 2>/dev/null)" ]; then
        log_info "Building CLI..."
        (cd "$cli_dir" && go build -o alcatraz-cli .)
        log_success "CLI built"
    else
        log_success "CLI already up to date"
    fi
}

link_binary() {
    mkdir -p "$BIN_DIR"
    ln -sf "$SOURCE_DIR/platform/cli/alcatraz-cli" "$BIN_LINK"
    log_success "Linked: $BIN_LINK -> $SOURCE_DIR/platform/cli/alcatraz-cli"
}

detect_asset() {
    local os arch
    case "$(uname -s)" in
        Linux)  os=linux ;;
        Darwin) os=darwin ;;
        *) log_error "Unsupported OS: $(uname -s). Use --from-source, or download the Windows build from the releases page."; exit 1 ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64)  arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) log_error "Unsupported architecture: $(uname -m)"; exit 1 ;;
    esac
    echo "alcatraz-$os-$arch"
}

sha256_of() {
    if command -v sha256sum &>/dev/null; then sha256sum "$1" | cut -d' ' -f1
    else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

# Downloads the release binary, verifies it, and only then installs it.
download_binary() {
    local asset tmp want got
    asset="$(detect_asset)"
    tmp="$(mktemp -d)"
    DL_TMP="$tmp"
    trap 'rm -rf "${DL_TMP:-}"' EXIT

    log_info "Downloading $asset..."
    curl -fsSL -o "$tmp/$asset" "$RELEASE_URL/$asset" || { log_error "Could not download $RELEASE_URL/$asset"; exit 1; }
    curl -fsSL -o "$tmp/checksums.txt" "$RELEASE_URL/checksums.txt" || { log_error "Could not download checksums.txt"; exit 1; }

    want="$(awk -v n="$asset" '$2 == n || $2 == "*" n {print $1; exit}' "$tmp/checksums.txt")"
    if [ -z "$want" ]; then
        log_error "checksums.txt has no entry for $asset: nothing was installed."
        exit 1
    fi
    got="$(sha256_of "$tmp/$asset")"
    if [ "$want" != "$got" ]; then
        log_error "Checksum mismatch for $asset: nothing was installed."
        exit 1
    fi
    log_success "Checksum verified"

    mkdir -p "$BIN_DIR"
    # Stage inside BIN_DIR (same filesystem) so the final mv is atomic.
    install -m 755 "$tmp/$asset" "$BIN_DIR/.alcatraz.new"
    mv -f "$BIN_DIR/.alcatraz.new" "$BIN_LINK" || { rm -f "$BIN_DIR/.alcatraz.new"; log_error "Could not install $BIN_LINK"; exit 1; }
    log_success "Installed: $BIN_LINK"
}

add_to_path() {
    if [[ ":$PATH:" == *":$BIN_DIR:"* ]]; then
        log_success "$BIN_DIR already in PATH"
        return
    fi

    local export_line="export PATH=\"\$PATH:$BIN_DIR\""
    local added=0

    for rc in "$HOME/.zshrc" "$HOME/.bashrc"; do
        [ -f "$rc" ] || continue
        if ! grep -qF "$BIN_DIR" "$rc"; then
            printf '\n# Alcatraz CLI\n%s\n' "$export_line" >> "$rc"
            log_success "Added $BIN_DIR to PATH in $(basename "$rc")"
            added=1
        fi
    done

    if [ "$added" -eq 0 ]; then
        log_warn "Could not detect .bashrc or .zshrc — add this line manually:"
        echo "  $export_line"
    fi
}

main() {
    local mode=download
    for arg in "$@"; do
        case "$arg" in
            --from-source) mode=source ;;
            -h|--help) sed -n '2,13p' "${BASH_SOURCE[0]:-$0}" | sed 's/^# \{0,1\}//'; exit 0 ;;
            *) log_error "Unknown option: $arg"; exit 1 ;;
        esac
    done

    echo ""
    echo -e "${BLUE}  Alcatraz Installer${NC}"
    echo ""

    check_deps "$mode"
    if [ "$mode" = source ]; then
        echo -e "  Installed from: $SOURCE_DIR"
        build_cli
        link_binary
    else
        download_binary
    fi
    add_to_path

    echo ""
    log_success "Installation complete!"
    echo ""
    echo "  Reload your shell:"
    echo "    source ~/.zshrc   # or ~/.bashrc"
    echo ""
    echo "  Then use from anywhere:"
    echo "    alcatraz run /path/to/your/project"
    echo "    alcatraz save myapp /path/to/your/project"
    echo "    alcatraz list"
    echo ""
    if [ "$mode" = source ]; then
        echo "  To update later:"
        echo "    git -C $SOURCE_DIR pull && $SOURCE_DIR/install.sh --from-source"
    else
        echo "  To update later: run the installer again."
    fi
    echo ""
}

main "$@"
