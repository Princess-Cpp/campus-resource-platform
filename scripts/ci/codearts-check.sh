#!/usr/bin/env bash
# The complete check for a Huawei Cloud CodeArts Build (编译构建) executor:
# the same entry point as a developer's machine, with a disposable MySQL and
# Node.js provided in user space because the executor has no root or Docker.
#
# A CodeArts build step starts outside the checkout, so the step first runs
# cd "$WORKSPACE" and then:   bash scripts/ci/codearts-check.sh
# See scripts/ci/README.md for the whole step command.
set -uo pipefail
cd "$(dirname "$0")/../.."
step() { echo "[codearts-check $(date +%H:%M:%S)] $*"; }
export GOPROXY=${GOPROXY:-https://goproxy.cn,direct} GOTOOLCHAIN=auto GOFLAGS=-mod=readonly GOWORK=off
export npm_config_registry=https://repo.huaweicloud.com/repository/npm/
cache=${CAMPUS_CI_HOME:-$HOME/.cache/campus-ci}
node_version=${CAMPUS_CI_NODE_VERSION:-24.23.0}

export PATH=/usr/local/go/bin:$cache/node/bin:$PATH
command -v go >/dev/null || { echo "Go toolchain not found"; exit 1; }
if ! command -v node >/dev/null || [[ "$(node -p 'process.versions.node.split(".")[0]')" -lt 22 ]]; then
  mkdir -p "$cache/node"
  curl -fsSL "https://repo.huaweicloud.com/nodejs/v$node_version/node-v$node_version-linux-x64.tar.xz" \
    | tar -xJ -C "$cache/node" --strip-components=1
fi
step "tools: $(go version) | node $(node --version) | npm $(npm --version)"

# One database per test package so the checks never share tables.
port=${CAMPUS_CI_MYSQL_PORT:-13306}
root_password=$(python3 -c 'import secrets; print(secrets.token_hex(16))')
trap 'bash scripts/ci/mysql-user-space.sh down "$port" "$root_password"' EXIT
step "starting a disposable MySQL on 127.0.0.1:$port"
bash scripts/ci/mysql-user-space.sh up "$port" "$root_password" || { echo "MySQL is unavailable"; exit 1; }
for group in CATALOG M1 M2 M3 IDENTITY MIGRATION M3_E2E; do
  name=$(echo "$group" | tr 'A-Z' 'a-z')
  export "${group}_TEST_DSN=root:$root_password@tcp(127.0.0.1:$port)/campus_${name}_check?parseTime=true&multiStatements=true"
done
export M3_E2E_SEED_PASSWORD=$(python3 -c 'import secrets; print(secrets.token_hex(12))')
# The default CodeArts executor has no Chromium system libraries. Browser stages
# are then reported as "not run"; set CAMPUS_E2E_NO_BROWSER=0 on an executor
# that has them (and M3_CHROME_BIN when Chromium is not the Playwright download).
export CAMPUS_E2E_NO_BROWSER=${CAMPUS_E2E_NO_BROWSER:-1}

browser_note="run"
[[ $CAMPUS_E2E_NO_BROWSER == 1 ]] && browser_note="reported as not run"
step "running scripts/check-m3-delivery.py; browser stages: $browser_note"
python3 scripts/check-m3-delivery.py
code=$?
step "finished"
echo "codearts-check exit=$code (exit 0 = every executed stage passed; see the summary line for stages not run)"
exit $code
