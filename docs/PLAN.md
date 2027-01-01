# Crossbeam plan

This page is the build plan. The operator guide starts at [README.md](README.md), then [start.md](start.md).

Crossbeam is one installable program for Debian. It is a packet node that can talk to LinBPQ and older BBSes, and it is a bridge so one article is posted to packet radio and to NomadNet.

Packet.NET is not part of this project, and its source is not used. LinBPQ source is not used. Behavior for AX.25, NET/ROM, and FBB comes from the published descriptions and from tests against a running LinBPQ.

## License

GPL-3.0-or-later. The license file is `LICENSE`. Copyright is held by K5LEB.

NomadNet is a separate GPL-3.0 program. Reticulum stays in that separate program. Crossbeam writes and reads pages. It does not copy Reticulum into the Crossbeam binary.

On amateur packet, articles travel as readable text. The bridge does not put Reticulum ciphertext on AX.25.

## Radio

Graywolf is the only supported modem. The mode is 1200 baud AFSK. Crossbeam speaks KISS to Graywolf and owns the node, the mailbox, and the bridge. Hamlib can set the frequency and mode of a plugged-in radio. It does not modulate audio and it does not key the transmitter.

9600 baud is not a supported mode. There is no 9600 port profile, test, or setup screen. The KISS port does not contain a modem, so a hardware TNC can be attached as TCP KISS or as a serial KISS device. The sound-modem path is Graywolf at 1200 baud. The panel wizard is the operator path. The manual modem pages stay in `docs/graywolf.md`.

APRS stays in Graywolf and is outside Crossbeam.

## Shape

The program is Go. One binary. SQLite holds articles, settings, and the sysop session. The browser and the `crossbeam` command change the same settings. Admin access is HTTPS on the LAN, with one login and no default password. The local command can also use a Unix socket.

The article is the center. The canonical fields and the two renderings are specified in `docs/article.md` and implemented in `internal/article`.

## Status

Version 0.13.1 is the current package. The operator guides are [README.md](README.md), [panel.md](panel.md), [radio.md](radio.md), and [identity.md](identity.md). Heard records a callsign the running server decoded. The radio dial starts hamlib with CAT PTT off. Sending a bulletin onto MeshCore still waits.

Goals 1-8 and 10 are in this tree. Goal 9 waits. BPQ chat linking and a Winlink RMS gateway stay deferred. The radio hour is a confirm-gated wizard in the panel. It tells a USB radio, an external sound interface, and a hardware KISS TNC apart, and it applies each change only after the operator confirms it. The work stays on the BBS and the Reticulum bridge. A MeshCore companion radio lists and reads the same articles. The station announces its callsign, and a MeshCore user messages it like any other contact. `LIST` and `READ` are on the station prompt and in a direct message to that radio. An empty `mesh.device` leaves the radio off. Sending a bulletin onto the mesh waits. The FCC lookup is advisory. A failed lookup, or a call the FCC does not list as an active amateur license, never keeps the radio off. The lookup runs again for each radio session and is written to the log.

## Goals

Each goal starts after the one before it is demonstrated. Goal 9 waits. Goal 10 is in this tree while goal 9 is not.

1. **Article bridge, on disk.** License, README, Go module. One article renders to a wrapped packet bulletin and to a Micron page, and both renderings import back to the same article. Tests cover that. No radio and no NomadNet process.
2. **Admin program.** A Debian service. HTTPS on the LAN, one sysop login, and the same settings from the browser and the command. A compose screen shows both previews.
3. **LinBPQ link.** AX/UDP on UDP 10093. Each node lists the other, and a terminal on each side reaches the other node's prompt.
4. **Packet bulletins.** Publish an article as an FBB bulletin to LinBPQ, and ingest a LinBPQ bulletin into the article store.
5. **NomadNet pages.** Publish the same article as a Micron page to a local NomadNet, and ingest a NomadNet page back. An article waits on disk if NomadNet or the internet is down. A page Crossbeam writes is a normal file, not an executable, so NomadNet does not run it.
6. **NET/ROM routing.** Quality, node broadcasts, and a connection across more than one hop.
7. **Radio.** A KISS port aimed at Graywolf on 1200 baud AFSK. Graywolf's digipeater and iGate stay off on that channel.
8. **Telnet and FBB TCP.** A cleartext telnet session to the station prompt, and a raw TCP session that carries the ASCII FBB bulletin exchange.
9. **Later peers.** BPQ chat linking and a Winlink RMS gateway. Deferred while the program stays a BBS and a Reticulum bridge.
10. **MCP and the Debian archive.** A local MCP server for the article store and NomadNet pages. A signed apt archive for `amd64` and `arm64`. `apt update` fetches it, `apt install crossbeam` installs it and Graywolf, and `apt upgrade` moves an installed package forward. The package does not enable the Crossbeam service.
