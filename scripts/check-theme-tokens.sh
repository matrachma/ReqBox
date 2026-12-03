#!/usr/bin/env sh
# Fail if web/src introduces hardcoded dark-only Tailwind color classes instead
# of semantic @theme tokens defined in web/src/index.css.
set -eu

cd "$(dirname "$0")/.."

PATTERN='(^|[^[:alnum:]_-])(bg-(red|orange|emerald|amber|sky|violet|pink|teal|zinc|slate|gray|neutral|white|black)-(950|900|800|700|600)|bg-white/|text-(red|orange|emerald|amber|sky|violet|pink|teal|zinc)-(100|200|300|400|500)|border-(red|orange|emerald|zinc)-(500|600|700))'

matches="$(grep -rnE --include='*.ts' --include='*.tsx' "$PATTERN" web/src || true)"
if [ -n "$matches" ]; then
  echo "error: hardcoded dark-only Tailwind color class(es) found in web/src (use semantic @theme tokens from web/src/index.css):" >&2
  echo "$matches" >&2
  exit 1
fi
