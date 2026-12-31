#!/usr/bin/env bash
# Install or upgrade the grocery price tracker on Ubuntu/Debian.
#
#   sudo bash install.sh [LAN_CIDR] [--replace-data]
#
# Run from the directory holding grocery-tracker, grocery.service,
# grocery-backup.service and grocery-backup.timer (and optionally grocery.db).
#
# LAN_CIDR (e.g. 192.168.1.0/24) limits the app's port to your local network
# when ufw is active.
#
# If grocery.db is present next to this script (build.ps1 -IncludeData), it is
# imported when the VM has no database yet. An existing VM database is only
# replaced with --replace-data, and is backed up first.
set -euo pipefail

if [[ $EUID -ne 0 ]]; then
  echo "Run as root: sudo bash $0 [LAN_CIDR] [--replace-data]" >&2
  exit 1
fi

SRC="$(cd "$(dirname "$0")" && pwd)"
PORT=80
OLD_PORTS="8080 5001"   # earlier versions used these; their firewall rules are removed
DATA_DIR=/var/lib/grocery
DB="$DATA_DIR/grocery.db"
BIN=/opt/grocery/grocery-tracker

LAN_CIDR=""
REPLACE_DATA=0
for arg in "$@"; do
  case "$arg" in
    --replace-data) REPLACE_DATA=1 ;;
    -*) echo "unknown option: $arg" >&2; exit 1 ;;
    *) LAN_CIDR="$arg" ;;
  esac
done

for f in grocery-tracker grocery.service grocery-backup.service grocery-backup.timer; do
  [[ -f "$SRC/$f" ]] || { echo "missing $SRC/$f" >&2; exit 1; }
done

# System user with no login shell.
if ! id grocery >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin grocery
fi

install -d -m 0755 /opt/grocery
install -d -m 0750 -o grocery -g grocery "$DATA_DIR" "$DATA_DIR/backups"

# Back up the existing database before an upgrade.
BACKUP_OK=0
if [[ -f "$DB" && -x "$BIN" ]]; then
  echo "Backing up existing database..."
  if runuser -u grocery -- "$BIN" backup -db "$DB" -dir "$DATA_DIR/backups" -keep 14; then
    BACKUP_OK=1
  fi
fi

# Port 80 must be free (e.g. no Apache or Nginx already listening on it).
if command -v ss >/dev/null 2>&1; then
  holder="$(ss -Hltnp "sport = :$PORT" 2>/dev/null | grep -v '"grocery-tracke' || true)"  # our own app (kernel truncates names to 15 chars)
  if [[ -n "$holder" ]]; then
    echo "Port $PORT is already in use by another program:" >&2
    echo "$holder" >&2
    echo "Stop/disable it first (e.g. sudo systemctl disable --now apache2 nginx), then rerun." >&2
    exit 1
  fi
fi

install -m 0755 "$SRC/grocery-tracker" "$BIN.new"
mv -f "$BIN.new" "$BIN"
install -m 0644 "$SRC/grocery.service" "$SRC/grocery-backup.service" "$SRC/grocery-backup.timer" /etc/systemd/system/
systemctl daemon-reload

# Import shipped data.
import_db() {
  systemctl stop grocery.service 2>/dev/null || true
  rm -f "$DB-wal" "$DB-shm"
  install -m 0640 -o grocery -g grocery "$SRC/grocery.db" "$DB"
  echo "Imported data: $(runuser -u grocery -- "$BIN" count -db "$DB")"
}
if [[ -f "$SRC/grocery.db" ]]; then
  if [[ ! -f "$DB" ]]; then
    import_db
  elif [[ $REPLACE_DATA -eq 1 ]]; then
    if [[ $BACKUP_OK -ne 1 ]]; then
      echo "Refusing to replace $DB: backing it up failed." >&2
      exit 1
    fi
    echo "Replacing the VM database (previous copy is in $DATA_DIR/backups)."
    import_db
  else
    echo "WARNING: grocery.db was shipped but the VM already has data; keeping the VM data." >&2
    echo "         VM has: $(runuser -u grocery -- "$BIN" count -db "$DB")" >&2
    echo "         To overwrite it with the shipped copy, rerun with --replace-data." >&2
  fi
fi

systemctl enable grocery.service grocery-backup.timer
systemctl restart grocery.service
systemctl start grocery-backup.timer

# Firewall: only if ufw is installed and active.
if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "Status: active"; then
  if [[ -n "$LAN_CIDR" ]]; then
    ufw allow from "$LAN_CIDR" to any port "$PORT" proto tcp comment "grocery-tracker"
    for old in $OLD_PORTS; do
      ufw delete allow from "$LAN_CIDR" to any port "$old" proto tcp >/dev/null 2>&1 || true
    done
  else
    echo "ufw is active: pass your LAN range (e.g. 192.168.1.0/24) to open port $PORT," >&2
    echo "or run: sudo ufw allow from <LAN_CIDR> to any port $PORT proto tcp" >&2
  fi
fi

sleep 1
healthy() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1
  else
    systemctl is-active --quiet grocery.service
  fi
}
if healthy; then
  IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
  echo "grocery-tracker is running: http://${IP:-<vm-ip>}/"
else
  echo "Service did not answer yet. Check: systemctl status grocery; journalctl -u grocery -n 50" >&2
  exit 1
fi
