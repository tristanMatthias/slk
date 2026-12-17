#!/bin/sh
# Install slk from its GitHub releases.
#
#   curl -fsSL https://raw.githubusercontent.com/tristanMatthias/slk/main/install.sh | sh
#
# SLK_VERSION=v0.0.1   install that release instead of the newest
# SLK_INSTALL_DIR=dir  install there instead of ~/.local/bin
#
# It checks the download against the release's checksums.txt and needs no Go
# and no sudo. Later, `slk update` keeps it current.
set -eu

repo="tristanMatthias/slk"
version="${SLK_VERSION:-latest}"
dir="${SLK_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*"; }
fail() { say "slk install: $*" >&2; exit 1; }

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
FreeBSD) os=freebsd ;;
*) fail "no release for $(uname -s); on Windows, download slk-windows-amd64.exe from https://github.com/$repo/releases" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
armv6* | armv7* | arm) arch=arm ;;
i386 | i686) arch=386 ;;
*) fail "no release for $(uname -m)" ;;
esac

# Rosetta reports x86_64: an Apple Silicon Mac should get the native build.
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
	arch=arm64
fi

asset="slk-$os-$arch"
if [ "$version" = latest ]; then
	base="https://github.com/$repo/releases/latest/download"
else
	base="https://github.com/$repo/releases/download/$version"
fi

if command -v curl >/dev/null 2>&1; then
	get() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
	get() { wget -q -O "$2" "$1"; }
else
	fail "needs curl or wget"
fi

if command -v sha256sum >/dev/null 2>&1; then
	sum() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
	sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
elif command -v sha256 >/dev/null 2>&1; then
	sum() { sha256 -q "$1"; }
else
	fail "needs sha256sum, shasum or sha256 to check the download"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

say "Downloading $asset ($version)…"
get "$base/$asset" "$tmp/slk" || fail "couldn't download $base/$asset"
get "$base/checksums.txt" "$tmp/checksums.txt" || fail "couldn't download checksums.txt"

want="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/checksums.txt")"
[ -n "$want" ] || fail "$asset isn't in checksums.txt"
[ "$(sum "$tmp/slk")" = "$want" ] || fail "checksum mismatch for $asset: not installing it"

mkdir -p "$dir"
chmod 755 "$tmp/slk"
mv "$tmp/slk" "$dir/slk"
say "✓ installed $("$dir/slk" version 2>/dev/null || echo slk) to $dir/slk"

case ":$PATH:" in
*":$dir:"*) say "Run: slk" ;;
*)
	say ""
	say "$dir isn't on your PATH. Add this to your shell's startup file:"
	say ""
	say "  export PATH=\"$dir:\$PATH\""
	say ""
	say "Then run: slk"
	;;
esac
