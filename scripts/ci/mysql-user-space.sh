#!/usr/bin/env bash
# A throwaway MySQL 8.0 for checks, run by an unprivileged build user.
# No root and no Docker: the server tarball is unpacked below a cache directory,
# and libaio/libnuma are unpacked from distribution packages when the executor
# lacks them. Every database created here is disposable.
#
# Usage: mysql-user-space.sh up|status|down [port] [root-password]
#   up      start the server and create the seven check databases
#   status  exit 0 when the port answers
#   down    stop the server that "up" started
set -euo pipefail

self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")
action=${1:?usage: mysql-user-space.sh up|status|down [port] [root-password]}
port=${2:-13306}
password=${3:?root password required}
base=${CAMPUS_CI_MYSQL_HOME:-$HOME/.cache/campus-ci/mysql}
# The Huawei Cloud mirror keeps MySQL up to 8.0.29 and delivers it in seconds;
# the deployment target runs 8.0.46. Set CAMPUS_CI_MYSQL_VERSION=8.0.46 to
# download the matching release from the vendor site instead.
version=${CAMPUS_CI_MYSQL_VERSION:-8.0.29}
mirror=https://repo.huaweicloud.com
mirrored="$mirror/mysql/Downloads/MySQL-8.0/mysql-$version-linux-glibc2.17-x86_64-minimal.tar.xz"
vendor="https://cdn.mysql.com/Downloads/MySQL-8.0/mysql-$version-linux-glibc2.17-x86_64-minimal.tar.xz"
# CentOS 7 keeps libaio in /lib64; newer layouts use /usr/lib64.
rpm_libs="$base/rpm/lib64:$base/rpm/usr/lib64"
export LD_LIBRARY_PATH="$rpm_libs:$base/deb/usr/lib/x86_64-linux-gnu:${LD_LIBRARY_PATH:-}"
say() { echo "[ci-mysql] $*"; }
fetch() { curl --connect-timeout 20 --max-time "$3" -fsSL "$1" -o "$2"; }
listening() { (echo >"/dev/tcp/127.0.0.1/$port") 2>/dev/null; }

# libaio.so.1 and libnuma.so.1 are the two libraries the MySQL tarball does not
# bundle. Try an RPM first, then a Debian package; both are only unpacked.
rpm_has_libaio() { [[ -e "$base/rpm/lib64/libaio.so.1" || -e "$base/rpm/usr/lib64/libaio.so.1" ]]; }
if ! rpm_has_libaio >/dev/null; then
  mkdir -p "$base/rpm"
  say "unpacking libaio and libnuma from RPM packages"
  (
    cd "$base/rpm"
    for p in libaio-0.3.109-13.el7 numactl-libs-2.0.12-5.el7; do
      fetch "$mirror/centos/7/os/x86_64/Packages/$p.x86_64.rpm" "${p##*/}.x86_64.rpm" 120 || exit 1
    done
    for r in *.rpm; do rpm2cpio "$r" | cpio -idm >/dev/null; done
    # The CentOS package points libaio.so.1 at the absolute system path /lib64.
    [[ -e lib64/libaio.so.1.0.1 ]] && ln -sfn libaio.so.1.0.1 lib64/libaio.so.1
  ) || say "RPM packages did not work on this executor (exit $?); trying Debian packages"
fi
if ! rpm_has_libaio >/dev/null; then
  mkdir -p "$base/deb"
  say "RPM unpacking did not provide libaio; unpacking Debian packages"
  (
    cd "$base/deb"
    for p in liba/libaio/libaio1_0.3.112-13build1 n/numactl/libnuma1_2.0.19-1build1; do
      fetch "$mirror/ubuntu/pool/main/${p}_amd64.deb" "${p##*/}_amd64.deb" 120 || exit 1
    done
    for d in *.deb; do ar x "$d"; for t in data.tar.*; do tar -xf "$t"; done; done
  ) || say "Debian packages did not work on this executor either (exit $?)"
fi

if [[ ! -x "$base/server/bin/mysqld" ]]; then
  rm -rf "$base/server" "$base/data"
  mkdir -p "$base/server"
  say "downloading MySQL $version from $mirror"
  fetch "$mirrored" "$base/mysql.tar.xz" 300 || { say "mirror download failed; trying the vendor site"; fetch "$vendor" "$base/mysql.tar.xz" 600; }
  tar -xJf "$base/mysql.tar.xz" -C "$base/server" --strip-components=1
fi
missing=$(ldd "$base/server/bin/mysqld" 2>&1 | grep 'not found' || true)
[[ -z "$missing" ]] || { echo "mysqld cannot load: $missing" >&2; exit 1; }

case "$action" in
  status)
    listening
    ;;
  down)
    if [[ -f "$base/run/mysqld.pid" ]]; then
      kill "$(cat "$base/run/mysqld.pid")" 2>/dev/null || true
      rm -f "$base/run/mysqld.pid"
    fi
    ;;
  up)
    if listening; then
      # Reuse only a server this script started; another process on the port
      # would silently receive every check.
      [[ -f "$base/run/mysqld.pid" ]] && kill -0 "$(cat "$base/run/mysqld.pid")" 2>/dev/null \
        || { echo "port $port is in use by another process" >&2; exit 1; }
    else
      mkdir -p "$base/data" "$base/tmp" "$base/run"
      if [[ ! -d "$base/data/mysql" ]]; then
        say "initializing an empty data directory"
        "$base/server/bin/mysqld" --no-defaults --initialize-insecure \
          --basedir="$base/server" --datadir="$base/data" --log-error="$base/init.err" \
          || { rm -rf "$base/data"; tail -5 "$base/init.err" >&2; exit 1; }
      fi
      cat >"$base/init.sql" <<SQL
ALTER USER 'root'@'localhost' IDENTIFIED BY '$password';
CREATE USER IF NOT EXISTS 'root'@'127.0.0.1' IDENTIFIED BY '$password';
GRANT ALL PRIVILEGES ON *.* TO 'root'@'127.0.0.1' WITH GRANT OPTION;
FLUSH PRIVILEGES;
SQL
      for db in catalog m1 m2 m3 identity migration m3_e2e; do
        echo "CREATE DATABASE IF NOT EXISTS campus_${db}_check CHARACTER SET utf8mb4;" >>"$base/init.sql"
      done
      nohup "$base/server/bin/mysqld" --no-defaults --basedir="$base/server" --datadir="$base/data" \
        --tmpdir="$base/tmp" --socket="$base/run/mysql.sock" --pid-file="$base/run/mysqld.pid" \
        --port="$port" --bind-address=127.0.0.1 --log-error="$base/mysqld.err" --mysqlx=0 \
        --skip-name-resolve --innodb-buffer-pool-size=128M --init-file="$base/init.sql" >/dev/null 2>&1 &
      say "starting mysqld on 127.0.0.1:$port"
      for _ in $(seq 1 60); do listening && break; sleep 1; done
      listening || { echo "mysqld did not start; $base/mysqld.err:" >&2; tail -5 "$base/mysqld.err" >&2; exit 1; }
      rm -f "$base/init.sql"
    fi
    echo "MYSQL_READY port=$port version=$version"
    ;;
  *) echo "unknown action: $action" >&2; exit 2 ;;
esac
