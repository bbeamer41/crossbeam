# Changelog

## Unreleased

- New guides cover the path from install to first connect for someone setting up a station alone, the network ports and firewall rules, and troubleshooting. The docs and the telnet and FBB help text now say that wildcard listening addresses accept both IPv4 and IPv6, and the install guide explains how to restore a backup and give its files to the `crossbeam` user.
- Added a no-radio bench test (`scripts/bench/run.sh`, `go test -tags=bench ./cmd/crossbeam`, `docs/bench-test.md`, and manual-dispatch `.github/workflows/bench.yml`) that runs two Crossbeam stations end to end over two Dire Wolf 1200-baud AFSK modems linked through an isolated PulseAudio daemon.
- The first-run panel is simpler. Settings shows the callsign, the station name, and the modem address first, and keeps every other setting under Advanced, which can be expanded. Saving shows "Settings saved." Settings that wait for a restart are marked, and the panel names the pending changes and says how to restart until Crossbeam restarts. The station callsign is saved in uppercase from the panel, the API, and the command. Start here stays on Bulletins through the password, the callsign, the first bulletin, the restart, and the radio or Graywolf. The header no longer repeats "Crossbeam" when the two header lines are the same.
- After Crossbeam restarts, running the radio wizard again and choosing a different sound device no longer adds a second "Packet input", "Packet output", or "Packet" channel in Graywolf. The wizard finds the rows it named before and points them at the new sound device, and PTT follows. Re-running with the same sound device still leaves one copy of each, and the modem step finishes. Copies an older wizard already added are left in place, but no more are added.
- Until the sysop password is saved, the first-run password page opens without a code only from the same computer, over `127.0.0.1`, `::1`, or the local socket. From another computer it asks for a one-time setup code first. The code is printed in the service log when Crossbeam starts with no password saved, and `crossbeam status --socket` shows it while the service runs. The code stops working once a password is saved. Another computer without the code sees a page that says where to find it, and wrong codes from one address are slowed down after several tries.

## 0.13.1 (2026-12-28)

Heard and the radio dial each had one bug. The MeshCore direct `LIST` and `READ` path, and identities and relayed posts, already matched their docs.

- A callsign decoded while `crossbeam serve` is running is listed on the Heard page and by `HEARD`. The server was starting the radio path without the article store, so that list stayed empty. The station's own callsign is still left off the list. `TestServeRecordsAHeardCallsign` keeps the running server on that rule.
- The radio dial starts hamlib with CAT PTT off. Graywolf still keys the transmitter. An empty model still leaves the radio alone, and a frequency the radio rejects is still reported without stopping the node.

## 0.13.0 (2026-12-28)

Checked ten features that 0.12.3 already ships: the article store, sysop access, the bulletin board, the station prompt, the AX/UDP link, telnet, FBB bulletins, NomadNet pages, the radio path, and personal mail.

- `docs/PLAN.md` said a packet-radio transmission is sent only when the FCC lists the station as an active amateur license. That sentence was already wrong. Since 0.11.0 the lookup is advisory. A failed lookup, or a call the FCC does not list, does not keep the radio off. The lookup still runs for each radio session and is written to the log. `TestPlanFCCLookupIsAdvisory` keeps the plan page on that rule.

## 0.12.3 (2026-12-27)

- The panel Connect page calls one station the radio can hear. It uses the radio even when that callsign is also listed for AX/UDP, telnet, or NET/ROM. `crossbeam connect` still tries those other paths first. Via can name one digipeater. An empty Via is a direct call, and the frame has no digipeater. An empty or invalid destination or Via is refused before the radio is keyed. This station does not digipeat. Recent calls store the destination callsign only. The page still says the call keys the radio.
- Personal mail uses `SP`, `LM`, `RM`, and `KM`. `SP` and a callsign and the message send one line to that callsign. `LM` lists mail to or from the caller. `RM` reads one. `KM` deletes one the caller sent or received. `LIST` still lists only bulletins. Another caller's `LM` does not show that mail. A caller with unread mail sees `You have N messages.` The Mail page shows every message and says that packet is not private. Personal mail is not a bulletin, so it is not copied to NomadNet or MeshCore and bulletin send does not offer it.
- While the radio path is up, Crossbeam remembers callsigns it actually heard, callsign and time only, at most the latest 40, and drops anything older than a day. `HEARD` and the Heard page show that list. Choosing a callsign fills the Connect box and does not key the radio.
- Bulletins has an older-than list. It uses each bulletin's stored time. Nothing is deleted until the sysop checks rows and presses Delete. Personal mail is not on that list. There is no timer.
- Bulletins and Connect show one line for a live session: the callsign, how it is connected (`radio`, `telnet`, or `AX/UDP`), and since when. An outbound Connect and an inbound caller use that same line. Opening Settings or another page does not disconnect the session.
- The state database moves to schema version 3 for personal mail and the heard list. An older Crossbeam cannot open it afterwards.

## 0.12.2 (2026-12-26)

- After Crossbeam restarts, the radio wizard reads the sound devices, channel, PTT, and KISS listen Graywolf already has. Confirming those steps again does not add a second sound device, and the modem step does not post a second KISS listen.
- The panel no longer shows Texas Packet Radio Society branding. Before a callsign is saved, the header says Crossbeam. The footer credit is gone, and the footer keeps only the Crossbeam version. The Texas outline logo in the header and the TPRS favicon are removed, so the panel has no logo or favicon now.
- NET/ROM, the AI assistant, and the MCP write tools are marked frozen until after 1.0 in the docs, the README feature list, and the help beside the AI assistant setting. The MCP write tools stay on by default, and nothing they do changes.
- The radio wizard no longer adds the Graywolf sound devices, the channel, PTT, or the KISS listen a second time when a step is confirmed again after Back, after choosing another path, or after Detect is chosen again. A sound device step that failed halfway adds only the missing half when it is confirmed again. On the password step, empty boxes keep the password already set in this panel session.
- The README, the peer docs, and the help beside the three peer settings now say plainly that peer forwarding over the AX/UDP link, telnet, and FBB TCP trusts the peer's IP address and is meant for a trusted LAN or VPN only, not the open internet.

## 0.12.1 (2026-12-24)

- The Go toolchain pin in `go.mod` moves from 1.26.8 to 1.26.12. Builds and CI now use a Go release that fixes the known standard library vulnerabilities reported for 1.26.8, including in `net/http`, `crypto/tls`, and `html/template`. Nothing else changes.
- On the settings page, each free USB serial port has a Detect this port button. It asks only that port, like `crossbeam devices --detect --port`. A port a setting already uses has no button.

## 0.12.0 (2026-12-14)

- After the callsign is saved and one bulletin exists, the panel offers a radio wizard. It tells a USB radio with built-in sound and CAT, an external sound interface, and a hardware KISS TNC apart, and it says which one it found. You can choose a different path. When more than one kind is plugged in, you choose. Each step says what will change and applies it only after you confirm. Cancel and back write nothing. A station with no radio still finishes the first hour. The checklist for the day a radio is plugged in is in `docs/radio.md`.
- On a sound path the confirmed steps set Graywolf's password, a 1200 baud AFSK channel (mark 1200 Hz, space 2200 Hz), the sound device, a PTT method Graywolf already supports, and KISS on `127.0.0.1:8001` with connected mode on. The digipeater, the iGate, and `gate_tx_to_is` stay off. You do not open port 8080. Graywolf stays stopped until you confirm the step that starts it. Crossbeam dials that address and says whether anything is listening. It does not open port 8001 itself.
- Hamlib sets the detected model, the `/dev/serial/by-id` port, FM, and the frequency you type, and only after that confirm. An empty frequency leaves the dial alone. CAT PTT stays off. Graywolf and hamlib are not pointed at the same serial device. An external sound interface does not change the dial.
- A hardware KISS TNC can be `host:port` or a serial device under `/dev/ttyUSB`, `/dev/ttyACM`, `/dev/rfcomm`, or `/dev/serial/by-id`. The wizard connects Crossbeam to it and does not configure Graywolf. PTT stays inside the TNC.
- A rejected settings save keeps what you typed. The stored settings stay unchanged.
- When telnet port 8010 or FBB port 8011 is already in use, that port is logged and left closed. The panel stays up.

## 0.11.1 (2026-12-01)

- `crossbeam devices` and a USB devices section on the settings page list the USB serial ports with the maker, product, kernel name, driver, USB ID, and the setting that uses each one. Listing reads `/dev` and `/sys` and opens nothing.
- Each port can carry a guess, such as an Icom, Yaesu, Kenwood, Elecraft, or Xiegu radio, a CAT or PTT cable, a Digirig, or a MeshCore board such as a RAK4631, Heltec, or T-Beam. The guess is shown as "maybe" and can be wrong.
- Companion port (`mesh.device`) is a list on the settings page, like the radio's USB port. A saved path stays as it was. `crossbeam settings set` still takes any valid path.
- Detect, on the settings page or `crossbeam devices --detect`, asks the free ports what they are: a MeshCore companion query, or a Hamlib frequency read with a known model. It skips the ports in the settings and ports another program has open. It does not transmit. One run at a time, with a pause between runs. See `docs/radio.md`.
- Stopping the station with systemd or Ctrl-C while it is still starting now exits 0, the same as a stop after startup.

## 0.11.0 (2026-12-01)

- A MeshCore or Reticulum user sends `CALL` and a callsign to pin it to their identity. One identity has one callsign, and a callsign is pinned once per network. A conflicting claim is refused and logged. The FCC lookup tags the pin but does not refuse it. See `docs/identity.md`.
- A pinned user may post with `SEND`. The post goes out as this station, as a type `B` bulletin, with a first line naming the user, the network, a short identity, and this station. A daily limit, a size limit, category and area allowlists (no `WW` or `USA` unless you list them), a content filter, and optional review sit in front of it.
- The pin replaces `ai.require_approval` for the AI assistant over MeshCore and Reticulum. Senders approved before are given `identity.grace` days. Blocked senders become identity blocks. `crossbeam ai senders` is retired.
- An optional RF check (`identity.rf_challenge`): the user sends `PIN` over packet radio for a code and returns it from the MeshCore or Reticulum identity.
- The Reticulum bridge also passes `LIST`, `READ`, `?`, `BYE`, `CALL`, `PIN`, and `SEND`, so a Reticulum user can read the board.
- New commands `crossbeam identity` and `crossbeam relay`, and Identities and Relayed posts on the settings page.
- The state database moves to schema version 2 on first start.
- The FCC license lookup works again on a fresh install. Crossbeam no longer sends `Accept: application/zip`, which the FCC download server answered with 403. A daily FCC file with no license changes (no `HD.dat`) counts as no changes instead of failing the whole lookup. The retired license-view query is no longer used.
- The FCC lookup is advisory. A failed download, a call the FCC does not list as active, or a tactical call never keeps the radio off the air. The lookup runs in the background, and the log says either that the FCC could not be read or that the FCC does not list the call as active. There is no strict mode.
- A confirmed license is still what opens the AI assistant to an unlisted radio caller, and what lets a station on the radio forward bulletins in.
- 0.10.7 was not released on its own. Its FCC fix is part of 0.11.0.

## 0.10.6

- Saving the panel works before the certificate is trusted. The browser sends that save with an empty origin, and Crossbeam accepts it. A form sent from another website is refused. The sign-in cookie and the form token are still required.
- `localhost`, `127.0.0.1`, and `::1` open the same panel when the connection is on this computer. A connection from another computer has to use the address it connected to.

## 0.10.5

- The first page in the browser sets the sysop password. Use at least 8 characters and at most 72 bytes. Spaces are kept. A control character is not allowed. Type it in both boxes. `crossbeam sysop password` can still change it later.
- A fresh install listens on every network interface. The panel is port 8443. Telnet is `0.0.0.0:8010`. Bulletin forwarding is `0.0.0.0:8011`. The modem address is `127.0.0.1:8001`. Those open after the callsign is saved and the service is restarted. Clear a box to turn that part off.
- AGW on `0.0.0.0:8000` is turned on in Graywolf. Crossbeam does not open that port. The radio stays quiet until Graywolf is listening and the FCC lists both stations.
- The panel is dark by default. Dark mode stays in the top right of every page, including sign-in. After the callsign is saved, the header shows that callsign. The footer still says Texas Packet Radio Society.
- Prompt in the panel runs the station commands on this computer.

## 0.10.4

- The apt archive is `amd64` and `arm64`. A 64-bit PC and 64-bit Raspberry Pi OS use the same install commands. There is no 32-bit package.
- `apt install crossbeam` also installs Graywolf 0.14.14. Graywolf's service is enabled and stays stopped until you start it, and it has no channel yet, so the radio stays quiet. The steps are `docs/graywolf.md`. `kiss.tnc` stays empty until you save it.

## 0.10.3

- Examples use `N0CALL` as a placeholder. The callsign box says to type the callsign on your license.

## 0.10.2

- A new operator starts with `docs/start.md`. Until the station callsign is saved, the panel shows those steps and still lists every setting.
- Turning on the radio is `docs/graywolf.md`: Graywolf in modem mode, 1200 baud AFSK, connected mode on, and `kiss.tnc` set to `127.0.0.1:6700`. After the callsign is saved, the panel shows those steps until the modem address is set.

## 0.10.1

- `crossbeam ai log` reads `ai-log.jsonl.1` as well as the current log, so the last entries stay visible after the log rotates at 4 MB.
- The LXMF bridge forwards a message only when its first word is `AI`. Extra messages reach Crossbeam and get the busy reply, instead of waiting here and being answered late. A burst past that cap is dropped.
- The bridge creates its LXMF identity at mode `0600`. The example service uses `UMask=0077`.

## 0.10.0

- An AI assistant on the station prompt. A connected packet caller types `AI` to chat with a model on Ollama, which Crossbeam talks to directly, or on an OpenAI-compatible server such as Open WebUI. The defaults are Ollama on this computer and `llama3.2:3b`. `/EXIT` returns to the prompt, and `BYE` signs off and disconnects. Each chat keeps its last six turns. Replies are plain ASCII, cut to `ai.reply` characters, and paged for 1200 baud. A dropped link or `/STOP` cancels a question.
- The assistant is off by default. It is open to radio callers whose license was checked, or to the callsigns in `ai.users`. It is limited per caller per hour, filtered for profanity and encoded text, and every question and reply is logged to `ai-log.jsonl` for the control operator.
- `ai.mesh` answers a MeshCore direct message that starts with `AI`, with a short history for each contact.
- `ai.reticulum` answers an LXMF message that starts with `AI`, through the separate Crossbeam LXMF bridge in `contrib/reticulum`. Crossbeam itself still does not speak Reticulum. Each sender keeps a short history.
- `crossbeam ai key`, `crossbeam ai test`, and `crossbeam ai log` save the API key, check the server, and show the log. `ai test` says what to fix when Ollama cannot be reached or the model is not pulled. See `docs/ai.md`.
- MeshCore and Reticulum senders wait for approval before they can reach the model. `ai.require_approval` is on by default. The settings page and `crossbeam ai senders` approve, block, or revoke them. A waiting sender hears one short reply a day. A blocked sender, and a new sender when the pending list is full, get no reply. Radio callers are unchanged.
- The LXMF bridge drops a message whose signature does not validate, including an unsigned message.
- `crossbeam ai test`, startup, and the settings page warn when `ai.url` is not a private address. The address is still used.
- The content filter also catches a long all-letter base64 blob and a similar high-entropy token. `ai.banned_words` adds words the sysop chooses.
- A line typed while an AI answer is arriving is not taken as the next question.

## 0.9.18

- Closing the packet radio after a failed license check no longer races the KISS connection.
- The install guide covers a backup of `/var/lib/crossbeam` and adding operators back to the `crossbeam` group after a purge. A Crossbeam 0.9.2 plain checksum is not accepted.

## 0.9.17

- A MeshCore companion radio announces the station callsign. A MeshCore user messages it like any other contact. LIST and READ use the same bulletin list, and a plain sentence gets a short reply in that conversation.
- A packet-radio transmission is sent only when the FCC lists both stations as active amateur licenses. That check runs again for each radio session.

## 0.9.16

- The MCP server can preview an article without saving it, and it can report the panel address and the certificate fingerprint.

## 0.9.15

- Each setting on the panel has a plain name, an example in an empty box, and a longer explanation behind the i beside the box.

## 0.9.14

- The admin panel uses the Texas Packet Radio Society mark, colors, and type. The footer says the panel is presented by the society.

## 0.9.13

- Logging out returns to the sign-in page when the browser has not trusted the certificate.

## 0.9.12

- The bulletin board is at `/bulletins`. The old `/articles` address opens that page.

## 0.9.11

- Signing in, and opening the panel, shows the bulletin board.

## 0.9.10

- The bulletin list is a board of cards. A card opens that bulletin.

## 0.9.9

- Installing the package again gives an existing state directory, including the database and the TLS key, to the new `crossbeam` user. Links are not followed.
- `article list`, `status`, `mcp`, and `page publish` and `page ingest` do not create a missing state directory.
- `connect` and `bulletin send` say permission denied when the terminal socket cannot be opened.
- `docs/install.md` checks the signing key before the key is installed.

## 0.9.8

- The settings page can choose a plugged-in radio, its USB port, a frequency, and a mode. Hamlib sets the radio. Graywolf still sends the audio and keys the transmitter.

## 0.9.7

- A Unix socket is mode 0600 before its name is published. The mode can then widen to 0660 for the crossbeam group.
- The systemd service hides devices, kernel interfaces, and extra address families. It keeps the network and NETLINK.
- An unmarked stream cannot forward bulletins. Login is the only path that creates an admin session.
- An AX.25 SABM that the engine refuses does not keep that callsign off the radio. A later SABM does not extend the first hold.

## 0.9.6

- The forward log names the bulletin id and author of each bulletin this station stores and each bulletin the peer accepts. A refusal names the sender from the proposal, including when the station id arrived first.
- The station that runs `crossbeam bulletin send` logs that forward and a failure to connect.
- `settings get` and `settings` do not create a missing state directory.
- Purging the Debian package removes the `crossbeam` user and group. The state directory stays.
- `docs/install.md` shows `gpg --show-keys` for the archive signing key.

## 0.9.5

Review fixes for forwarding, link sessions, sign-in, and the package check. The binary is built from a clean source commit.

## 0.9.4

A learned UDP return port lasts only for that AX.25 session. Forward logs name a bad checksum, a refusal, and a listed callsign from the wrong address.

## 0.9.3

Bulletin forwarding is accepted only from a listed peer. Command flags may follow the arguments.

## 0.9.2

Admin panel layout.

## 0.9.1

A browser that has not trusted the self-signed certificate can sign in.

## 0.9.0

Local MCP server and the signed apt archive.

## 0.8.0

Station prompt over telnet. Bulletins over FBB TCP.

## 0.7.0

Connected AX.25 over a KISS radio at 1200 baud.

## 0.6.0

NET/ROM routing across more than one hop.

## 0.5.0

NomadNet pages.

## 0.4.0

ASCII FBB bulletin forwarding.

## 0.3.0

AX/UDP link on UDP 10093.

## 0.2.0

Admin panel, shared settings, and the article store.
