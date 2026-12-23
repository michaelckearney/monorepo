#!/bin/sh
# The site supplies the same stable release tag as the download buttons.
set -eu

fail() {
    echo "$*" >&2
    exit 1
}

install_app() {
    tag=$1
    slug=${tag%/*}
    case "$slug" in
        harbor) app=Harbor ;;
        harness) app=Harness ;;
        *) fail "Unknown app: $slug" ;;
    esac

    [ "$(uname -s)" = Darwin ] || fail "This installer requires macOS."
    case "$(uname -m)" in
        arm64) arch=arm64 ;;
        x86_64)
            arch=amd64
            # Terminal may be running under Rosetta.
            if [ "$(sysctl -in sysctl.proc_translated)" = 1 ]; then arch=arm64; fi ;;
        *) fail "Unsupported Mac. Apple silicon or Intel x86_64 is required." ;;
    esac

    dest="$HOME/Applications/$app.app"
    [ ! -e "$dest" ] && [ ! -L "$dest" ] || fail "$dest already exists. Use the in-app updater."
    base="https://github.com/michaelckearney/monorepo/releases/download/$tag"
    file="$slug-desktop-darwin-$arch.zip"
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    cd "$tmp"
    echo "Downloading $tag ($arch)"
    curl -qfsSL --proto '=https' "$base/SHA256SUMS" -o sums || fail "Could not download SHA256SUMS."
    expected=$(awk -v file="$file" '$2 == file { n++; hash=$1; if (NF != 2) exit 1 }
        END { if (n != 1 || length(hash) != 64 || hash ~ /[^0-9a-f]/) exit 1; print hash }' sums) ||
        fail "Missing or invalid SHA-256 for $file."
    curl -qfsSL --proto '=https' "$base/$file" -o "$file"
    printf '%s  %s\n' "$expected" "$file" | shasum -a 256 -c - || fail "SHA-256 verification failed for $file."

    ditto -x -k "$file" extracted
    bundle="extracted/$app.app"
    [ -x "$bundle/Contents/MacOS/$slug" ] || fail "Missing $app executable."
    # curl doesn't set the browser download quarantine flag.
    xattr -w com.apple.quarantine "0083;$(printf '%x' "$(date +%s)");curl;" "$bundle"
    mkdir -p "$HOME/Applications"
    mv -n "$bundle" "$HOME/Applications/"
    [ ! -e "$bundle" ] || fail "Could not install $dest."
    echo "Installed $tag. Open $dest in Finder."
}

install_app '@RELEASE@'
