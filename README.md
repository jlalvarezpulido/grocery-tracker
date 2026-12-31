# Grocery Price Tracker

A small self-hosted web app for recording what you pay for groceries and seeing how prices change over time and between stores. One Go binary, one SQLite file, no JavaScript build, no external services.

- **Add purchases**: enter a receipt (store and date once, then each item with quantity and price paid). New products and stores are created as you type them.
- **Dashboard**: latest unit price of each product and whether it went up or down since the last purchase.
- **Product page**: unit-price chart per store, low/avg/high, cheapest store, full history.
- **Purchases**: filter by product, store and date range; edit or delete.
- **Export**: all purchases as CSV (footer link, `/export.csv`).

Prices are stored as integer cents. Unit price = price paid ÷ quantity, in the product's unit (each, lb, gal…).

## Run locally (Windows/macOS/Linux)

```powershell
go run . -addr 127.0.0.1:5001 -db .\dev.db
```
Open http://localhost:5001.

Tests: `go test ./...`

## Deploy to the Ubuntu/Debian VM

Nothing is compiled on the VM: `build.ps1` cross-compiles a static Linux binary on Windows, and the files travel over SSH (`scp`/`ssh` are built into Windows 10/11). The VM needs only `openssh-server` (default on Ubuntu Server; otherwise `sudo apt install openssh-server`).

**One command** (replace the user, VM address and your LAN range):
```powershell
.\deploy.ps1 -Target user@192.168.1.50 -Lan 192.168.1.0/24
```
It runs the tests, builds `dist\`, copies it to the VM, runs `install.sh` with sudo (you'll be asked for your password), and cleans up. `install.sh`:
- creates a `grocery` system user, `/opt/grocery/` (binary) and `/var/lib/grocery/` (database + backups)
- installs and starts the `grocery` systemd service on port 80 (starts on boot, restarts on failure). It runs as the unprivileged `grocery` user and is granted only `CAP_NET_BIND_SERVICE` to use port 80. If another web server (Apache/Nginx) already holds port 80, the script stops and tells you.
- enables a nightly backup timer (03:15, keeps the last 14 copies in `/var/lib/grocery/backups`)
- if `ufw` is active, allows port 80 only from the LAN range you pass

Then open `http://<vm-ip>/` from any device on your network.

No Nginx/Apache is needed: the Go binary is a complete web server (it serves the pages, CSS/JS and talks to SQLite itself). Add a reverse proxy only if you later want HTTPS, a login, or several sites on one machine. Locally the app defaults to port 5001 so it won't clash with anything on Windows.

**Upgrading:** run the same command again. The database is backed up first, then the binary is swapped and the service restarted. Schema migrations run automatically at startup.

**Manual equivalent** (if you'd rather not use `deploy.ps1`):
```powershell
.\build.ps1                     # add -IncludeData to ship your local entries
scp -r dist user@VM:/tmp/grocery-deploy
ssh -t user@VM "sudo bash /tmp/grocery-deploy/install.sh 192.168.1.0/24; rm -rf /tmp/grocery-deploy"
```

**Skip password prompts (optional):** `ssh-keygen` once, then
`type $env:USERPROFILE\.ssh\id_ed25519.pub | ssh user@VM "mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys"`.

### Moving your local data to the VM
Entries you made locally live in `dev.db`; the VM starts with an empty database unless you ship it.
- **First deploy:** add `-IncludeData` to `deploy.ps1` (or `build.ps1`). A consistent snapshot of `dev.db` is taken (safe while the local app runs) and imported on the VM, which prints how many purchases arrived.
- **VM already has data:** the shipped copy is ignored with a warning, so nothing is overwritten by accident. To overwrite the VM data deliberately, add `-ReplaceData` (or `--replace-data` to `install.sh`); the previous VM database is backed up to `/var/lib/grocery/backups` first.
- The app cannot merge two databases, so after moving, enter purchases on the VM only.
- **VM → local** (e.g. to try something on a copy): `scp user@VM:/var/lib/grocery/backups/grocery-<newest>.db .\dev.db` (stop the local app first).

### Useful commands on the VM
```bash
systemctl status grocery                 # is it running?
journalctl -u grocery -f                 # live request log
sudo systemctl start grocery-backup      # back up now
ls /var/lib/grocery/backups
```

### Restore a backup
```bash
sudo systemctl stop grocery
sudo cp /var/lib/grocery/backups/grocery-YYYYMMDD-HHMMSS.db /var/lib/grocery/grocery.db
sudo rm -f /var/lib/grocery/grocery.db-wal /var/lib/grocery/grocery.db-shm
sudo chown grocery:grocery /var/lib/grocery/grocery.db
sudo systemctl start grocery
```

### Configuration
Environment variables in `/etc/systemd/system/grocery.service` (then `sudo systemctl daemon-reload && sudo systemctl restart grocery`):

| Variable  | Default | Meaning |
|-----------|---------|---------|
| `ADDR`    | `:5001` (service: `:80`) | listen address, e.g. `127.0.0.1:5001` behind a reverse proxy |
| `DB_PATH` | `grocery.db` (service: `/var/lib/grocery/grocery.db`) | SQLite file |

The currency symbol is the `currency` constant in `internal/web/format.go`.

## Security note
There is no login: anyone who can reach the app can view and change data. That is fine on a trusted home LAN with the firewall rule above. Before exposing it beyond your network, put it behind a reverse proxy (Nginx or Caddy) with HTTPS and authentication, and set `ADDR=127.0.0.1:5001`.

## Layout
```
main.go                    server + `backup` subcommand
internal/db/               SQLite open, embedded migrations, backups (VACUUM INTO)
internal/store/            queries and price statistics
internal/web/              handlers, html templates, SVG chart, static CSS/JS (all embedded)
deploy/                    systemd units and install.sh
```
