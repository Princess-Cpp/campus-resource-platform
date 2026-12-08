#!/usr/bin/env bash
# Optional local DSH profile. No credentials are written to the profile or package.
set -euo pipefail
set +x
cd "$(dirname "$0")/../plugins/campus-assistant"
export DSH_HOME="${DSH_HOME:-$HOME/.dsh-campus}" DSH_TELEMETRY_DISABLED=1
case "${1:-check}" in
  check)
    node --check index.js
    node --test client.test.js
    npm pack --dry-run --json --ignore-scripts --offline | node --input-type=module -e '
      import { readFileSync } from "node:fs"
      const [pkg] = JSON.parse(readFileSync(0, "utf8"))
      const files = pkg.files.map(f => f.path).sort()
      if (files.join(",") !== "README.md,client.js,cordis.patch.yml,index.js,package.json") {
        throw new Error("DSH 插件打包清单异常")
      }
      console.log("DSH 包检查通过", pkg.id, files.join(", "))
    '
    ;;
  install)
    if [[ ! -d "$DSH_HOME/profiles/campus" ]]; then
      dsh --profile campus --from-default-profile web --dump-config >/dev/null
    fi
    dsh plugin --profile campus add "$PWD"
    dsh --profile campus --dump-config | grep -F 'name: dsh-campus-assistant'
    ;;
  start)
    read -r -p "校园学工号 " school
    read -r -s -p "校园密码 " pass
    printf '\n'
    session=$(printf '%s\n%s\n' "$school" "$pass" | node --input-type=module -e '
      import { readFileSync } from "node:fs"
      import { login } from "./client.js"
      const [school, password] = readFileSync(0, "utf8").split("\n")
      try { process.stdout.write(await login(process.env.CAMPUS_URL, school, password)) }
      catch (err) { console.error(err.message); process.exitCode = 1 }
    ')
    unset pass school
    export CAMPUS_AUTH_PIPE=9
    exec dsh --profile campus --no-open --host 127.0.0.1 --port "${CAMPUS_DSH_PORT:-3080}" 9< <(printf '%s' "$session")
    ;;
  *) echo "Usage: bash scripts/dsh-campus.sh [check|install|start]" >&2; exit 2 ;;
esac
