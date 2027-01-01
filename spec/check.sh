#!/bin/sh
set -u

spec_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P) || exit 1

kogen_root() {
	if exe=$(command -v kogen); then
		while [ -L "$exe" ]; do
			link=$(readlink "$exe") || return 1
			case $link in
			/*) exe=$link ;;
			*) exe=$(dirname -- "$exe")/$link ;;
			esac
		done
		root=$(CDPATH='' cd -- "$(dirname -- "$exe")/.." && pwd -P) || return 1
		if [ -f "$root/node-path" ]; then
			printf '%s\n' "$root"
			return 0
		fi
	fi
	root=${HOME:-}/.local/lib/kogen
	[ -f "$root/node-path" ] && printf '%s\n' "$root"
}

if [ -z "${KOGEN_NODE:-}" ] || [ -z "${KOGEN_CUCUMBER:-}" ] || [ -z "${KOGEN_QUINT:-}" ]; then
	if root=$(kogen_root); then
		: "${KOGEN_NODE:=$(cat "$root/node-path")}"
		: "${KOGEN_CUCUMBER:=$root/lib/cucumber/node_modules}"
		: "${KOGEN_QUINT:=$root/lib/quint/node_modules/@informalsystems/quint/dist/src/cli.js}"
	fi
fi

missing=0
if ! command -v "${KOGEN_NODE:-}" >/dev/null 2>&1; then
	echo "spec: missing Node: set KOGEN_NODE or install Kogen (got '${KOGEN_NODE:-}')" >&2
	missing=1
fi
if [ ! -d "${KOGEN_CUCUMBER:-}/@cucumber/gherkin" ]; then
	echo "spec: missing @cucumber/gherkin: set KOGEN_CUCUMBER or install Kogen (got '${KOGEN_CUCUMBER:-}')" >&2
	missing=1
fi
if [ ! -f "${KOGEN_QUINT:-}" ]; then
	echo "spec: missing Quint: set KOGEN_QUINT or install Kogen (got '${KOGEN_QUINT:-}')" >&2
	missing=1
fi
[ "$missing" -eq 0 ] || exit 1

status=0

"$KOGEN_NODE" - "$KOGEN_CUCUMBER" "$spec_dir/features" <<'JS' || status=1
const fs = require('node:fs');
const path = require('node:path');
const { createRequire } = require('node:module');

const [modules, dir] = process.argv.slice(2);
const load = createRequire(path.resolve(modules, 'resolve.js'));
const gherkin = load('@cucumber/gherkin');
const messages = load('@cucumber/messages');

const files = fs.readdirSync(dir).filter((name) => name.endsWith('.feature')).sort();
if (files.length === 0) {
  console.error(`spec: no .feature file in ${dir}`);
  process.exitCode = 1;
}
for (const file of files) {
  const parser = new gherkin.Parser(
    new gherkin.AstBuilder(messages.IdGenerator.uuid()),
    new gherkin.GherkinClassicTokenMatcher(),
  );
  try {
    parser.parse(fs.readFileSync(path.join(dir, file), 'utf8'));
  } catch (error) {
    console.error(`spec: ${file}: ${error.message}`);
    process.exitCode = 1;
  }
}
JS

repo_dir=$(dirname -- "$spec_dir")
models=$(find "$repo_dir" -name .git -prune -o -type f -name '*.qnt' -print | sort)
if [ -z "$models" ]; then
	echo "spec: no .qnt model in $repo_dir" >&2
	exit 1
fi

while IFS= read -r model; do
	echo "spec: ${model#"$repo_dir"/}"
	invariants=$(awk '$1 == "//" && $2 == "invariant:" { printf "%s%s", separator, $3; separator = " and " }' "$model")
	"$KOGEN_NODE" "$KOGEN_QUINT" test "$model" --backend=typescript --seed=1 </dev/null || status=1
	"$KOGEN_NODE" "$KOGEN_QUINT" run "$model" --backend=typescript --seed=1 \
		--invariant="${invariants:-safety}" --max-samples=500 --max-steps=30 </dev/null || status=1
done <<END_OF_MODELS
$models
END_OF_MODELS

exit "$status"
