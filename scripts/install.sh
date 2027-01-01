#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
destination=$(go env GOBIN)
if [ -z "$destination" ]; then
  gopath=$(go env GOPATH)
  destination=${gopath%%:*}/bin
fi
mkdir -p "$destination"
staging=$(mktemp -d "$destination/.rel-install.XXXXXX")
trap 'rm -rf "$staging"' EXIT
go build -o "$staging/rel" ./cmd/rel
sh scripts/sign-rel.sh "$staging/rel" "$(go env GOOS)"
mv -f "$staging/rel" "$destination/rel"
