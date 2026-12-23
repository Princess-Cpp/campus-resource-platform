#!/usr/bin/env bash
set -euo pipefail

# User-space deployment for a shared course server without sudo/systemd.
# Usage: run-user.sh <campus-release.tar.gz> [version]
#
# Order: unpack, back up the database, run pending migrations with the new
# binary, restart the application, health check. The previous release keeps
# serving until its migration succeeds, and is restarted when the new release
# fails its health check. The database is not rolled back with the
# application: restore the dump written before the migration instead.
#
# Optional environment:
#   CAMPUS_HOME   base directory (default $HOME/campus)
#   MYSQL_ENV     file with MYSQL_* from setup (default $HOME/.campus-mysql-env)
#   MYSQLDUMP     mysqldump path (default: mysqldump, or $HOME/mysql-root/usr/bin/mysqldump)
#   BACKUPS_KEEP  database dumps to keep (default 10)
tarball=${1:?usage: run-user.sh <campus-release.tar.gz> [version]}
version=${2:-$(date -u +%Y%m%dT%H%M%SZ)}
base=${CAMPUS_HOME:-$HOME/campus}
release="$base/releases/$version"
current="$base/current"
env_file="$base/campus.env"
pid_file="$base/app.pid"
log_file="$base/app.log"
backup_dir="$base/backups"
BACKUPS_KEEP=${BACKUPS_KEEP:-10}

fail() { echo "deployment failed: $*" >&2; exit 1; }

[[ -f "$tarball" ]] || fail "release package not found: $tarball"
mysql_env=${MYSQL_ENV:-$HOME/.campus-mysql-env}
[[ -f "$mysql_env" ]] || fail "missing $mysql_env; run setup-mysql.sh first"
# shellcheck disable=SC1091
source "$mysql_env"

mkdir -p "$base/releases" "$release" "$backup_dir"
tar -xzf "$tarball" -C "$release"
chmod +x "$release/campus-server"
[[ -x "$release/campus-server" ]] || fail "release has no campus-server"

if [[ ! -f "$env_file" ]]; then
  m1_secret=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
  m2_token=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
  m3_token=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
  impact_token=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
  auth_password=$(python3 -c 'import secrets; print(secrets.token_urlsafe(16))')
  umask 077
  cat > "$env_file" <<ENV
LISTEN_ADDR='0.0.0.0:8080'
MYSQL_DSN='campus:${MYSQL_APP_PASSWORD}@tcp(127.0.0.1:${MYSQL_PORT:-13306})/campus?parseTime=true&multiStatements=true'
M1_DEV_MODE='true'
M1_CODE_SECRET='$m1_secret'
AUTH_DEV_SEED='true'
AUTH_DEV_PASSWORD='$auth_password'
COOKIE_SECURE='false'
M2_ENABLED='true'
M2_CATALOG_DEV_SEED='true'
M2_RESOURCE_URL='http://127.0.0.1:8080'
M2_SERVICE_TOKEN='$m2_token'
M2_IMPACT_URL='http://127.0.0.1:8080'
M3_ENABLED='true'
M3_DEV_MODE='true'
M3_DEV_STUDENT_REPORTING='true'
M3_RESOURCE_URL='http://127.0.0.1:8080'
M3_SERVICE_TOKEN='$m3_token'
M1_IMPACT_SERVICE_TOKEN='$impact_token'
M1_DEV_FIXTURE="$current/dev-fixture.json"
M3_DEV_STAFF_FIXTURE="$current/dev-maintenance-staff.json"
ENV
  echo "created $env_file; keep it private" >&2
fi

load_env() {
  set -a
  # shellcheck disable=SC1091
  source "$env_file"
  set +a
  port=${LISTEN_ADDR##*:}
}

health() { curl -fsS -m 3 "http://127.0.0.1:$port/health/ready" 2>/dev/null || true; }

# has_migrate is false for releases built before the migrate command existed;
# those would ignore their arguments and start a server instead.
has_migrate() { (cd "$1" && timeout 5 env -i ./campus-server migrate --check >/dev/null 2>&1); }

stop_running() {
  local pid
  if [[ -f "$pid_file" ]]; then
    pid=$(cat "$pid_file")
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      for _ in $(seq 1 20); do
        kill -0 "$pid" 2>/dev/null || return 0
        sleep 0.5
      done
      kill -9 "$pid" 2>/dev/null || true
    fi
  fi
  return 0
}

start_release() {
  cd "$1"
  load_env
  nohup ./campus-server >"$log_file" 2>&1 </dev/null &
  echo $! >"$pid_file"
  for _ in $(seq 1 30); do
    if [[ "$(health)" == *'"ready":true'* ]]; then
      return 0
    fi
    sleep 1
  done
  return 1
}

backup_database() {
  local dump=${MYSQLDUMP:-$(command -v mysqldump || echo "$HOME/mysql-root/usr/bin/mysqldump")}
  [[ -x "$dump" ]] || { echo "mysqldump not found at $dump; set MYSQLDUMP" >&2; return 1; }
  load_env
  local dsn=${MYSQL_DSN} rest addr database name
  rest=${dsn#*:}
  addr=${rest#*@tcp(}
  addr=${addr%%)*}
  database=${rest#*)/}
  database=${database%%\?*}
  name="$backup_dir/$database-$(date -u +%Y%m%dT%H%M%SZ)-before-$version.sql.gz"
  if ! (export MYSQL_PWD=${rest%%@*}; "$dump" -h "${addr%%:*}" -P "${addr#*:}" -u "${dsn%%:*}" --single-transaction --set-gtid-purged=OFF --no-tablespaces "$database" | gzip > "$name"); then
    rm -f "$name"
    echo "mysqldump failed for $database" >&2
    return 1
  fi
  [[ -s "$name" ]] || { echo "database backup is empty" >&2; return 1; }
  (cd "$backup_dir" && ls -1t ./*.sql.gz | tail -n +"$((BACKUPS_KEEP + 1))" | xargs -r rm -f)
  echo "backup: $name ($(stat -c %s "$name") bytes)"
}

load_env
previous=$(readlink -f "$current" 2>/dev/null || true)

# 1. A dump exists before any schema change.
backup_database || fail "no database backup; the previous version keeps running"

# 2. The new binary migrates while the previous version still serves.
if has_migrate "$release"; then
  echo "=== database migration ==="
  (cd "$release" && load_env && ./campus-server migrate) || fail "migration failed; the previous version keeps running, restore the database from the backup above"
else
  echo "release $version has no migrate command; migrations run when the application starts"
fi

# 3. Restart on the new release.
stop_running
ln -sfn "$release" "$current"
if start_release "$release"; then
  echo "deployed $version; pid $(cat "$pid_file")"
  health
  echo
  exit 0
fi
echo "release $version did not become ready; last log lines:" >&2
tail -40 "$log_file" >&2 || true

# 4. Application rollback. The database keeps the migrated schema.
if [[ -n "${previous:-}" && -d "$previous" && "$previous" != "$(readlink -f "$release")" ]]; then
  stop_running
  ln -sfn "$previous" "$current"
  if start_release "$previous"; then
    echo "rolled the application back to $(basename "$previous"); the database stays at the migrated schema" >&2
  else
    echo "the rollback to $(basename "$previous") did not become ready" >&2
  fi
fi
exit 1
