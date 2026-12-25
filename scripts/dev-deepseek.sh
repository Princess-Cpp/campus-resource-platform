#!/usr/bin/env bash
# Start the integrated application with the DeepSeek assistant enabled.
# The key comes from .env.deepseek (ignored by Git), then the environment,
# and is prompted for only when neither provides one. It is never written
# into the repository or a tracked file.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
if [ -f "$root/.env.deepseek" ]; then
  set -a
  # shellcheck disable=SC1091
  . "$root/.env.deepseek"
  set +a
fi
if [ -z "${CAMPUS_DEEPSEEK_API_KEY:-}" ]; then
  read -rs -p "DeepSeek API Key " CAMPUS_DEEPSEEK_API_KEY
  echo
  export CAMPUS_DEEPSEEK_API_KEY
fi
if [ -z "$CAMPUS_DEEPSEEK_API_KEY" ]; then
  echo "Set CAMPUS_DEEPSEEK_API_KEY or fill .env.deepseek first." >&2
  exit 2
fi
exec bash "$root/scripts/dev-integrated.sh" "$@"
