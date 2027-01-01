# Telnet and FBB TCP

Telnet lets a person reach the station prompt with a telnet program. FBB TCP lets two bulletin boards exchange notes over a plain TCP session. A fresh install listens on every interface over IPv4 and IPv6: telnet on port 8010 and forwarding on port 8011, the ports a Direwolf bulletin board uses. The ports open after the callsign is saved and the service is restarted. Clear the address to turn that port off.

Both are cleartext. They carry the same readable session as an AX.25 connection. Neither one is encrypted, and neither one asks for a password. The default listens on every interface over IPv4 and IPv6. Set the address to `127.0.0.1` and the port to accept connections only from this computer, or limit access with the firewall rules in [ports.md](ports.md). A public address on this computer can open the prompt too. Anyone who can open the port can use it.

Bulletin forwarding is accepted only from an address listed in `telnet.peers` or `fbb.peers` for that port. Peer forwarding trusts the peer's IP address only. Any program that connects from a listed peer's address can forward as that station. Use peer forwarding on a trusted LAN or VPN only, not on the open internet. The author saved from an accepted proposal is still the callsign written in the proposal. The log records the address of every session. A refusal also names the sender from the proposal when that line follows the station id. An accepted bulletin is logged with its id and author. The station that starts the forward logs the attempt and a failure to connect.

A change to these settings is used the next time `crossbeam serve` starts.

## Telnet

Telnet is the prompt, with the small option exchange from RFC 854 removed before the session sees the bytes. This station does not echo. The client shows what you type. Lines still end with a carriage return, and a following line feed or NUL is ignored. A data byte of 255 is sent as two IAC bytes.

```bash
crossbeam settings set station.callsign N0CALL --state /var/lib/crossbeam
crossbeam settings set telnet.listen 0.0.0.0:8010 --state /var/lib/crossbeam
crossbeam settings set telnet.peers W1AW-1@192.168.1.21:8010 --state /var/lib/crossbeam
```

`crossbeam connect W1AW-1` dials a station in `telnet.peers` when that station is not in `link.peers`. The order is in `docs/radio.md`. A failed telnet dial is not tried as a NET/ROM circuit and not tried on the radio.

The remote prompt looks the same as an AX.25 session:

```text
[CROSSBEAM-0.13.1-FHM$]
Crossbeam N0CALL
N0CALL>
```

`?` lists the commands, including `SP`, `LM`, `RM`, `KM`, and `HEARD`. `LIST` lists the bulletins. `READ` and a number reads one. `BYE` disconnects. A session with nothing passing disconnects after 15 minutes. Each port accepts 8 sessions. The next one is told the station is busy and then closed.

`--telnet` and `--telnet-peers` on `crossbeam serve` override one start and are not saved.

## FBB TCP

FBB TCP is a raw TCP session. It does not use telnet commands. The bytes are the ASCII bulletin exchange in `docs/bulletin.md`: the station id, the prompt, the proposals, and the messages. Compressed forwarding is not offered. 8011 is the default, the forwarding port used with Direwolf. The older FBB port 6300 can be saved instead. The port here can be any port you set.

```bash
crossbeam settings set fbb.listen 0.0.0.0:8011 --state /var/lib/crossbeam
crossbeam settings set fbb.peers W1AW-1@192.168.1.21:8011 --state /var/lib/crossbeam
```

`crossbeam bulletin send W1AW-1` uses AX/UDP when the station is in `link.peers`. A failure stays on that path. When the station is not in `link.peers` and it is in `fbb.peers`, the same exchange runs over FBB TCP. A failed TCP dial is not tried on the radio and not tried as a NET/ROM circuit. Bulletins are not sent over the telnet port.

The idle limit and the cap of 8 sessions match telnet. `--fbb` and `--fbb-peers` override one start and are not saved.
