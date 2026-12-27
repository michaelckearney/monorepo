package site

import (
	"fmt"
	"regexp"
	"strings"
)

var sha256Digest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var releaseURL = regexp.MustCompile("^https://github[.]com/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+/releases/download/[a-zA-Z0-9_./+-]+$")

// Only interpolate known product names, GitHub release URLs and SHA-256 hex
// into shell code. Leave direct downloads available for older releases.
func linuxCommand(r *Release, slug string) string {
	if slug != "harbor" && slug != "harness" {
		return ""
	}
	var cases strings.Builder
	for _, pl := range platforms {
		if pl.os != "linux" {
			continue
		}
		for _, a := range r.Assets {
			if a.Name != slug+"-desktop-linux-"+pl.arch || !sha256Digest.MatchString(a.Digest) || !releaseURL.MatchString(a.URL) || !strings.HasSuffix(a.URL, "/releases/download/"+r.Tag+"/"+a.Name) {
				continue
			}
			pattern := "Linux-x86_64|Linux-amd64"
			if pl.arch == "arm64" {
				pattern = "Linux-aarch64|Linux-arm64"
			}
			fmt.Fprintf(&cases, "  %s)\n    url='%s'\n    hash='%s' ;;\n", pattern, a.URL, strings.TrimPrefix(a.Digest, "sha256:"))
		}
	}
	if cases.Len() == 0 {
		return ""
	}
	return fmt.Sprintf(`(
set -eu
case "$(uname -s)-$(uname -m)" in
%s  *) echo "No verified build for this system" >&2; exit 1 ;;
esac
dir="${HOME:?}/.local/bin"
mkdir -p "$dir"
tmp=$(mktemp "$dir/.%s.XXXXXXXX")
trap 'rm -f "$tmp"' EXIT
curl -qfsSL --proto '=https' "$url" -o "$tmp"
actual=$(sha256sum < "$tmp")
[ "$actual" = "$hash  -" ] || { echo "SHA-256 mismatch" >&2; exit 1; }
chmod 755 "$tmp"
[ ! -d "$dir/%s" ] || { echo "Installation path is a directory" >&2; exit 1; }
mv -f "$tmp" "$dir/%s"
)`, cases.String(), slug, slug, slug)
}
