#!/bin/sh
set -eu
binary=$1
target_os=$2
[ "$target_os" = darwin ] || exit 0
identity=${RELAJO_CODESIGN_IDENTITY:-}
if [ -z "$identity" ]; then
  command -v security >/dev/null 2>&1 || exit 0
  identities=$(security find-identity -v -p codesigning)
  identity=$(printf '%s\n' "$identities" | awk '$3 == "\"Developer" && $4 == "ID" && $5 == "Application:" { print $2; exit }')
  [ -n "$identity" ] || exit 0
fi
codesign --force --sign "$identity" --identifier dev.kogen.relajo "$binary"
