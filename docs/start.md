# Start here

Crossbeam is a bulletin board for an amateur radio station. You write a note on this computer. Another station can call yours and read it. The same note can later become a page for NomadNet. None of that has to be set up before the board exists.

This page is the first hour. It ends when your callsign is saved and one bulletin is on the board. Install first, with [install.md](install.md). The radio is the hour after this one. After the callsign and one bulletin, the panel offers the radio wizard. The checklist is in [radio.md](radio.md). The manual modem pages stay in [graywolf.md](graywolf.md). The other documents are for a station that is already running. The list is [README.md](README.md).

Leave a setting empty to turn that part off. A fresh install already fills in telnet `0.0.0.0:8010`, forwarding `0.0.0.0:8011`, and TCP KISS `127.0.0.1:8001`. After the callsign is saved and the service is restarted, those ports open. Clear a box to turn that part off. AGW `0.0.0.0:8000` is Graywolf's port. Turn it on there.

For all the steps on a single page, including the first radio connection, see [quick-start.md](quick-start.md).

## What you need

You need a computer running Debian or Ubuntu, and the amateur callsign on your license. You do not need a radio, a modem, or another station for this hour.

A Technician license is enough. The callsign on that license is the address of this station.

## Install

Install the package by the steps in `docs/install.md`. Then start the service.

```bash
sudo systemctl enable --now crossbeam
```

## Open the panel

The service log prints the panel address and the certificate fingerprint. The same lines come from:

```bash
crossbeam status --socket /run/crossbeam/crossbeam.sock
```

On this computer, open [https://127.0.0.1:8443](https://127.0.0.1:8443). The certificate is self-signed, so the browser warns once. Compare the fingerprint it shows with the one in the log, then continue.

The first page sets the sysop password. Use at least 8 characters and type it in both boxes. Spaces are kept. A control character is not allowed, and the password can be at most 72 bytes. The page lists those rules. There is no default. The next visit signs in with that password.

If your browser is on the same computer as Crossbeam, at [https://127.0.0.1:8443](https://127.0.0.1:8443), the page opens right away. If you open the panel from another computer, the page asks for a setup code first. That stops someone else on your network from setting the password before you do. To find the code, look in the service log on the Crossbeam computer (`sudo journalctl -u crossbeam -b`) for the line that starts with `setup code`, or run `crossbeam status --socket /run/crossbeam/crossbeam.sock` there. Type the code, and the password form opens. The code stops working once the password is saved.

The panel listens on every interface on port 8443. Open `https://` and the address of this computer, with that port. The log prints one address you can use. Another computer on the same network uses that address.

When another program is already using port 8443, Crossbeam exits and the panel stays closed. The service tries again every 2 seconds. The log says `listen tcp 0.0.0.0:8443: bind: address already in use`. Stop the service, save a free port, and start it again:

```bash
sudo systemctl stop crossbeam
sudo -u crossbeam crossbeam settings set admin.listen 0.0.0.0:8444 --state /var/lib/crossbeam
sudo systemctl start crossbeam
```

Both `0.0.0.0:8444` and `[::]:8444` listen on every interface over IPv4 and IPv6. See [ports.md](ports.md#ipv4-and-ipv6). On this computer, open [https://127.0.0.1:8444](https://127.0.0.1:8444). The port can be any number from 1 to 65535. When the panel is already open, change Panel address, save, and restart the service. The page stays on the old port until that restart.

## Save your callsign

Open Settings. The first box is your callsign. Type the callsign on your license. Save settings.

A dash and a number, such as `-1`, is an extra address for the same license. You can leave that off until you know you want it.

The rest of the page can stay as it is. Telnet is `0.0.0.0:8010`, forwarding is `0.0.0.0:8011`, and the modem address is `127.0.0.1:8001`. Restart the service after this save so those ports open. Each box has an example in faint text and an i that explains the setting. Those are there for later.

## Write one bulletin

Open Compose. Type a title and a message. Leave the other boxes empty. Save.

Open Bulletins. The note is there. That is a working board. It is on this computer, and it stays there if the network or the radio is off. The rest of the panel — Mail, Prompt, Heard, Connect, and the difference between the radio wizard and the radio dial — is [panel.md](panel.md).

## What a caller types

When another station connects, it sees your callsign and a prompt that ends with `>`. The caller types one of these and presses Enter:

```text
?
LIST
READ 1
SP N0CALL See you at the net
LM
RM 1
KM 1
HEARD
BYE
```

`?` lists the commands. `LIST` lists the bulletins. `READ` and a number opens one. `SP`, a callsign, and the rest of the line send a personal message to that callsign. `LM` lists mail to or from the caller. `RM` and a number reads one. `KM` and a number deletes one the caller sent or received. `HEARD` lists callsigns this station has heard. `BYE` disconnects.

A caller with unread mail also sees `You have N messages.` Two unread messages produce `You have 2 messages.`

Personal mail is not a bulletin. `LIST` does not show it, another station's `LM` does not show mail that is not to or from that station, and bulletin send does not offer it. It is not copied to NomadNet or MeshCore. Packet is not private. Anyone monitoring the frequency can read it as it is sent. The Mail page shows every personal message to the signed-in sysop.

`HEARD` and the Heard page show the same list: the callsign and the time, at most the latest 40, and nothing older than a day. A callsign is recorded only from a frame the radio path decoded. Choosing one on the Heard page fills the Connect box and does not key the radio.

Open Prompt in the panel and type those same words. The page stays on this computer, so you do not need a second radio. BYE on that page does not stop the service.

The panel is still where you write and edit. Connecting another station is the next step, and it can wait.

On Bulletins, Older than asks for a number of days and lists bulletins whose stored time is older than that. Nothing is deleted until you check rows and press Delete. Personal mail is not on that list. There is no timer.

Bulletins and Connect each show one line while a session is up: the callsign, how it is connected (`radio`, `telnet`, or `AX/UDP`), and since when. Opening Settings does not disconnect that session.

The first start of this version moves the state database to schema version 3. An older Crossbeam cannot open it afterwards.

## Turn the radio on later

The Crossbeam package already installed Graywolf. The modem address is already `127.0.0.1:8001`. The radio stays quiet until Graywolf answers. After the callsign is saved and one bulletin is on the board, open Radio in the panel. The wizard proposes each change and writes it only after you confirm. The panel keeps the radio steps until that address answers. AGW listens on `0.0.0.0:8000` when you turn it on in Graywolf. The checklist for the day a radio is plugged in is in `docs/radio.md`.

Crossbeam looks both stations up with the FCC in the background. The lookup is advisory. A brand-new callsign that the FCC does not list yet is noted in the log, and the radio still works.

When the radio is on, open Connect, type the callsign, and press Connect. Leave Via empty for a direct call. One digipeater callsign is optional. The page says the call keys the radio.

## The rest can wait

Telnet and forwarding are already filled in. They open when the callsign is saved and the service is restarted. The modem address is already filled in, and the radio stays quiet until Graywolf answers. The link, NET/ROM, NomadNet, MeshCore, and the assistant stay off until you set them. Each one has its own document. You do not need any of them for the first hour.

| When you want it | Setting | Document |
| --- | --- | --- |
| A direct connection to one other Crossbeam or LinBPQ node | `link.listen` and `link.peers` | `docs/link.md` |
| Callers who connect with a telnet program | `telnet.listen` | `docs/peers.md` |
| Sending the bulletins to another BBS | `fbb.listen` or `fbb.peers` | `docs/bulletin.md` |
| A route through a neighbor station | the NET/ROM settings | `docs/netrom.md` |
| The same bulletin as a NomadNet page | `nomad.pages` | `docs/pages.md` |
| A MeshCore radio that answers LIST and READ | `mesh.device` | `docs/meshcore.md` |
| The pages after the first bulletin | the panel menu | `docs/panel.md` |
| A pinned MeshCore or Reticulum user | Identities on Settings | `docs/identity.md` |
| An AI assistant on the station prompt | `ai.enabled` | `docs/ai.md` |

The settings page lists every one of these. Saving a callsign opens the telnet and forwarding ports that are already filled in, after a restart. It leaves the link, NET/ROM, NomadNet, MeshCore, and the assistant off. The modem address is already filled in, and the radio stays quiet until Graywolf answers.
