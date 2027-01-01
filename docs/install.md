# Install

This page puts Crossbeam on a Debian, Ubuntu, or 64-bit Raspberry Pi OS computer and opens the panel. After you sign in, [start.md](start.md) is the next hour: save your callsign and write one bulletin. The pages after that are [panel.md](panel.md). The radio can wait. That hour is [radio.md](radio.md). The same modem setup by hand is [graywolf.md](graywolf.md).

The package installs Crossbeam and Graywolf. Graywolf is the modem. Its service is enabled and stays stopped until you start it, and it has no radio channel yet, so it does not key a transmitter. Crossbeam's own service stays off until you start it. The first page in the browser sets the password. The package does not change any other packet service on the machine.

The archive is `amd64` and `arm64`. A 64-bit PC uses `amd64`. A Raspberry Pi running 64-bit Raspberry Pi OS uses `arm64`. This archive has no 32-bit package. Use the 64-bit image.

| Command | What it does |
| --- | --- |
| `apt update` | Reads the archive |
| `apt install crossbeam` | Installs Crossbeam and Graywolf |
| `apt install --only-upgrade crossbeam` | Installs a newer Crossbeam, and installs Graywolf when it is missing |
| `apt upgrade` | Installs a newer Crossbeam and also upgrades every other pending package |

## Package

```bash
sudo install -d -m 0755 /etc/apt/keyrings
wget -O /tmp/crossbeam.asc https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam-archive-key.asc
wget -O /tmp/crossbeam.list https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam.list
```

The signing key fingerprint is `E6B7A9B54B63A15E37C0979FC4B7FFE1AB0D6034`. Check the downloaded key before you install it:

```bash
gpg --show-keys /tmp/crossbeam.asc
```

The fingerprint in that output is `E6B7A9B54B63A15E37C0979FC4B7FFE1AB0D6034`.

```bash
sudo install -m 0644 /tmp/crossbeam.asc /etc/apt/keyrings/crossbeam.asc
sudo install -m 0644 /tmp/crossbeam.list /etc/apt/sources.list.d/crossbeam.list
sudo apt update
sudo apt install crossbeam
```

The package does four things, and then it stops:

- It adds the `crossbeam` user.
- It creates `/var/lib/crossbeam` at mode `0700`.
- It installs `/usr/lib/systemd/system/crossbeam.service`.
- It does not enable the service, and it does not start it.

Installing it also installs Graywolf 0.14.14, the modem. Graywolf's package enables `graywolf.service` and does not start it. Start that service when you are ready for the radio hour. Its page is port 8080 on this computer. Set a password on the first visit. The page is reachable from other computers on your network until you do.

Graywolf's source for this version is <https://github.com/chrissnell/graywolf/archive/refs/tags/v0.14.14.tar.gz>. Its license is GPL-2.0. Crossbeam stays GPL-3.0-or-later. The two programs stay separate.

Start Crossbeam, then set the sysop password on the first page in the browser.

Removing the package leaves the state directory in place. Purging the package removes the `crossbeam` user and group and still leaves that directory. Installing the package again gives that directory, and the files inside it, to the new `crossbeam` user. Copy `/var/lib/crossbeam` first if you want to keep the database, the TLS key, and the settings, and put that copy back before the service starts. The restored files must belong to the `crossbeam` user; see [Backup and restore](#backup-and-restore). After a purge, add each operator to the new `crossbeam` group again. The package does not remember who was in the old group.

The unit in the package uses `/usr/bin/crossbeam`. Leave `deploy/crossbeam.service` where it is. Copying it to `/etc/systemd/system` would override the packaged unit, and that copy still expects `/usr/local/bin/crossbeam`.

When a newer package is in the archive, this installs that package and leaves the rest of the system as it is:

```bash
sudo apt update
sudo apt install --only-upgrade crossbeam
sudo systemctl restart crossbeam
```

`sudo apt upgrade` installs the newer Crossbeam and also upgrades every other pending package. The package does not restart the service, so restart it after that command too.

## Backup and restore

Stop Crossbeam before copying its state, so the database is not changing during the copy:

```bash
sudo systemctl stop crossbeam
sudo cp -a /var/lib/crossbeam /root/crossbeam-backup
sudo systemctl start crossbeam
```

The backup contains the TLS private key and the password hash, so keep it private. To restore a backup, stop Crossbeam and put the saved directory back at `/var/lib/crossbeam`. A copy restored with `sudo cp` can belong to root, and the service then cannot read it. Give the restored directory and everything in it to the `crossbeam` user, then start the service:

```bash
sudo chown -R crossbeam:crossbeam /var/lib/crossbeam
sudo chmod 0700 /var/lib/crossbeam
sudo systemctl start crossbeam
```

## Password

Start the service, open the panel, and set the password on the first page. There is no default. The page lists the rules:

- Use at least 8 characters.
- Spaces are kept. A control character is not allowed.
- Use at most 72 bytes.
- Type the same password in both boxes.

Until a password is saved, the first page opens without a code only in a browser on the same computer, at `https://127.0.0.1:8443`. If you open it from another computer, the page asks for a one-time setup code first. Crossbeam makes that code each time it starts with no password saved. The code is in the service log, on a line that starts with `setup code`:

```bash
sudo journalctl -u crossbeam -b
```

The status command shows it too, when it talks to the running service:

```bash
crossbeam status --socket /run/crossbeam/crossbeam.sock
```

Type the code on the page, and the password form opens. The code stops working as soon as a password is saved, and a restart makes a new one. The next visit asks you to sign in with the password.

The command can also set the first password, before anyone opens the page, and it can change the password later. It asks twice and does not save the password when the two entries differ. It is not stored in the command line.

```bash
sudo -u crossbeam crossbeam sysop password --state /var/lib/crossbeam
```

## Service

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now crossbeam
```

The service listens on every interface at port 8443 when `admin.listen` is empty, and on the saved address when one is set. It keeps the state directory at mode `0700` and creates files with umask `0077`. The Unix socket is `/run/crossbeam/crossbeam.sock`, mode `0660`, so a user in the `crossbeam` group can use the command without reading the database.

```bash
sudo usermod -aG crossbeam "$USER"
```

Group membership applies to new logins.

## Open the panel

`systemctl status crossbeam` and the service log show the panel URL and the certificate fingerprint. The same lines are printed by:

```bash
crossbeam status --socket /run/crossbeam/crossbeam.sock
```

On this computer, open [https://127.0.0.1:8443](https://127.0.0.1:8443). The certificate is self-signed, so the browser warns until you trust that fingerprint. The first page sets the sysop password. Later visits sign in with that password.

The panel listens on every interface on port 8443. Another computer on the same network opens `https://` and the address of this computer, with that port. See [ports.md](ports.md) for the firewall rules if another computer cannot reach it. The first hour after that sign-in is `docs/start.md`: save the station callsign and write one bulletin.

When another program is already using port 8443, Crossbeam exits and the panel stays closed. The service tries again every 2 seconds. The log says `listen tcp 0.0.0.0:8443: bind: address already in use`. Stop the service, save a free port, and start it again:

```bash
sudo systemctl stop crossbeam
sudo -u crossbeam crossbeam settings set admin.listen 0.0.0.0:8444 --state /var/lib/crossbeam
sudo systemctl start crossbeam
```

Both `0.0.0.0:8444` and `[::]:8444` listen on every interface over IPv4 and IPv6. See [ports.md](ports.md#ipv4-and-ipv6). On this computer, open [https://127.0.0.1:8444](https://127.0.0.1:8444). The port can be any number from 1 to 65535. When the panel is already open, change Panel address, save, and restart the service. The page stays on the old port until that restart.

To choose one address instead of every interface:

```bash
sudo -u crossbeam crossbeam settings set admin.listen 192.168.1.20:8443 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
```

Use an address of this machine. A public address is rejected until you set `admin.public` to `true` and restart.

## AX/UDP link

The link stays off until you set it. Use an address of this machine. 10093 is the usual port. List the other station, and have that station list this one. Then a terminal on either side can reach the other prompt. The frames are readable text. Details are in `docs/link.md`.

```bash
sudo -u crossbeam crossbeam settings set station.callsign N0CALL --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set link.listen 192.168.1.20:10093 --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set link.peers W1AW-1@192.168.1.21:10093 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
crossbeam connect W1AW-1 --socket /run/crossbeam/terminal.sock
```

`?` lists the commands, including `SP`, `LM`, `RM`, `KM`, and `HEARD`. `LIST` lists the bulletins. `READ` and a number reads one. `BYE` disconnects. The panel Prompt page runs those same commands on this computer. The terminal socket is mode `0660`, next to the admin socket, so a user in the `crossbeam` group can connect without reading the state directory.

## Radio

A fresh install sets `kiss.tnc` to `127.0.0.1:8001`. Crossbeam dials that TCP KISS port. It does not modulate audio. Graywolf is already installed and stays stopped until you confirm the radio wizard step that starts it. That wizard sets a 1200 baud AFSK channel in modem mode, listens for KISS on `127.0.0.1:8001`, turns connected mode on, and leaves the digipeater and iGate off. You do not have to open port 8080. The same setup by hand is `docs/graywolf.md`. On Graywolf's AGW page, listen on `0.0.0.0:8000` and turn it on. Crossbeam does not open the AGW port. The FCC lookup of this station and the other station is advisory. It is logged and never keeps the radio quiet. The checklist for the day a radio is plugged in is in `docs/radio.md`.

The package depends on `libhamlib-utils`. Plug the radio in, then choose its model, the USB port under `/dev/serial/by-id`, the frequency in MHz, and the mode. The USB devices section of the settings page, or `crossbeam devices`, shows which port is which. Saving those settings tunes the radio. An empty `radio.model` leaves the radio alone. Graywolf still sends the audio and keys the transmitter. The package adds the `crossbeam` user to the `dialout` group when that group exists. The group applies the next time the service starts.

```bash
sudo -u crossbeam crossbeam settings set kiss.tnc 127.0.0.1:8001 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
```

`--kiss` on `crossbeam serve` uses another address for one start and does not change the saved setting.

## Telnet and FBB TCP

Telnet and forwarding listen on every interface over IPv4 and IPv6 after the callsign is saved and the service is restarted. Telnet is port 8010. Forwarding is port 8011. Those are the ports a Direwolf bulletin board uses. The bytes are cleartext. Clear an address to turn that port off. Peer forwarding trusts the peer's IP address, so use it on a trusted LAN or VPN only. Details are in `docs/peers.md`, and firewall rules are in [ports.md](ports.md).

```bash
sudo -u crossbeam crossbeam settings set telnet.listen 0.0.0.0:8010 --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set telnet.peers W1AW-1@192.168.1.21:8010 --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set fbb.listen 0.0.0.0:8011 --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set fbb.peers W1AW-1@192.168.1.21:8011 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
```

## Bulletins

With the link up, forward every stored article to a listed station and take the bulletins that station offers back:

```bash
crossbeam bulletin send W1AW-1 --socket /run/crossbeam/terminal.sock
```

The exchange is ASCII FBB. Details, including the bulletin id and the checksum, are in `docs/bulletin.md`.

## Pages

NomadNet keeps its own pages directory. Point `nomad.pages` at that directory when it exists. An empty value leaves articles in the store. Crossbeam writes one normal `.mu` file per article and reads pages back. The service umask is `0077`. A page written by Crossbeam is still mode `0644`, so NomadNet can read it.

```bash
sudo -u crossbeam crossbeam settings set --state /var/lib/crossbeam nomad.pages /var/lib/nomadnetwork/storage/pages
sudo -u crossbeam crossbeam page publish --state /var/lib/crossbeam
sudo -u crossbeam crossbeam page ingest --state /var/lib/crossbeam
```

Details are in `docs/pages.md`.

## MeshCore

MeshCore stays off until `mesh.device` is a companion radio on `/dev/ttyACM`, `/dev/ttyUSB`, or `/dev/serial/by-id/`. `crossbeam devices` lists the USB serial ports, and `crossbeam devices --detect` finds the one with a companion on it. The radio stays in companion firmware. The station announces its callsign, and a MeshCore user messages it like any other contact. A direct message can send `LIST` and `READ`, and the list is the same article store as the packet prompt and the NomadNet pages. A plain sentence gets a short reply in that thread. A channel message is ignored. The port is opened the next time the service starts. Details are in `docs/meshcore.md`.

```bash
sudo -u crossbeam crossbeam settings set mesh.device /dev/ttyACM0 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
```

## MCP

`crossbeam mcp` reads and writes the article store, publishes and ingests NomadNet pages, and can report the panel address. The session is standard input and standard output. It does not open a port. The state directory is mode `0700`, so run it as the user who owns that directory. Details are in `docs/mcp.md`.

```bash
sudo -u crossbeam crossbeam mcp --state /var/lib/crossbeam --socket /run/crossbeam/crossbeam.sock
```

## Offline

The article store, the settings, and the admin panel on the LAN do not need a default route. A hostname in `admin.listen` is resolved once when the service starts, and the panel binds those addresses. If that lookup fails, the service does not start. Use an IP address when the machine must boot with no DNS.

## From a checkout

These steps install a binary you built yourself. They do not add the apt archive, so `apt upgrade` will not move that binary forward.

```bash
go build -o crossbeam ./cmd/crossbeam
sudo install -m 0755 crossbeam /usr/local/bin/crossbeam
sudo useradd --system --home /var/lib/crossbeam --shell /usr/sbin/nologin crossbeam
sudo mkdir -p /var/lib/crossbeam
sudo chown crossbeam:crossbeam /var/lib/crossbeam
sudo chmod 0700 /var/lib/crossbeam
sudo cp deploy/crossbeam.service /etc/systemd/system/crossbeam.service
```

`deploy/crossbeam.service` expects `/usr/local/bin/crossbeam`. Start the service, then set the password on the first page in the browser.

## Files

| Path | What it is |
| --- | --- |
| `/usr/local/bin/crossbeam` | The program, for the manual install |
| `/usr/bin/crossbeam` | The program, for the Debian package |
| `/etc/apt/keyrings/crossbeam.asc` | The apt signing key |
| `/etc/apt/sources.list.d/crossbeam.list` | The apt archive |
| `/var/lib/crossbeam` | State directory, mode `0700` |
| `/var/lib/crossbeam/crossbeam.db` | Articles, settings, and the password hash |
| `/var/lib/crossbeam/tls/` | The panel certificate and private key |
| `/run/crossbeam/crossbeam.sock` | Local command socket |
| `/etc/systemd/system/crossbeam.service` | The service, for the manual install |
| `/usr/lib/systemd/system/crossbeam.service` | The service, for the Debian package |

Settings are listed in `docs/settings.md`. Article text is described in `docs/article.md`.
