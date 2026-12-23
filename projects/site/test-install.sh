#!/bin/sh
# Exercise the published script with a fake Mac and release. Use real SHA-256.
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Run each page's actual command. A failed transfer must propagate curl's
# status even if the response contained executable shell code.
for product in harbor harness; do
    command=$(grep 'install.sh' "../$product/site/index.md")
    for status in 22 18 0; do
        (
            curl() {
                [ "$2" = "https://michaelckearney.github.io/monorepo/$product/install.sh" ] || exit 1
                if [ "$status" != 22 ]; then echo "touch '$work/ran'"; fi
                return "$status"
            }
            result=0
            eval "$command" || result=$?
            if [ "$result" != "$status" ]; then
                echo "$product command returned $result for curl status $status" >&2
                exit 1
            fi
            if [ "$status" = 0 ]; then
                test -f "$work/ran"
                rm "$work/ran"
            else
                test ! -e "$work/ran"
            fi
        )
    done
done

cat > "$work/mac" <<'MAC'
uname() {
    case "$1" in
        -s) echo Darwin ;;
        -m) echo "$cpu" ;;
    esac
}
sysctl() { echo "$translated"; }
curl() {
    base="https://github.com/michaelckearney/monorepo/releases/download/$product/v1.2.3"
    case "$4" in
        "$base/SHA256SUMS")
            case "$scenario" in
                missing) return 22 ;;
                absent) echo "$sum  other.zip" ;;
                malformed) echo "invalid  $asset" ;;
                duplicate) printf '%s  %s\n' "$sum" "$asset" "$sum" "$asset" ;;
                *) echo "$sum  $asset" ;;
            esac > "$6" ;;
        "$base/$asset") echo archive > "$6" ;;
        *) return 1 ;;
    esac
}
ditto() {
    touch "$HOME/unpacked"
    mkdir -p "$4/$name.app/Contents/MacOS"
    touch "$4/$name.app/Contents/MacOS/$product"
    chmod +x "$4/$name.app/Contents/MacOS/$product"
}
xattr() {
    [ "$1" = -w ] && [ "$2" = com.apple.quarantine ] && [ -n "$3" ] || return 1
    [ "$scenario" != quarantine-failed ] || return 1
    # Stand in for the attribute so the test can check the installed bundle.
    touch "$4/.quarantined"
}
MAC

check_install() {
    export product=$1 name=$2 cpu=$3 translated=$4 asset="$1-desktop-darwin-$5.zip" scenario=$6
    HOME=$(mktemp -d "$work/home.XXXXXX")
    export HOME
    sum=$(echo archive | shasum -a 256)
    if [ "$scenario" = mismatch ]; then sum=$(echo changed | shasum -a 256); fi
    export sum=${sum%% *}
    sed "s|@RELEASE@|$product/v1.2.3|" install-macos.sh > "$work/install"
    if cat "$work/mac" "$work/install" | sh > "$work/log" 2>&1; then
        [ "$scenario" = ok ] && [ -x "$HOME/Applications/$name.app/Contents/MacOS/$product" ] || exit 1
        test -f "$HOME/Applications/$name.app/.quarantined"
    elif [ "$scenario" = quarantine-failed ]; then
        test -e "$HOME/unpacked"
        test ! -e "$HOME/Applications/$name.app"
    else
        [ "$scenario" != ok ] || { cat "$work/log"; exit 1; }
        [ ! -e "$HOME/unpacked" ] && [ ! -e "$HOME/Applications" ] || exit 1
        grep -Eq 'Unsupported Mac|SHA-256|SHA256SUMS' "$work/log"
    fi
}

for pair in harbor:Harbor harness:Harness; do
    check_install "${pair%:*}" "${pair#*:}" arm64 0 arm64 ok
    check_install "${pair%:*}" "${pair#*:}" arm64 0 arm64 quarantine-failed
    check_install "${pair%:*}" "${pair#*:}" x86_64 0 amd64 ok
    check_install "${pair%:*}" "${pair#*:}" x86_64 1 arm64 ok
done
check_install harbor Harbor ppc 0 unknown unsupported
for failure in missing absent malformed duplicate mismatch; do
    check_install harness Harness arm64 0 arm64 "$failure"
done
