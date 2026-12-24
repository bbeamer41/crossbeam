# FBB bulletins

Use this when the board should trade notes with another BBS. One forward sends every article this station holds and takes the bulletins the other station offers. The text is readable. It is not compressed and it is not encrypted.

The exchange rides on the AX.25 session from [link.md](link.md), or on FBB TCP from [peers.md](peers.md). Private mail and NTS traffic are refused. Only bulletin type `B` is stored.

## Send

The link has to be running. A station in `link.peers` is dialed on AX/UDP. A station that is not in that list is dialed on FBB TCP when it is in `fbb.peers`. See `docs/peers.md`. The radio and NET/ROM are not used.

```bash
crossbeam bulletin send W1AW-1 --state /var/lib/crossbeam
```

With the systemd layout the terminal socket is `/run/crossbeam/terminal.sock`. `--socket` selects that path. The command waits until the exchange finishes and prints `sent N received N`. Stopping the command closes the forward and releases the callsign, including while the link is still connecting. A second run sends the same articles again. The peer answers `-` for a bulletin id it already has, and nothing new is stored.

`bulletin.to` and `bulletin.at` set the category and the distribution. The defaults are `ALL` and `WW`. A post relayed for a MeshCore or Reticulum user keeps the category and area that user chose within `relay.to_allow` and `relay.at_allow`, and its From is this station. See `docs/identity.md`.

An incoming forward, on AX/UDP, telnet, or FBB TCP, is accepted only from a listed peer. An unlisted caller can still send `?`, `LIST`, `READ`, and `BYE`. A forward from anyone else is answered with `FQ` and is not stored. Peer forwarding trusts the peer's IP address. On AX/UDP a listed station is accepted from its IP address on any port, and on telnet and FBB TCP any connection from a listed address is accepted. Any program on a listed peer's computer can therefore forward as that station. Use peer forwarding on a trusted LAN or VPN only, not on the open internet. The author of a stored bulletin is still the sender field of the proposal. The log names the bulletin id and the author of every bulletin this station stores and every bulletin the peer accepts. A refusal names the sender from the proposal, including when the station id arrived first. The station that runs `crossbeam bulletin send` writes those lines too, and it writes a failure to connect.

## What is on the wire

The called station sends a station id, the `Crossbeam CALL` line, and the `CALL>` prompt. The caller sends its own station id and then the proposals. A person can still send `?`, `LIST`, `READ`, or `BYE` if the first line is not a forwarding command.

The station id looks like `[CROSSBEAM-0.12.1-FHM$]`. The version is the program version. `F` is batch forwarding, `H` is a hierarchical address, `M` is a message id, and `$` is a bulletin id. Compressed forwarding is not offered.

A proposal is one or more lines, then a checksum line:

```text
FB B N0CALL WW ALL NIGHT 23
F> B0
```

That size is the subject `Net tonight`, a carriage return, the body `Meet at 7.`, and the final `0x1A`. The checksum `B0` is the two's complement of the 8-bit sum of the proposal line and its carriage return. The plain sum of that line is `50`.

The fields are the command, the type (`B`), the sender, the distribution, the category, the bulletin id, and the size in bytes. At most five proposals are sent together. A block stays near 10 KB unless a single message is larger, in which case that message is its own block.

The answer is `FS` and one mark per proposal. `+` accepts it. `-` rejects it or means the peer already has that id. `=` and `H` defer it to a later forward. `R` and `E` are treated as rejects. Crossbeam sends only `+` and `-`.

An accepted message is the subject, a carriage return, the body with carriage returns, and a final byte `0x1A`. The size counts all of those bytes. Lines may use a carriage return or a carriage return and a line feed. The line feed is not part of the checksum. In a message, a carriage return and line feed is one line ending, not a blank line.

After the bodies, the peer offers its own bulletins, or sends `FF` when it has nothing more, or `FQ` to close. `FS` may be followed immediately by the next proposal when every proposal was rejected.

A line that starts with `;` is a comment and is ignored.

## Article fields

| Article | Bulletin |
| --- | --- |
| Title | Subject, at most 80 characters |
| Author | Sender, when the author is an AX.25 callsign. Otherwise this station's callsign. |
| ID | Bulletin id, when it is 1 to 12 letters, digits, hyphens, or underscores. A longer or empty id is replaced by a stable id of at most 12 characters. |
| Body | Message text. A carriage return, or a carriage return and line feed, becomes one newline, then the article rules in `docs/article.md` apply. Routing lines that begin with `R:` stay in the body. |
| Created | Not sent. The receiver stores the time it accepted the bulletin. |

The receiver stores the bulletin id as the article id and the sender as the author. A title, author, id, and body therefore come back in that form. Created becomes the receive time. A title longer than 80 characters is not offered. The other station's bulletins are still accepted, and this station sends `FF`.

## Checksum

`F>` may stand alone. A peer that sends two hex digits is checked. The value is the two's complement of an 8-bit total of every proposal line, including the carriage return at the end of each line, and not including the `F>` line. That is the ASCII proposal checksum published for F6FBB. It is written as two uppercase hex digits. A following line feed is ignored and is not added. The checksum used on a compressed binary block is a different sum, and compressed forwarding is not implemented. This matches the published ASCII rule. It has not been run against a LinBPQ node. A wrong checksum, a missing field, or a bad character ends the session and is named in the forward log. Nothing from that proposal is stored. Two Crossbeam nodes use this sum. A peer that still sends the plain sum has to be upgraded before the two stations can exchange bulletins. Crossbeam 0.9.2 sent that plain sum, and this version does not accept it.

## Limits

One framed message, including the subject, the carriage returns, the body, and the final `0x1A`, may be at most 256 KiB. An article whose framed message is larger stops `crossbeam bulletin send` before it dials and names that article. The other station's bulletins are still accepted, and this station sends `FF`. A session accepts at most 100 new bulletins and 2 MiB of message text. A larger offer ends the session before the `FS` line, so the peer retries it later. Bulletins already stored stay stored.

A peer bulletin is deferred with `=` when the store already holds 2000 articles or 32 MiB of body text. It is offered again on a later forward. The admin panel can still save an article. `crossbeam article delete ROW --state DIR` removes one article and frees that room. Shortening a body in the admin panel frees bytes as well.

A line that starts with `***` is an error from the peer. The forward stops and reports that text. A bad message after `+` is not stored, so the peer can offer it again.
