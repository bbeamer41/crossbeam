# Identities and relayed posts

MeshCore and Reticulum users have a key, not a callsign. Since 0.11.0 a user ties a callsign to that key with `CALL`. A pinned user may use the AI assistant and post bulletins through this station. Those posts go out as this station, never as the user. The design is `docs/design/identity-pinning.md`.

## Who can do what

| | Read `LIST`, `READ` | AI assistant | Post with `SEND` |
|---|---|---|---|
| Not pinned | yes | no, told to send `CALL` | no |
| AI sender approved before 0.11.0, not pinned | yes | yes, until its grace runs out | no |
| Pinned | yes | yes | yes |
| Pinned, RF check on and not proven | yes | no | no |
| Blocked callsign or identity | no reply at all | no reply | no reply |

The AI assistant still needs `ai.enabled`, and `ai.mesh` or `ai.reticulum`. Reading and posting do not.

## CALL

A user sends `CALL` and a callsign, such as `CALL K5ABC`. The SSID is dropped, so `K5ABC-7` pins `K5ABC`.

- The first `CALL` from an identity pins that callsign to it.
- One identity has one callsign. A second `CALL` with another callsign is refused. A club call needs its own identity.
- A callsign is pinned to one identity per network. The same callsign may be pinned once on MeshCore and once on Reticulum. A claim of a callsign already pinned on that network is refused, and you are told in the log and the audit.
- A MeshCore identity is the 12-hex prefix a direct message carries. When an advert from that contact was heard, the full 64-hex key is kept with the pin. A later message from a different key with the same prefix is refused as a conflict.
- Crossbeam looks the callsign up in the FCC data and tags the pin `active`, `unknown`, or `unchecked`. The tag is advisory. A callsign the FCC does not list is still pinned. The tag is shown to you and decides whether the attribution line says "unverified".

## RF check

`identity.rf_challenge` is off by default. When it is on, a new pin waits for proof that the user is on the air with that callsign:

1. The user connects to this station over packet radio, on the KISS radio, as that callsign.
2. At the prompt they send `PIN`. The station answers with a code such as `ABCD-EFGH`, good for 30 minutes.
3. From the MeshCore or Reticulum identity, they send `PIN ABCD-EFGH`.

`PIN` on the packet prompt answers only a session heard on the radio. It is not offered over AX/UDP, telnet, or FBB TCP. Crossbeam never starts an outbound connection for this.

## SEND

A pinned user posts with:

```text
SEND ALL @ TX Net tonight
Check in on 146.94 at 8 pm.
.
```

The first line is `SEND` (or `POST`), an optional category, `@` and an area, and the title. The text follows, and a line with a single period ends it. Over Reticulum the whole post is one LXMF message. Over MeshCore a post may span several direct messages: the station says to keep going, and the post ends with a message that is a single period. `/CANCEL` drops it. An unfinished MeshCore post is dropped after 30 minutes.

Without `@`, every word after `SEND` is the title, and the category and area are the station's `bulletin.to` and `bulletin.at`. The default `bulletin.at` is `WW`, which is refused unless `relay.at_allow` lists it, so a post usually names its area. A category is read only together with `@`, as in `SEND SWAP @ TX`.

The post is checked in this order: the pin, the title (80 characters at most), the category and area, the size, the content filter, and the daily limit. A refusal is answered on the same connection and written to the audit log.

- `relay.daily` posts a day per identity, counted by local day. `0` turns posting off.
- `relay.body` bytes of text at most. Over Reticulum the bridge carries about 12 KB.
- `relay.to_allow` categories. `ALL` by default.
- `relay.at_allow` areas. Empty allows any area except `WW` and `USA`. List them to allow them.
- The filter refuses PGP blocks and encoded text, obscene words, `relay.banned_words`, common sales phrases, and prices such as `$50`. It is best-effort screening for 47 CFR 97.113. It does not take the responsibility off you.
- With `relay.review` on, every post waits for you.

## What goes on the air

A relayed post is stored with this station's callsign as author and goes out as an ordinary type `B` bulletin from this station with the next `crossbeam bulletin send`. The body always starts with an attribution line the user cannot remove:

```text
Posted via MeshCore by K5ABC (id a1b2...e5f6). Relayed by K5LEB.

Check in on 146.94 at 8 pm.
```

`, unverified` follows the id when the FCC did not list the callsign as active. The user's callsign is never the author, the FBB From, or the route. A MeshCore or Reticulum user cannot send private mail, cannot reply as themselves on RF, and never keys the radio.

The store refuses a relayed article without the station callsign or without the attribution line. That check sits below the identity code, so no other path writes one.

## Sysop commands

```text
crossbeam identity list [--state DIR]
crossbeam identity pin meshcore:ADDRESS|reticulum:ADDRESS CALL [--state DIR]
crossbeam identity unpin CALL|meshcore:ADDRESS|reticulum:ADDRESS [--state DIR]
crossbeam identity block CALL|meshcore:ADDRESS|reticulum:ADDRESS [REASON] [--state DIR]
crossbeam identity unblock CALL|meshcore:ADDRESS|reticulum:ADDRESS [--state DIR]
crossbeam identity log [-n COUNT] [--state DIR]
crossbeam relay list [-n COUNT] [--state DIR]
crossbeam relay approve N|reject N|kill N [--state DIR]
```

A MeshCore address is the 12-hex prefix; a full 64-hex key is cut to it. A Reticulum address is the 32-hex LXMF address. `pin` skips the RF check. `block` also removes that user's posts that were not forwarded yet. `kill` removes a post's article from this station; a copy a peer already took stays there.

The settings page has the same actions under Identities and Relayed posts, with the last 30 decisions. An empty page says `No one is pinned.` and `No relayed posts.`

Pin asks for an identity and a callsign. A MeshCore identity looks like `meshcore:` and the 12-hex prefix. A Reticulum identity looks like `reticulum:` and the 32-hex LXMF address. Unpin and Block sit on each pinned row. Unblock sits on each blocked row. A second pin of a callsign already pinned on that network is refused with `that callsign or identity is already pinned on this network`.

A post waiting for review shows Approve and Reject. After you approve it, the state is queued and Kill replaces Approve. The bulletin list then shows this station's callsign as the author. The body starts with the attribution line, which still names the sender. Kill removes that article from this station. A copy a peer already took stays there. The day-to-day place for these buttons is [panel.md](panel.md).

The audit log keeps the last 5000 decisions: the callsign, the identity, the decision, and a short detail. It keeps no FCC names or addresses.

## Upgrading from 0.10

`ai.require_approval` and `crossbeam ai senders` are retired. The first time 0.11.0 starts it reads `ai-senders.json` once:

- A blocked sender becomes an identity block.
- An approved sender keeps AI access for `identity.grace` days (30 by default). In the last 5 days the answer starts with a reminder to send `CALL`, at most twice a day. Grace does not allow `SEND`.
- A pending sender is dropped.

The file is left in place. The state database moves to schema version 2. An older Crossbeam cannot open it afterwards.

Version 0.12.3 moves that database to schema version 3 for personal mail and the heard list. An older Crossbeam cannot open it afterwards.

## Limits

- The FCC tag and the RF check are the only checks that the user holds the callsign. Without the RF check, the first `CALL` wins. Use `unpin` and `block` when someone claims a call that is not theirs.
- A MeshCore identity without a heard advert is only a 6-byte prefix.
- The panel's identity actions and the running service each hold their own lock. Two changes to the same pin at the same moment are settled by the database, not by the order you clicked.
