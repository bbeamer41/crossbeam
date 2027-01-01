# Settings

This is the same list as the settings page. Read [start.md](start.md) before you fill it in. The pages around this one are [panel.md](panel.md). Leave a box empty to keep that part off. Faint text in a box is an example, and `N0CALL` means "type the callsign on your license."

The admin panel and the `crossbeam` command change the same settings. A setting that is not in this list is rejected. The password is not a setting. It is stored only as a hash. The first page of the panel sets it. `crossbeam sysop password` can set or change it later.

The state directory is not a setting either. Pass it as `--state`. The database, the session list, and the TLS certificate live in that directory. The directory is mode `0700`. The database and the private key are mode `0600`.

A change to `admin.listen`, `admin.public`, `link.listen`, `link.peers`, `kiss.tnc`, `telnet.listen`, `telnet.peers`, `fbb.listen`, `fbb.peers`, or `mesh.device` is saved immediately and used the next time `crossbeam serve` starts. The running panel keeps the address it already bound. The running link keeps the peers, the TNC address, and the TCP ports it already resolved. The running MeshCore port stays the one opened at start.

The packet link, the modem, telnet, and bulletin forwarding also read `station.callsign` when they start. MeshCore reads that callsign, or `station.name` when there is no callsign, when it starts. The panel shows a saved callsign and station name immediately. The radio wizard can apply a new modem address without a restart.

A change to any `ai.` setting applies to the next AI question. The API key is not a setting. It is saved with `crossbeam ai key` in the file `ai-key` in the state directory, mode `0600`, and it is never shown on the panel, by `crossbeam settings`, or in a log.

A change to `radio.model`, `radio.device`, `radio.frequency`, or `radio.mode` is applied when it is saved. `crossbeam serve` applies it again at startup. An empty `radio.model` leaves the radio alone.

## station.callsign

Your amateur callsign. Compose uses it when the author box is empty. The packet link, the radio modem, telnet, and bulletin forwarding use it as the address of this station. When one of those is turned on, it has to be an AX.25 callsign, with an optional SSID such as N0CALL-1. N0CALL in the example is a placeholder. Type the callsign on your license.

The callsign is saved in uppercase, from the panel, the API, and the command. One line, at most 64 runes. It may stay empty until you type it. Telnet and forwarding stay closed until the value is an AX.25 callsign. A value that is not a callsign is rejected while `link.listen`, `kiss.tnc`, `telnet.listen`, or `fbb.listen` is filled in. An optional SSID looks like `N0CALL-1`.

## station.name

A short name for this station. It is shown in the header of this panel so you can tell which node you are using.

One line, at most 80 runes. It may be empty.

## admin.listen

The address of this web page, written as host:port, such as 192.168.1.20:8443. Leave it empty and Crossbeam listens on every interface on port 8443. A saved address is used the next time Crossbeam starts. This page keeps the address it already opened.

When another program is already using port 8443, Crossbeam exits and the panel stays closed. The service tries again every 2 seconds. The log says `listen tcp 0.0.0.0:8443: bind: address already in use`. Stop the service, save a free port, and start it again:

```bash
sudo systemctl stop crossbeam
sudo -u crossbeam crossbeam settings set admin.listen 0.0.0.0:8444 --state /var/lib/crossbeam
sudo systemctl start crossbeam
```

Both `0.0.0.0:8444` and `[::]:8444` listen on every interface over IPv4 and IPv6. See [ports.md](ports.md#ipv4-and-ipv6). On this computer, open [https://127.0.0.1:8444](https://127.0.0.1:8444). The port can be any number from 1 to 65535. When the panel is already open, change Panel address, save, and restart the service. The page stays on the old port until that restart.

An empty value opens port 8443 on every IPv4 interface and every IPv6 interface. The log prints one address you can open, usually a private address of this computer. The certificate names the addresses this computer had when it started. An address that appears later, such as one from DHCP, can make the browser warn until the service is restarted. `0.0.0.0` and `::` are allowed without `admin.public`.

While `admin.public` is false, a saved address must be a loopback address, a private address, a link-local address, an IPv6 local address, or a wildcard. `localhost` is allowed. A hostname is saved without looking it up, so this works with no network. At start, the name is resolved once. Every address must be loopback, private, link-local, or a wildcard. The panel binds those addresses and does not look the name up again. The certificate includes the hostname and the addresses this computer had at start, so the browser can open either. One port is used for every address. If DNS fails, the panel does not start. An IP address is the reliable choice when the machine must boot with no DNS.

Port 0 is rejected. A zone id, such as `%eth0`, is rejected.

`--listen` on `crossbeam serve` binds this start to another address and does not change the saved setting. A public address still requires `admin.public`.

## admin.public

Allow a saved panel address to be a public internet address. The default already listens on every interface. The sysop password is still required, and the browser warns until the certificate is trusted.

The only values are `true` and `false`.

Leave this false unless you intend to put the admin panel on a public address. The panel still requires the sysop password, and the browser will warn until you trust the certificate.

## link.listen

The address other packet stations use to reach this one, written as host:port. Port 10093 is the usual choice. Leave it empty to keep the link off. Each UDP packet carries one AX.25 frame. A saved address is used the next time Crossbeam starts.

10093 is the usual port. The payload is one AX.25 frame, as described in `docs/link.md`. An empty value does not open a socket. A saved address may be a public address: this is the packet port, and `admin.public` does not apply to it. `0.0.0.0:10093` listens on every interface over IPv4 and IPv6. The bytes are readable text.

A hostname is saved without looking it up. At start it must resolve to one address. Port 0 is rejected. A zone id, such as `%eth0`, is rejected.

`--link` on `crossbeam serve` binds this start to another address and does not change the saved setting. Port 0 is allowed on that flag so a test can ask for a free port.

## link.peers

Stations this node will call. Write each one as CALL@host:port, separated by spaces or commas, such as W1AW-1@192.168.1.20:10093. Bulletin forwarding on the packet link is accepted only from a station in this list. A station that is not listed can still reach the keyboard prompt. The list is read the next time Crossbeam starts. Peer forwarding trusts the IP address of the peer on any port, so use it on a trusted LAN or VPN only, not on the open internet.

Each callsign is stored in uppercase. SSID 0 is stored without a suffix. At most 32 stations. A hostname in an entry is resolved when the link starts, and it must resolve to one address. This node answers the prompt for a station that is not listed. Bulletin forwarding on AX/UDP is accepted only from a station in this list. The list is also who this node will call. While a session with that station is open, the reply goes to the address the request came from. The next call uses the port in this list again.

A listed station is also a NET/ROM neighbor. Routes learned from those neighbors stay in memory until `crossbeam serve` stops. They are described in `docs/netrom.md`.

`--peers` on `crossbeam serve` uses another list for this start and does not change the saved setting.

## kiss.tnc

The address of the KISS modem. The default, 127.0.0.1:8001, is the KISS port for Graywolf on this computer. A hardware TNC can be host:port or a serial device under /dev/ttyUSB, /dev/ttyACM, /dev/rfcomm, or /dev/serial/by-id. Clear the box to keep the radio off. Crossbeam sends 1200 baud packet to that modem. The modem turns the text into tones and keys the transmitter. The address is used the next time Crossbeam starts, after the callsign is saved.

A fresh install uses `127.0.0.1:8001`. An empty saved value does not open a connection. A TCP value is `host:port`. A serial value is `/dev/ttyUSB0`, `/dev/ttyACM0`, `/dev/rfcomm0`, or one name under `/dev/serial/by-id/`. Port 0 is rejected. A zone id, such as `%eth0`, is rejected. A multicast address is rejected. `0.0.0.0` and `::` are rejected. This value is the address Crossbeam dials. An IP address is stored in canonical form. A hostname is saved without looking it up. At start it must resolve to one address. The FCC lookup of this station and the station it is calling is advisory and only logged. The behavior of the port is described in `docs/radio.md`.

`--kiss` on `crossbeam serve` uses another address for this start and does not change the saved setting.

## radio.model

The radio plugged into this computer. Choose it from the list, or leave it off. Saving a choice sets the frequency and mode on that radio. The modem still sends the audio and keys the transmitter.

The settings page lists the radios reported by `rigctl -l`. Hamlib dummy radios are omitted. An empty value does not start the controller. A saved model opens the radio when the settings are saved and again when `crossbeam serve` starts. A failure is shown on the settings page. The rest of the node keeps running. Graywolf still sends the audio and keys the transmitter. The behavior is described in `docs/radio.md`.

## radio.device

The USB port of the radio. Choose the stable name from the list. That name lives under /dev/serial/by-id and still matches after a reboot. Required when a radio is selected.

The name is the stable USB name, such as `/dev/serial/by-id/usb-Icom_Inc._IC-7300_02001234-if00`. A bare name is stored with the `/dev/serial/by-id/` prefix. The service can open USB serial ports. Disks and other hardware stay closed. The list shows the maker and product, the kernel name, a guess at the device, and the setting that already uses a port. A port without a `/dev/serial/by-id` name is not listed here. `crossbeam devices` prints the same list. Detect is described in `docs/radio.md`.

## radio.frequency

The frequency to send to the radio, in MHz. For example, 145.030 is 145.030 MHz. Required when a radio is selected. Crossbeam does not pick a packet frequency for you.

The value is stored in megahertz. `145.030` is 145030000 hertz. The range is 0.1 MHz to 6000 MHz. There is no default packet frequency.

## radio.mode

The mode to send to the radio. FM is the usual choice for packet. USB, LSB, and AM are also available. An empty value uses FM. Choosing a mode does not key the transmitter.

The controller does not switch PTT. The modem keys the transmitter.

## telnet.listen

The address for a keyboard session over telnet, written as host:port. The default, 0.0.0.0:8010, listens on every interface over IPv4 and IPv6. That is the telnet port used with Direwolf. Clear the box to turn telnet off. The session is readable text, with no encryption. The address is used the next time Crossbeam starts, after the callsign is saved.

An empty value does not open a socket. A fresh install uses `0.0.0.0:8010`. A saved address may be a public address: this is a packet port, and `admin.public` does not apply to it. The session is described in `docs/peers.md`. A proposal on this session exchanges bulletins only when the caller address is listed in `telnet.peers`.

A hostname is saved without looking it up. At start it must resolve to one address. Port 0 is rejected. A zone id, such as `%eth0`, is rejected. A multicast address is rejected.

`--telnet` on `crossbeam serve` binds this start to another address and does not change the saved setting. Port 0 is allowed on that flag so a test can ask for a free port.

## telnet.peers

Stations this node will call over telnet. Write each one as CALL@host:port, such as W1AW-1@192.168.1.20:8010. Anyone who can open the port can reach the keyboard prompt. Bulletin forwarding on telnet is accepted only from a station in this list. The list is read the next time Crossbeam starts. Peer forwarding trusts the IP address of the peer, so use it on a trusted LAN or VPN only, not on the open internet.

Each callsign is stored in uppercase. SSID 0 is stored without a suffix. At most 32 stations. A hostname is resolved when the node starts, and it must resolve to one address. This list is who this node will call. Answering the telnet prompt does not require the caller to be listed. Bulletin forwarding is accepted only from an address in this list.

`--telnet-peers` on `crossbeam serve` uses another list for this start and does not change the saved setting.

## fbb.listen

The address for bulletin forwarding over TCP, written as host:port. The default, 0.0.0.0:8011, listens on every interface over IPv4 and IPv6. That is the forwarding port used beside the Direwolf telnet port. Clear the box to turn forwarding off. The session is the FBB bulletin exchange as readable text, without telnet commands. The address is used the next time Crossbeam starts, after the callsign is saved.

An empty value does not open a socket. A fresh install uses `0.0.0.0:8011`. The address rules match `telnet.listen`. The bytes are the bulletin exchange in `docs/bulletin.md`, with no telnet commands. 8011 is the port used with Direwolf. Another port, including the older FBB port 6300, can be saved instead.

`--fbb` on `crossbeam serve` binds this start to another address and does not change the saved setting. Port 0 is allowed on that flag so a test can ask for a free port.

## fbb.peers

Stations this node will forward bulletins to over TCP. Write each one as CALL@host:port, such as W1AW-1@192.168.1.20:8011. Crossbeam uses this list when the station is not already in the packet-link list. An incoming forward is accepted only from a station in this list. The list is read the next time Crossbeam starts. Peer forwarding trusts the IP address of the peer, so use it on a trusted LAN or VPN only, not on the open internet.

The entry rules match `telnet.peers`. `crossbeam bulletin send` uses this list only when the station is not in `link.peers`. An incoming forward is accepted only from an address in this list. The author stored from an accepted proposal is still the callsign written in the proposal.

`--fbb-peers` on `crossbeam serve` uses another list for this start and does not change the saved setting.

## bulletin.to

The category other stations see on a bulletin this station forwards. ALL is the usual category. Use letters and digits, at most 12. An empty value is stored as ALL. The next forward uses a saved change.

This is the `TO` field of an FBB bulletin. `ALL` is the usual category. The value is stored in uppercase. The next forward uses a saved change. Restarting is not required.

## bulletin.at

The distribution other stations see on a bulletin this station forwards. WW is the widest distribution. A hierarchical address such as N0CALL.#DFW.TX is also valid. Use letters, digits, dots, hashes, and hyphens, at most 40. An empty value is stored as WW. The next forward uses a saved change.

This is the `@` field. `WW` reaches the widest set of bulletin areas. A hierarchical address such as `N0CALL.#DFW.TX` is also valid. The value is stored in uppercase. The next forward uses a saved change.

## nomad.pages

A folder where each bulletin is also written as a NomadNet page, such as /var/lib/nomadnetwork/storage/pages. Leave it empty to keep bulletins in Crossbeam only. The folder must already exist. A page is an ordinary .mu file. Publishing and importing use the saved folder immediately.

The directory must already exist. An empty value leaves every article in the store. A relative path is rejected. A path with a `..` segment is rejected. The saved path is cleaned, so a trailing slash is removed. `crossbeam page publish` and `crossbeam page ingest` read this value each time they run. The commands are described in `docs/pages.md`.

## mesh.device

The serial port of a MeshCore companion radio. Choose it from the list, or set a path such as /dev/ttyACM0 with crossbeam settings set. Leave it empty to keep MeshCore off. The radio stays in companion firmware. The station announces its callsign, and a MeshCore user messages it like any other contact. Crossbeam answers LIST and READ from the same bulletin list over a direct message. The port is used the next time Crossbeam starts.

The settings page lists every USB serial port, by its `/dev/serial/by-id` name when it has one and by its `/dev` name otherwise. A saved path stays in the list as it was typed, even when the radio is unplugged. The path is `/dev/ttyACM` or `/dev/ttyUSB` followed by a number, or a name under `/dev/serial/by-id/`. A relative path, a parent directory, and any other device name are rejected. An empty value leaves MeshCore off. The service opens the port the next time it starts. The commands and the cable are described in `docs/meshcore.md`.

## ai.enabled

Let callers chat with an AI model that runs on a computer on your own network. A caller types AI at the station prompt to start, /EXIT to come back to the prompt, and BYE to disconnect. It is off until you turn it on. You are still the control operator for every reply this station sends, and each question and reply is written to the AI log so you can review it. (Frozen until after 1.0)

The only values are `true` and `false`. The default is `false`. While it is false, AI at the station prompt answers that the assistant is not turned on, and nothing is sent to the AI server. When it is true, `ai.url` and `ai.model` must not be empty. Their defaults are enough for Ollama on this computer. See `docs/ai.md`.

## ai.backend

The kind of AI server. Ollama is the usual choice: Crossbeam talks to Ollama directly, with nothing else in between. Choose OpenAI-compatible only for Open WebUI, LM Studio, llama.cpp, or another server that speaks the OpenAI chat format.

`ollama` or `openai`. An empty value is stored as `ollama`. `ollama` posts to `/api/chat`. `openai` posts to `/v1/chat/completions`, or to the full address in `ai.url` when it already has a path, such as Open WebUI's `/api/chat/completions`.

## ai.url

The web address of the AI server. The default, http://127.0.0.1:11434, is Ollama on this computer. For Ollama on another computer, use its address, such as http://192.168.1.50:11434. For Open WebUI, use an address such as http://192.168.1.50:3000/api/chat/completions. Use an address on your own network.

The default is `http://127.0.0.1:11434`, Ollama on this computer. An `http` or `https` address, at most 256 runes, with no user name, password, query, or fragment. A trailing slash is removed. For Ollama a bare `http://host:11434` is enough. For an OpenAI-compatible server, a bare host gets `/v1/chat/completions`, an address ending in `/v1` or `/api` gets `/chat/completions`, and any other path is used as-is. Crossbeam never uses an HTTP proxy from the environment for this address. An API key is not part of the address; save it with `crossbeam ai key`. When the address is not a private or local address, `crossbeam ai test`, startup, and the settings page warn. The address is still used. Private here means loopback, link-local, RFC1918, the carrier-grade range 100.64.0.0/10, IPv6 unique-local, and a name ending in `.local` or `.ts.net` that resolves to one of those.

## ai.model

The name of the model to ask, exactly as the AI server lists it. The default is llama3.2:3b. On the Ollama computer, download it once with: ollama pull llama3.2:3b. A smaller model answers faster.

The default is `llama3.2:3b`. One line, at most 128 runes, with no spaces. It is sent as the model name. Crossbeam does not download the model. `crossbeam ai test` says so when the server does not have it.

## ai.users

Optional. Leave it empty, the usual choice, and anyone who connects over the radio may use the assistant, once the advisory FCC lookup has confirmed their license. Callsigns listed here, separated by spaces or commas, may also use it over the packet link or NET/ROM. Telnet callers have no callsign, so they cannot use it.

The default is empty. Each entry must be an AX.25 callsign. Entries are stored in uppercase without the SSID, because the license belongs to the base callsign, and duplicates are dropped. At most 256 callsigns. An empty list allows only sessions heard over the KISS radio. A MeshCore message is governed by `ai.mesh` instead.

## ai.hourly

How many questions one callsign may ask in an hour. This keeps the channel and the AI computer from being tied up by one station. Use a number from 1 to 600. An empty value is stored as 20.

A whole number from 1 to 600. The count is per base callsign, over the last hour, and it is kept in memory until `crossbeam serve` stops.

## ai.reply

The most characters one reply may use. At 1200 baud, 600 characters take about five seconds of air time. A longer reply is cut short. Use a number from 80 to 4000. An empty value is stored as 600.

A whole number from 80 to 4000. The model is asked for about that length, and a longer answer is cut at a word with ` [cut]`. A MeshCore reply is at most 400 characters. A connected session shows a long reply in pages of 12 lines. A Reticulum reply is one LXMF message.

## ai.timeout

How many seconds to wait for the AI server before giving up on a question. Use a number from 5 to 600. An empty value is stored as 90.

A whole number from 5 to 600. A MeshCore question waits at most 45 seconds, because the companion radio waits with it.

## ai.instructions

Optional instructions added to what the assistant is always told. Crossbeam already tells it to answer briefly in plain English, with no profanity, no codes, and no business. Use this for anything about your station or club.

One line, at most 500 runes. It is added after the station's own instructions, which cannot be turned off.

## ai.banned_words

Optional words the assistant will not send or accept, added to the built-in list. Separate words with spaces or commas. A word matches on its own, so listing one does not block a longer word that merely contains it.

The default is empty. Words are letters only, stored in lower case, at most 32 letters each, and at most 64 words. A comma or a semicolon separates words the same way a space does. Duplicates are dropped. The words are added to the station instructions the model is given, and the filter checks them on the question and the reply.

## ai.mesh

Also answer a MeshCore direct message that starts with AI, such as AI what is a repeater. The assistant remembers the last few questions from that contact for 30 minutes. Send AI /NEW to start over. Leave this off to keep the assistant off MeshCore.

The only values are `true` and `false`. The default is `false`. `ai.enabled` must also be on. A MeshCore contact is identified by its key prefix, not a callsign, so `ai.users` does not apply. The question limit and the history are kept per contact.

## ai.reticulum

Also answer an LXMF message sent to this station over Reticulum, such as from Sideband or NomadNet, when it starts with AI. It needs the separate Crossbeam LXMF bridge running on this computer. The assistant remembers the last few questions from that sender for 30 minutes. Reticulum messages are encrypted, so do not carry them on an amateur radio interface. Leave this off to keep the assistant off Reticulum.

The only values are `true` and `false`. The default is `false`. `ai.enabled` must also be on. Crossbeam opens `ai.sock` beside the admin socket, with the same mode, at every start. The bridge in `contrib/reticulum` sends each LXMF message there. While this is false, every message is ignored and nothing is sent back. A Reticulum sender is identified by its LXMF address, not a callsign, so `ai.users` does not apply. The question limit and the history are kept per sender. A change applies to the next message.

## ai.require_approval

Retired in 0.11.0. A MeshCore or Reticulum user now sends CALL and a callsign once, and that pin is what lets them use the assistant. Senders you approved earlier keep access for identity.grace days, and senders you blocked stay blocked. See docs/identity.md. This switch no longer has an effect.

The only values are `true` and `false`. The old `ai-senders.json` list is read once, the first time 0.11.0 starts: a blocked MeshCore or Reticulum sender becomes an identity block, an approved sender gets `identity.grace` days of AI access, and a pending sender is dropped. `crossbeam identity` and the Identities section of the panel replace `crossbeam ai senders`.

## relay.daily

How many bulletins one MeshCore or Reticulum identity may post through this station in a calendar day, counting posts held for review. The station relays them under its own callsign. Use a number from 0 to 50. 0 turns relayed posting off. An empty value is stored as 3.

Counted per MeshCore or Reticulum identity on the station's local calendar day. A refused post does not count.

## relay.body

The most bytes of text one relayed post may have, not counting the attribution line Crossbeam adds. Use a number from 256 to 262144. An empty value is stored as 4096.

Measured in bytes of UTF-8 text. The attribution line and the blank line after it are not counted. The whole bulletin still has to fit the forwarding limits.

## relay.to_allow

The bulletin categories a relayed post may use, separated by spaces or commas, such as ALL or ALL ARES. Leave it empty to allow any category. The default is ALL.

Each entry is letters and digits, at most 12, the same as `bulletin.to`. A post that leaves out the category uses `bulletin.to` only when that value is on this list.

## relay.at_allow

The distributions a relayed post may use, separated by spaces or commas, such as TX NTX. Leave it empty to allow any distribution except the wide areas WW and USA. A list here is the only set allowed, and may include WW or USA if you add them.

Each entry is letters, digits, dots, hashes, and hyphens, at most 40, the same as `bulletin.at`. The default is empty. A post that leaves out `@` uses `bulletin.at` only when that value is allowed. With the default `bulletin.at` of `WW`, a sender has to name an allowed area.

## relay.banned_words

Optional words a relayed post may not contain, added to the built-in profanity list. Separate words with spaces or commas. A word matches on its own.

Words are letters, stored in lower case, and duplicates are dropped. The built-in list is the same one the AI assistant uses.

## relay.review

When this is on, every relayed post waits for you to approve it in the panel or with crossbeam relay approve before it becomes a bulletin. When it is off, a post that passes the checks is stored and goes out with the next bulletin forward.

The only values are `true` and `false`. The default is `false`. A held post counts toward `relay.daily`. Rejecting it drops it. Approving it stores it as a bulletin under the station callsign.

## identity.rf_challenge

When this is on, a callsign claimed with CALL over MeshCore or Reticulum stays unproven until that station connects to this BBS over the packet radio, sends PIN to get a code, and sends PIN and the code from the same MeshCore or Reticulum identity. Posting and the AI assistant wait until then. Reading bulletins does not.

The only values are `true` and `false`. The default is `false`. Crossbeam never calls out to prove a callsign. The station connects in over packet. A code is good for 30 minutes.

## identity.grace

MeshCore and Reticulum senders you approved for the AI assistant before 0.11.0 keep that access for this many days without sending CALL. Reminders start when 5 days are left, at most twice a day. Use a number from 0 to 365. An empty value is stored as 30.

0 ends the old approvals at once. The grace rows are made once, the first time 0.11.0 starts. Grace does not allow posting.

## Command

Flags may come before or after the key.

```bash
crossbeam settings --state /var/lib/crossbeam
crossbeam settings get station.callsign --state /var/lib/crossbeam
crossbeam settings set station.callsign N0CALL --state /var/lib/crossbeam
```

When `crossbeam serve` is running and `--state` is omitted, the command uses the Unix socket. `--socket PATH` selects the socket explicitly. `--state` selects the database file. Both paths accept and reject the same values.

`settings get` and `settings` read a directory that already exists. They do not create it. `settings set` creates a missing directory.
