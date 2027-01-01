# Crossbeam

Crossbeam is a bulletin board for an amateur radio station, by K5LEB. You write a note once. A station that connects can read it. The same note can later become a NomadNet page.

A Technician license is enough to begin. You can have a working board on this computer before a radio is plugged in.

This is not the Rust library of the same name. The license is GPL-3.0-or-later. See `LICENSE`. Changes are listed in `CHANGELOG.md`. This page describes version 0.13.1.

## Start here

New to Crossbeam? Follow [From install to first connect](docs/quick-start.md). It takes you through the whole setup on one page. If something fails, see [troubleshooting](docs/troubleshooting.md).

1. [Install Crossbeam](docs/install.md) and open the panel.
2. [Save your callsign and write one bulletin](docs/start.md).
3. [Use the panel](docs/panel.md): Bulletins, Compose, Mail, Prompt, Heard, and Connect.
4. [Turn the radio on](docs/radio.md) when you are ready. The panel wizard sets Graywolf at 1200 baud after you confirm each step. The frequency box is separate, under Radio dial on Settings.

A station that connects types `?`, then `LIST`, then `READ 1`, then `BYE`. `?` also lists `SP`, `LM`, `RM`, `KM`, and `HEARD`. Prompt in the panel runs those same words on this computer.

Examples in these pages use `N0CALL` as a placeholder. Type the callsign on your license.

The full list of guides is [docs/README.md](docs/README.md).

## Install

The Debian package installs Crossbeam and Graywolf on a 64-bit PC or on 64-bit Raspberry Pi OS. It does not start Crossbeam. Graywolf's service is enabled and stays stopped until you start it. Run these commands on each computer before the first install. After Crossbeam starts, the first page in the browser sets the sysop password. The rules are in [docs/install.md](docs/install.md).

```bash
sudo install -d -m 0755 /etc/apt/keyrings
wget -O /tmp/crossbeam.asc https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam-archive-key.asc
wget -O /tmp/crossbeam.list https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam.list
gpg --show-keys /tmp/crossbeam.asc
sudo install -m 0644 /tmp/crossbeam.asc /etc/apt/keyrings/crossbeam.asc
sudo install -m 0644 /tmp/crossbeam.list /etc/apt/sources.list.d/crossbeam.list
sudo apt update
sudo apt install crossbeam
```

The fingerprint `gpg` prints is `E6B7A9B54B63A15E37C0979FC4B7FFE1AB0D6034`.

Start the service, then open the panel in a browser on this computer:

```bash
sudo systemctl enable --now crossbeam
```

[https://127.0.0.1:8443](https://127.0.0.1:8443)

The certificate is self-signed, so the browser warns once. The first page sets the sysop password. From another computer on the same network, use `https://` and this computer's address, with port 8443. A browser on another computer first asks for a one-time setup code. Find it in the service log on the Crossbeam computer (`sudo journalctl -u crossbeam -b`, on the line that starts with `setup code`) or run `crossbeam status --socket /run/crossbeam/crossbeam.sock` there.

When another program is already using port 8443, Crossbeam exits and the panel stays closed. The service tries again every 2 seconds. The log says `listen tcp 0.0.0.0:8443: bind: address already in use`. Stop the service, save a free port, and start it again:

```bash
sudo systemctl stop crossbeam
sudo -u crossbeam crossbeam settings set admin.listen 0.0.0.0:8444 --state /var/lib/crossbeam
sudo systemctl start crossbeam
```

Both `0.0.0.0:8444` and `[::]:8444` listen on every interface over IPv4 and IPv6. See [docs/ports.md](docs/ports.md#ipv4-and-ipv6). On this computer, open [https://127.0.0.1:8444](https://127.0.0.1:8444). The port can be any number from 1 to 65535. When the panel is already open, change Panel address, save, and restart the service. The page stays on the old port until that restart.

On a computer that already has the archive:

```bash
sudo apt update
sudo apt install --only-upgrade crossbeam
sudo systemctl restart crossbeam
```

That upgrade also installs Graywolf when it is not already installed. `sudo apt upgrade` also upgrades every other pending package. The package does not restart Crossbeam, so restart it yourself after that command.

A fresh install is already set to these ports. The panel uses port 8443 on all network interfaces (`0.0.0.0`). Telnet uses `0.0.0.0:8010`. FBB-style TCP uses `0.0.0.0:8011`. TCP KISS uses `127.0.0.1:8001`. Those open after the callsign is saved and the service is restarted. Clear a box to turn that port off. AGW is Graywolf's port `0.0.0.0:8000`. Turn it on in Graywolf. The radio stays quiet until Graywolf has a channel. The FCC lookup is advisory and only logged.

Peer forwarding over the AX/UDP link, telnet, and FBB TCP trusts the peer's IP address. Use it on a trusted LAN or VPN only, not on the open internet. See [docs/peers.md](docs/peers.md) and [docs/link.md](docs/link.md).

## What you can add later

The packet link, NET/ROM, NomadNet, MeshCore, and the assistant stay off while their settings are empty. Telnet, forwarding, and the modem address are already filled in. They open after the callsign is saved and the service is restarted. The radio stays quiet until Graywolf answers on port 8001.

| When you want it | Where to read |
| --- | --- |
| Ports, and which ones to allow through a firewall | [docs/ports.md](docs/ports.md) |
| Fixing a problem | [docs/troubleshooting.md](docs/troubleshooting.md) |
| The panel, the password, and the first commands | [docs/install.md](docs/install.md), [docs/start.md](docs/start.md) |
| Bulletins, mail, Prompt, Heard, and Connect | [docs/panel.md](docs/panel.md) |
| The radio wizard, then Graywolf on 1200 baud | [docs/radio.md](docs/radio.md), then [docs/graywolf.md](docs/graywolf.md) |
| A direct connection to one other node | [docs/link.md](docs/link.md) |
| Callers who use a telnet program | [docs/peers.md](docs/peers.md) |
| Sending the bulletins to another BBS | [docs/bulletin.md](docs/bulletin.md) |
| A route through a neighbor station | [docs/netrom.md](docs/netrom.md) |
| The same bulletin as a NomadNet page | [docs/pages.md](docs/pages.md) |
| A MeshCore radio that answers LIST and READ | [docs/meshcore.md](docs/meshcore.md) |
| A pinned MeshCore or Reticulum user posting through this station | [docs/identity.md](docs/identity.md) |
| An AI assistant on the station prompt | [docs/ai.md](docs/ai.md) |
| Every setting, with its explanation | [docs/settings.md](docs/settings.md) |

## Words on this page

| Word | Meaning |
| --- | --- |
| Callsign | The address on your amateur license. It is the address of this station. |
| Bulletin | A note stored on the board. |
| Prompt | The line a connected station sees. It ends with `>`. |
| Sysop | The operator who signs in to the panel. |
| Modem | The program that turns text into packet tones. Graywolf is the supported one. |
| KISS | The plain connection between Crossbeam and that modem. |
| AX.25 | The packet connection a station uses to reach the prompt. |

## What this version includes

The panel is HTTPS, on an address of this computer, with one sysop login and no default password. The first visit sets that password. The same settings can be changed in the browser and with the `crossbeam` command. An empty box leaves that part off. Faint text in a box is an example. The i beside a box explains it.

Compose shows the packet bulletin and the NomadNet page for one article before you save it.

| Piece | What it does |
| --- | --- |
| Article store | One copy of each note. The format is [docs/article.md](docs/article.md). |
| AX/UDP link | `crossbeam connect` reaches another node's prompt. Port 10093 is the usual choice. A listed station is dialed directly. |
| Telnet | A station in `telnet.peers` is dialed over telnet. |
| NET/ROM | A station a listed neighbor has announced is reached across more than one hop. Frozen until after 1.0. |
| KISS radio | When `kiss.tnc` is set, a station with no listing and no route is dialed at 1200 baud. The panel Connect page uses the radio even when the callsign is also listed another way. |
| FBB bulletins | `crossbeam bulletin send` publishes stored articles and takes the peer's bulletins. It uses FBB TCP when the station is in `fbb.peers` and not in `link.peers`. |
| NomadNet pages | `crossbeam page publish` writes each article into a pages directory. `crossbeam page ingest` reads a page back. The article stays in the store when that directory is unavailable. |
| MeshCore | When `mesh.device` is set, a companion radio announces the station callsign. A MeshCore user messages it like any other contact. `LIST` and `READ` use the same store. |
| AI assistant | When `ai.enabled` is on, a caller types `AI` at the prompt and chats with a model on your own network. MeshCore and Reticulum can reach it after you approve each sender. Frozen until after 1.0. |
| MCP | `crossbeam mcp` serves the store over standard input and output. It can preview an article and report the panel address. It does not open a network port. Its write tools are on by default and are frozen until after 1.0. |
| Radio dial | The settings page can choose a plugged-in radio and set its frequency and mode. Hamlib does that. Graywolf still sends the audio and keys the transmitter. |
| Personal mail | `SP` sends one line to a callsign. `LM`, `RM`, and `KM` list, read, and delete that caller's mail. It is not a bulletin. |
| Heard | Callsigns the radio path decoded, on `HEARD` and the Heard page. Choosing one fills Connect and does not key the radio. |
| One digipeater | Connect can name one station in Via. An empty Via is a direct call. This station does not digipeat. |
| Age review | Bulletins older than a number of days. Nothing is deleted until checked rows are deleted. |
| Who is connected | Bulletins and Connect show the callsign, `radio`, `telnet`, or `AX/UDP`, and since when. |
| Identities | A MeshCore or Reticulum user pins a callsign with `CALL`. A pinned `SEND` is stored as this station's callsign, with an attribution line. |

Crossbeam does not modulate audio, and it does not start NomadNet. The radio wizard starts Graywolf only after you confirm that step. The package installs Graywolf beside it and leaves that service stopped until then. The FCC license lookup is advisory: it is logged and never keeps the radio off the air. 9600 baud is not a supported mode. The package installs `/usr/bin/crossbeam` and does not enable the Crossbeam service.

## AI assistant

A caller types `AI` and chats with Ollama, or with an OpenAI-compatible server such as Open WebUI. It is off until you turn `ai.enabled` on. By default only callers heard over the radio, whose licenses the FCC lookup confirmed, may use it. Replies are short, plain text, paged for 1200 baud, filtered for Part 97, and logged for the control operator. `/EXIT` returns to the prompt. `BYE` disconnects.

```bash
ollama pull llama3.2:3b
sudo -u crossbeam crossbeam ai test --state /var/lib/crossbeam
sudo -u crossbeam crossbeam settings set ai.enabled true --state /var/lib/crossbeam
```

The defaults are Ollama on this computer at `http://127.0.0.1:11434` and the model `llama3.2:3b`. Setup, safeguards, and limits are in [docs/ai.md](docs/ai.md).

## MCP

The package includes a local MCP server. It uses standard input and standard output. On a machine where the service is installed:

```bash
sudo -u crossbeam crossbeam mcp --state /var/lib/crossbeam --socket /run/crossbeam/crossbeam.sock
```

It can list and read articles, preview the packet bulletin and the NomadNet page, save or delete an article, publish and ingest pages, and report the callsign, the version, which parts are on, and the panel address. It does not change settings, dial a station, or send a bulletin. The operating system user who starts it is the only access control. Details are in [docs/mcp.md](docs/mcp.md).

## From a checkout

Cloning the repository does not install the program. The apt archive is `apt/`. [docs/install.md](docs/install.md) adds that archive. The plan is [docs/PLAN.md](docs/PLAN.md). The manual service file is `deploy/crossbeam.service`.

```bash
go test ./...
go run ./cmd/crossbeam version
```
