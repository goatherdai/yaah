#!/bin/sh
set -eu

# yaah installer — one-liner:
#   curl -fsSL https://raw.githubusercontent.com/goatherdai/yaah/main/install.sh | sh
#
# Installs the yaah CLI and, by default, the yaah desktop app (preview) from
# the same GitHub release. Every download is checked against the release's
# checksums.txt before it is installed.
#
# CLI only:
#   curl -fsSL https://raw.githubusercontent.com/goatherdai/yaah/main/install.sh | sh -s -- --cli-only
#   YAAH_NO_DESKTOP=1 curl -fsSL https://raw.githubusercontent.com/goatherdai/yaah/main/install.sh | sh

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BOLD='\033[1m'
NC='\033[0m' # no color

info()  { printf "  ${GREEN}==>${NC} %s\n" "$1"; }
warn()  { printf "  ${YELLOW}WARN${NC} %s\n" "$1"; }
err()   { printf "  ${RED}ERROR${NC} %s\n" "$1"; exit 1; }

REPO="goatherdai/yaah"
INSTALL_DESKTOP=1

for arg in "$@"; do
    case "$arg" in
        --cli-only) INSTALL_DESKTOP=0 ;;
        -h|--help)
            printf 'usage: install.sh [--cli-only]\n'
            printf '\n'
            printf '  --cli-only         install the yaah CLI only, not the desktop app\n'
            printf '  YAAH_NO_DESKTOP=1  the same, as an environment variable\n'
            exit 0
            ;;
        *) err "unknown option: $arg (try --help)" ;;
    esac
done
if [ "${YAAH_NO_DESKTOP:-0}" = "1" ]; then
    INSTALL_DESKTOP=0
fi

# --- platform detection ---
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case "$OS" in
    linux)  GOOS="linux" ;;
    darwin) GOOS="darwin" ;;
    *)      err "unsupported OS: $OS" ;;
esac

case "$ARCH" in
    x86_64|amd64) GOARCH="amd64" ;;
    aarch64|arm64) GOARCH="arm64" ;;
    *)            err "unsupported architecture: $ARCH" ;;
esac

BINARY="yaah-${GOOS}-${GOARCH}"
DESKTOP_BINARY="yaah-desktop-${GOOS}-${GOARCH}"

# --- choose install dir ---
if [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
elif [ -w "$HOME/.local/bin" ] || [ -d "$HOME/.local/bin" ]; then
    INSTALL_DIR="$HOME/.local/bin"
    mkdir -p "$INSTALL_DIR"
else
    INSTALL_DIR="$HOME/.local/bin"
    mkdir -p "$INSTALL_DIR"
fi

# Clean up leftover .old binary from a previous update.
rm -f "${INSTALL_DIR}/yaah.old"

# --- download helpers ---
# fetch <url> <dest>: curl or wget, following redirects.
fetch() {
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$1" -o "$2"
    elif command -v wget >/dev/null 2>&1; then
        wget -q "$1" -O "$2"
    else
        err "neither curl nor wget found"
    fi
}

# sha256_of <file>: the hex digest, with whichever tool this system has.
sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        err "need sha256sum or shasum to verify downloads"
    fi
}

# verify <file> <asset>: fail unless the digest is the one checksums.txt
# publishes for that asset. The checksums travel with the release, so this
# catches corrupt and truncated downloads, not a tampered release.
verify() {
    want=$(awk -v n="$2" '$2 == n { print $1 }' "$CHECKSUMS")
    if [ -z "$want" ]; then
        err "no checksum for $2 in the release's checksums.txt"
    fi
    got=$(sha256_of "$1")
    if [ "$got" != "$want" ]; then
        err "checksum mismatch for $2: expected $want, got $got"
    fi
}

# install_binary <file> <name>: move into place. On macOS ditto avoids the
# Gatekeeper quarantine attribute.
install_binary() {
    if [ "$GOOS" = "darwin" ] && command -v ditto >/dev/null 2>&1; then
        ditto --norsrc "$1" "$INSTALL_DIR/$2"
    else
        mv "$1" "$INSTALL_DIR/$2"
    fi
}

# --- download ---
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

RELEASE_BASE="https://github.com/${REPO}/releases/latest/download"
info "downloading yaah for ${GOOS}/${GOARCH}..."
info "  ${RELEASE_BASE}/${BINARY}"
# curl reports where the latest/download redirect landed. Keeping that URL
# means the checksums and the desktop binary come from the same release even
# if a new one is published mid-install.
if command -v curl >/dev/null 2>&1; then
    FINAL_URL=$(curl -fsSL -w '%{url_effective}' -o "$TMP/yaah" "${RELEASE_BASE}/${BINARY}") \
        || err "download failed — is the release binary uploaded?"
    case "$FINAL_URL" in
        "https://github.com/${REPO}/releases/download/"*/*) RELEASE_BASE="${FINAL_URL%/*}" ;;
    esac
else
    fetch "${RELEASE_BASE}/${BINARY}" "$TMP/yaah" || err "download failed — is the release binary uploaded?"
fi

info "verifying against the release checksums..."
fetch "${RELEASE_BASE}/checksums.txt" "$TMP/checksums.txt" || err "could not download checksums.txt"
CHECKSUMS="$TMP/checksums.txt"
verify "$TMP/yaah" "$BINARY"

chmod +x "$TMP/yaah"
install_binary "$TMP/yaah" "yaah"

info "installed yaah to ${INSTALL_DIR}/yaah"

# --- desktop app ---
DESKTOP_INSTALLED=0
if [ "$INSTALL_DESKTOP" = "1" ]; then
    # The Linux shell loads WebKitGTK 4.1 at start-up; without the library
    # the binary cannot run, so name the packages instead of failing later.
    if [ "$GOOS" = "linux" ] && command -v ldconfig >/dev/null 2>&1 \
        && ! ldconfig -p 2>/dev/null | grep -q 'libwebkit2gtk-4\.1'; then
        warn "the desktop app needs WebKitGTK 4.1, which is not installed; skipping it."
        warn "  Debian/Ubuntu:  sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0"
        warn "  Fedora:         sudo dnf install gtk3 webkit2gtk4.1"
        warn "  then re-run this installer."
    else
        info "downloading yaah-desktop for ${GOOS}/${GOARCH}..."
        if fetch "${RELEASE_BASE}/${DESKTOP_BINARY}" "$TMP/yaah-desktop"; then
            verify "$TMP/yaah-desktop" "$DESKTOP_BINARY"
            chmod +x "$TMP/yaah-desktop"
            install_binary "$TMP/yaah-desktop" "yaah-desktop"
            DESKTOP_INSTALLED=1
            info "installed yaah-desktop to ${INSTALL_DIR}/yaah-desktop"
        else
            warn "this release has no desktop build for ${GOOS}/${GOARCH}; installed the CLI only."
        fi
    fi
fi

# --- macOS app bundle ---
# A bare binary runs, but Launch Services only gives an app its name in the
# menu bar, a Dock icon and a stable identity for notifications and
# permissions once it sits in a bundle.
if [ "$DESKTOP_INSTALLED" = "1" ] && [ "$GOOS" = "darwin" ]; then
    APP="$HOME/Applications/yaah.app"
    # Leave alone a bundle this installer did not create (a DMG install, say).
    # Ours is recognisable by its symlinked executable.
    if [ -d "$APP" ] && [ ! -L "$APP/Contents/MacOS/yaah-desktop" ]; then
        warn "$APP already exists and was not created by this installer; left untouched."
        warn "  start the desktop with: ${INSTALL_DIR}/yaah-desktop"
    else
        mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
        fetch "${RELEASE_BASE}/yaah-desktop.icns" "$TMP/yaah-desktop.icns" || err "could not download the desktop app icon"
        verify "$TMP/yaah-desktop.icns" "yaah-desktop.icns"
        ditto --norsrc "$TMP/yaah-desktop.icns" "$APP/Contents/Resources/yaah.icns"
        VERSION="${RELEASE_BASE##*/}"
        case "$VERSION" in v*) ;; *) VERSION="0" ;; esac
        cat > "$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleDevelopmentRegion</key><string>en</string>
    <key>CFBundleExecutable</key><string>yaah-desktop</string>
    <key>CFBundleIconFile</key><string>yaah.icns</string>
    <key>CFBundleIdentifier</key><string>dev.goatherd.yaah.desktop</string>
    <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
    <key>CFBundleName</key><string>yaah</string>
    <key>CFBundleDisplayName</key><string>yaah</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>${VERSION#v}</string>
    <key>CFBundleVersion</key><string>${VERSION#v}</string>
    <key>LSMinimumSystemVersion</key><string>11.0</string>
    <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
EOF
        ln -sfn "$INSTALL_DIR/yaah-desktop" "$APP/Contents/MacOS/yaah-desktop"
        # Fallback engine for a shell whose PATH lacks INSTALL_DIR: the
        # desktop looks for a yaah binary beside its own executable last.
        ln -sfn "$INSTALL_DIR/yaah" "$APP/Contents/MacOS/yaah"
        touch "$APP"
        info "app bundle: ${APP}"
    fi
fi

# --- Linux launcher and icon ---
if [ "$DESKTOP_INSTALLED" = "1" ] && [ "$GOOS" = "linux" ]; then
    DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
    ICON_THEME_DIR="$DATA_HOME/icons/hicolor"
    ICON_DIR="$ICON_THEME_DIR/scalable/apps"
    APPLICATIONS_DIR="$DATA_HOME/applications"
    mkdir -p "$ICON_DIR" "$APPLICATIONS_DIR"
    fetch "${RELEASE_BASE}/yaah-desktop.svg" "$TMP/yaah-desktop.svg" || err "could not download the desktop app icon"
    verify "$TMP/yaah-desktop.svg" "yaah-desktop.svg"
    install -m 0644 "$TMP/yaah-desktop.svg" "$ICON_DIR/yaah.svg"
    cat > "$APPLICATIONS_DIR/yaah-desktop.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=yaah desktop
GenericName=AI Agent
Comment=Vendor-free AI agent harness — desktop shell
Exec=$INSTALL_DIR/yaah-desktop
Icon=yaah
Terminal=false
Categories=Development;
Keywords=ai;agent;llm;yaah;
StartupWMClass=yaah-desktop
EOF
    chmod 0644 "$APPLICATIONS_DIR/yaah-desktop.desktop"
    if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -f "$ICON_THEME_DIR/index.theme" ]; then
        gtk-update-icon-cache -f -t "$ICON_THEME_DIR" || warn "could not refresh the icon cache; the new icon may appear after logging in again."
    else
        # A cache generated without an index.theme is empty and hides valid icons.
        rm -f "$ICON_THEME_DIR/icon-theme.cache"
    fi
    if command -v update-desktop-database >/dev/null 2>&1; then
        update-desktop-database "$APPLICATIONS_DIR" || warn "could not refresh the launcher database."
    fi
    info "launcher: ${APPLICATIONS_DIR}/yaah-desktop.desktop"
fi

# --- PATH check and shell config update ---
case ":$PATH:" in
    *:"$INSTALL_DIR":*) ;;
    *)
        warn "$INSTALL_DIR is not in your PATH."
        printf "  Add it to your shell config now? [Y/n] "
        read -r choice
        case "${choice:-y}" in
            [Yy]*)
                # Detect the best shell config file to update.
                SHELL_RC=""
                case "$(basename "${SHELL:-}")" in
                    zsh)  SHELL_RC="$HOME/.zshrc" ;;
                    bash) SHELL_RC="$HOME/.bashrc" ;;
                    fish) SHELL_RC="$HOME/.config/fish/config.fish" ;;
                esac
                # Fallback: check common files.
                if [ -z "$SHELL_RC" ] || [ ! -f "$SHELL_RC" ]; then
                    for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.profile" "$HOME/.bash_profile"; do
                        if [ -f "$rc" ]; then SHELL_RC="$rc"; break; fi
                    done
                fi
                # If nothing found, default to .profile.
                if [ -z "$SHELL_RC" ]; then
                    SHELL_RC="$HOME/.profile"
                fi

                LINE="export PATH=\"$INSTALL_DIR:\$PATH\""
                if ! grep -qxF "$LINE" "$SHELL_RC" 2>/dev/null; then
                    echo "" >> "$SHELL_RC"
                    echo "# Added by yaah installer" >> "$SHELL_RC"
                    echo "$LINE" >> "$SHELL_RC"
                    info "added to ${SHELL_RC}"
                fi
                ;;
            *)
                warn "To add it later, add this line to your shell config:"
                warn "  export PATH=\"$INSTALL_DIR:\$PATH\""
                ;;
        esac
        ;;
esac

# --- verify ---
if ! command -v yaah >/dev/null 2>&1; then
    warn "yaah not found in PATH yet. You may need to restart your shell or run:"
    warn "  export PATH=\"$INSTALL_DIR:\$PATH\""
    YAAH_BIN="$INSTALL_DIR/yaah"
else
    YAAH_BIN="yaah"
fi

printf "\n"
"$YAAH_BIN" version 2>/dev/null || true

# --- scaffold config ---
if [ ! -f "$HOME/.yaah/config.yaml" ]; then
    info "scaffolding config at ~/.yaah/config.yaml..."
    "$YAAH_BIN" config edit </dev/null 2>/dev/null || true
fi

printf "\n"
info "yaah is installed. Next steps:"
printf "  ${BOLD}yaah doctor${NC}           # check your setup\n"
printf "  ${BOLD}yaah config edit${NC}       # add your API key\n"
printf "  ${BOLD}yaah${NC}                   # start the REPL\n"
printf "  ${BOLD}yaah \"your prompt\"${NC}   # one-shot\n"
if [ "$DESKTOP_INSTALLED" = "1" ]; then
    if [ "$GOOS" = "darwin" ]; then
        printf "  ${BOLD}open -a yaah${NC}             # desktop app, also in ~/Applications\n"
    else
        printf "  ${BOLD}yaah-desktop${NC}              # desktop app\n"
    fi
    printf "\n"
    info "re-run this installer to update the desktop app; yaah update covers the CLI only."
fi
printf "\n"
