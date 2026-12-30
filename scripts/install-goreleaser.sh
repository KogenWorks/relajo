#!/bin/sh
set -eu
version=2.20.7
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) name=Darwin_arm64 ;;
  Darwin-x86_64) name=Darwin_x86_64 ;;
  Linux-aarch64) name=Linux_arm64 ;;
  Linux-x86_64) name=Linux_x86_64 ;;
  *) echo "no goreleaser build for this system" >&2; exit 1 ;;
esac
cd "$(dirname "$0")/.."
mkdir -p .bin
cd .bin
url=https://github.com/goreleaser/goreleaser/releases/download/v$version
archive=goreleaser_$name.tar.gz
curl -sfL -o "$archive" "$url/$archive"
curl -sfL -o checksums.txt "$url/checksums.txt"
grep "  $archive\$" checksums.txt > expected.txt
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum -c expected.txt >/dev/null
else
  shasum -a 256 -c expected.txt >/dev/null
fi
tar -xzf "$archive" goreleaser
rm "$archive" checksums.txt expected.txt
