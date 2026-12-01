# Identity pinning and sysop-relayed posting for MeshCore and Reticulum

A design proposal for Crossbeam (bbeamer41/crossbeam), for K5LEB.

Grounded in `main` at `515232e` (0.10.6 release code is `63fa66a`; later commits on main are docs only). This is a proposal only. Nothing has been filed or changed on GitHub.

## Summary

Public bulletins are one shared board, readable on all three networks: packet (the existing BBS), MeshCore (the existing `LIST` and `READ`), and Reticulum (new `LIST` and `READ`). Any non-blocked MeshCore or Reticulum identity may read that board with no `CALL` required. Licensed packet users still post as themselves, the way the BBS already works.

Pinned MeshCore and Reticulum users may also post, but never under their own identity on the air. That is sysop-relayed posting, and it is in the first version. A `SEND` from a pinned, non-blocked identity is stored under the station callsign (`station.callsign`) as author and FBB From. The body always begins with a fixed attribution line naming the network, the pinned call, a short identity, and the relaying station. The next `crossbeam bulletin send` offers it like any other station bulletin, over AX/UDP or FBB TCP. These users cannot reply as themselves on RF, cannot create personal mail, and cannot key the packet radio or start a forward under their own call. Automatic, sysop-configurable safeguards (rate limit, size cap, distribution allowlist, content filter, optional review) sit in front of the relay.

Pinning is the trust layer: an explicit `CALL`, one callsign per identity, once per network, conflict rejected with a notice to both sides. The pin unlocks relayed posting, personal-mail read (when the station has it), and the AI shortcut. Tactical calls are allowed and tagged `unknown`. The FCC lookup stays advisory; the known 403 is still fixed. Sysops can add, block, unpin, or pre-approve by identity or by callsign.

**Confirmed in the current tree:** MeshCore already offers `LIST` and `READ`. The only inbound Reticulum path is the LXMF AI bridge. There is no `SEND` or `POST` for any caller. Crossbeam does not store personal mail today. FBB private mail and NTS are refused; only bulletin type `B` is kept (`docs/bulletin.md`). The FCC check currently gates the KISS radio, not these networks. Packet BBS behavior, other than reading the same article store, is unchanged.

## Goals and non-goals

**Goals**

- Let non-blocked users read the same public bulletin board on packet, MeshCore, and Reticulum.
- Let a pinned MeshCore or Reticulum identity submit a bulletin that this station relays under the sysop's callsign, with a mandatory attribution line, never under the user's call on the air.
- Bind one callsign to one identity per network after `CALL`.
- Let a sysop add, block, unpin, or pre-approve by identity or by callsign, and review, delete, or kill a relayed bulletin.
- Keep an audit log that ties each relayed bulletin to the originating identity.
- Let a pinned identity use the AI assistant without a second approval list. AI answers go back only on that same MeshCore or Reticulum connection.
- Make the FCC lookup advisory everywhere. Still fix the `Accept: application/zip` 403 in `internal/fcc/fcc.go` (`Client.round`), and the other known lookup bugs.

**Non-goals, and a hard rule**

A MeshCore or Reticulum session must never put the user's callsign or identity into the article author, the FBB From field, or the routing. It must never create private mail or NTS, never reply as that user on RF, and never key the packet radio or enter `bulletin.Forward` itself. Relayed posts are bulletin type `B` only, and only through the relay path described here. This work does not change how licensed packet users post, does not add a personal-mail composer for these networks, does not put Reticulum inside the Crossbeam binary, and does not prove that someone holds an FCC license.

## What the code does today (confirmed)

- Radio: `cmd/crossbeam/commands.go` passes `fcc.New().Active` as `link.Config.License` when `kiss.tnc` is set. `internal/link/kiss.go` and `internal/link/radio_license.go` wait on `approveSelf`, drop inbound frames in `radioAdmit` until the other callsign passes, and refuse `dialRadio` with `station license was not confirmed`. A lookup error is treated as a denial (`finishRadio`).
- FCC client: `internal/fcc/fcc.go`. The package fails closed when the FCC cannot be read. `Client.round` sets `Accept` to `application/zip` for the zips, which is the 403 on a fresh 0.10.6 install.
- Reticulum: the bridge validates the LXMF signature, then sends `{"from": "<32-hex source hash>", "text": "..."}` to `ai.sock`. There is no callsign on the request. `ai.require_approval` queues unknown MeshCore and Reticulum senders in `ai-senders.json`.
- MeshCore identity: a direct-message frame carries a **6-byte prefix**, not a full public key. `parseContact` in `internal/meshcore/frame.go` copies six bytes, and `session.reply` uses `hex.EncodeToString(msg.prefix)` as `meshcore:ADDRESS`. Chat advert pushes are at least 148 bytes, with a type byte at offset 33; Crossbeam does not parse the key today. **Inferred:** that layout is consistent with a 32-byte public key at bytes 1–32. If it holds, store the full key when an advert is available, and treat a prefix clash with a different key as a conflict. The DM path still only presents the prefix. The companion radio is what authenticates the contact.
- BBS prompt: `internal/bbs/bbs.go` (`CommandWith`) is a one-line switch on the first word: `LIST`, `READ`, `HELP`, `BYE`, and optionally `AI`. MeshCore uses the same first-word list in `internal/meshcore/session.go` (`meshGreeting` / `reply`) and already calls `bbs.Command`. There is no `SEND` today. Articles come from the sysop (compose) or from FBB or NomadNet ingest. `bulletin.Forward` then offers every stored article on AX/UDP or FBB TCP, not on the radio. The FBB From field is the article author when that author is an AX.25 callsign (`fromCall` in `internal/bulletin/bulletin.go`). Title on the wire is at most 80 runes (`fbb.MaxSubjectRunes`). Article bodies already have to be valid UTF-8 with no control or format characters (`article.Canonical`, `MaxBodyBytes` 256 KiB). The AI package already has whole-word profanity (`Obscene`) and an encoded-text check (`Encoded`) that this filter can reuse.

## Threat model

**This stops**

- A MeshCore or Reticulum user from appearing as the on-air author or FBB sender of a bulletin. Relayed posts go out as this station, with an attribution line the sender cannot suppress.
- Unpinned or blocked identities from posting. Public bulletin read is still open to anyone not blocked.
- A later identity on the same network from taking a pinned callsign, reading that call's mail, or posting in its name. A conflicting `CALL` is rejected and the pin is left alone.
- A second callsign on one identity. A club station uses a separate identity on that network.
- The radio going down because the FCC could not be read, or because a callsign is a tactical call that is not in the FCC database.
- Obvious abuse from going out unnoticed: over-quota posts, huge bodies, wide distributions the sysop did not allow, and crude profanity, encoded, or business-looking text, as far as a best-effort filter can see. Optional review can hold everything until the sysop says yes.

**This does not stop**

- **A legal-looking post that is still a problem.** Filters are best-effort. The sysop is the control operator for what this station relays. Review mode is there for a stricter station.
- **First-contact race.** The first key to `CALL` a callsign on that network wins, and could read later mail or submit relayed posts attributed to that call. Recovery is unpin and re-pin, and the optional RF challenge is the extra check. The panel should show recent first pins.
- **Key loss, rotation, or a stolen key.** A new identity looks like a conflict. A copied private key still matches the pin.
- **Someone reading public bulletins without pinning.** That is allowed, unless they are blocked.
- **AX.25 spoofing on the packet side, or a spoofed display name.** Licensed packet users post as themselves; that path is unchanged. A display name is only a hint. `CALL` is what pins.
- **MeshCore prefix collision.** The DM identifier is 48 bits. If the full 32-byte key can be stored from an advert, a later advert with the same prefix and a different key is a conflict.
- **Proof of a license.** Pinning proves this identity has been associated with this callsign at this station.

## What they can read and post

**Public bulletins.** One shared board, readable on packet (existing BBS), MeshCore (existing `LIST`/`READ`), and Reticulum (new `LIST`/`READ`). Any non-blocked identity may read with no `CALL`. Licensed packet users post to that board as themselves. Pinned MeshCore and Reticulum users add to it only through the relay path below.

**Relayed posts.** Only a pinned or verified, non-blocked identity may `SEND`. An unknown identity is told to `CALL` first. If the RF challenge is on, posting waits until `verified`. Grace (for old AI approvals) does not grant posting, because those rows have no callsign.

**Personal mail.** Still read-only for these users, and only by the identity pinned to that callsign on that network. Crossbeam does not keep a private mailbox today; this is the gate to build, not a new mail composer. They cannot create mail, and a read must not trigger RF delivery or a forward.

**AI.** A pinned identity (or one still inside the grace period) may use the assistant. Replies go back only on that same connection, never onto the packet board or the radio.

## Sysop-relayed posting

This supersedes the earlier read-only rule. Posting by pinned MeshCore and Reticulum users is in the first version.

### Command

`SEND` and `POST` are the same command, added to `internal/bbs.CommandWith` behind a relay option, and recognized in `internal/meshcore/session.go` the same way `LIST` and `READ` already are (first word of the line). The LXMF bridge, which today only forwards `AI`, also forwards these commands.

```text
SEND ALL @ TX Net tonight
Meet at 7.
.
```

The first word is `SEND` or `POST`. An optional category and an optional `@` plus distribution may follow, using the same letter and length rules as `bulletin.to` and `bulletin.at` (`canonicalBulletinTo` / `canonicalBulletinAt` in `internal/settings/settings.go`). The rest of the first line is the title, at most 80 runes so it always fits the FBB wire. Following lines are the body, ended by a lone `.`. On MeshCore a DM is at most 133 runes (`maxTextRunes` in `frame.go`), so a post may span a few messages; keep a short in-memory compose session per contact until `.` or idle timeout, in the same spirit as the 30-minute AI thread.

If the category or distribution is omitted, `bulletin.to` and `bulletin.at` fill the gap only when that default is permitted by the relay allowlists. Today's station default for distribution is `WW`, which the default relay policy refuses, so a sender who omits `@` will be asked to pick an allowed area rather than silently posting worldwide.

A pinned user who is over quota, blocked, still in `pending_challenge`, or who sends `SEND` without a title or body is refused with a short explanation. The body is not stored.

### Author and routing

The stored article's `Author` is this station's callsign (`station.callsign`, base call). `fromCall` will therefore put that same call in the FBB From field. The user's callsign and identity never appear in the header or the routing. Category and distribution on the wire are the allowed values chosen above. Type is always `B`.

### Attribution

Crossbeam prepends one line, then a blank line, then the sender's body. The sender cannot suppress, edit, or replace that first line. If their body begins with a similar sentence, it stays below as their text; the official line is still first.

```text
Posted via MeshCore by K5ABC (id 3f9a…c21e). Relayed by K5LEB.
```

- `MeshCore` or `Reticulum`, matching the session.
- `K5ABC` is the pinned base callsign.
- `id` is the first four and last four hex digits of the identity (`meshcore:` prefix or `reticulum:` hash), with an ellipsis in between.
- If the call is tagged `unknown` or the FCC lookup could not be completed, insert `, unverified` after the id, before the period: `Posted via MeshCore by K5ABC (id 3f9a…c21e), unverified. Relayed by K5LEB.`
- `Relayed by` is the station base callsign.

That line is written by Crossbeam, not by the user, and is part of the body that is stored and forwarded.

### Forwarding

Once a relayed post is accepted (and, if review is on, approved), it is an ordinary article. The next `crossbeam bulletin send` offers it with every other stored article, over AX/UDP or FBB TCP, not over the radio, and not at the moment of `SEND`. If the sysop later runs `crossbeam page publish`, the same article can become a NomadNet page. Existing FBB size and store limits still apply.

## Safeguards

All of these are automatic. The sysop can change the settings. A failure is a refusal to the sender and an audit row; nothing is stored for forward.

| Key | Default | Meaning |
|-----|---------|---------|
| `relay.daily` | `3` | Accepted or held-for-review bulletins per identity per local calendar day. Further `SEND`s that day are refused. |
| `relay.body` | `4096` | Maximum bytes of sender body, not counting the attribution line. May be raised, but not above `article.MaxBodyBytes` (256 KiB). |
| `relay.to_allow` | `ALL` | Allowed categories. A value not on the list is refused. Empty means any category that passes the existing `bulletin.to` syntax. |
| `relay.at_allow` | empty | Allowed distributions. Empty means any syntactically valid value **except** the wide areas `WW` and `USA` (local and state or regional values are allowed). A non-empty list is a strict allowlist, and may include `WW` or `USA` if the sysop adds them. |
| `relay.banned_words` | empty | Extra whole words, on top of the same built-in profanity list the AI already uses (`ai.Obscene` in `internal/ai/text.go`). Matching is by whole word. |
| `relay.review` | `false` | When true, an accepted post waits for sysop approval in the panel or CLI before it becomes an article and before it can be forwarded. |

**Pinned-only.** Unpinned, blocked, or `pending_challenge` identities cannot post. Blocking a callsign or an identity also refuses later `SEND`s.

**Content filter (best-effort).** The title and body must be plain text that already passes `article.Canonical` (valid UTF-8, no control or format characters, no binary). Text that looks encoded or encrypted is refused, reusing `ai.Encoded` (long base64 or hex-like tokens; a URL, a callsign, or a grid square does not count) and rejecting obvious armor such as `BEGIN PGP`. Whole-word profanity is refused, using the built-in list plus `relay.banned_words`. Obvious business or advertising patterns are refused (for example "for sale", "buy now", a price with `$`, or a payment-app name). This will miss some bad posts and may flag an innocent phrase. It is a reduction of risk, not a guarantee.

**Review.** Default off. When on, the body is filtered and held in `relay_posts` as `pending_review`. It is not in the article store and is not offered to peers until the sysop approves it. Approval writes the article, with attribution, under the station call, and the post becomes eligible for the next forward. Rejection drops it and tells the sender if they are still reachable. A held post counts toward `relay.daily`.

**Cleanup.** Every relayed post has an audit row and a `relay_posts` row tying it to the network, identity, and callsign. Blocking an identity or callsign removes its not-yet-forwarded posts (held for review, or accepted but not yet offered on a successful `bulletin send`) and deletes the matching article if it was already saved locally. A bulletin that has already been forwarded is left in place; the sysop can delete it from the panel or with `crossbeam article delete`, or kill it from the same Relayed posts list. Killing a forwarded bulletin removes it from this station's store; it cannot unsay a copy a peer already took.

## State machine

A **callsign** (base call, SSID stripped, same rule as `fcc.BaseCall`) plus a **network identity** — `reticulum:` and 32 hex, or `meshcore:` and the 12-hex prefix (full 64-hex key when known) — moves through:

```
unknown
  → blocked            (sysop blocked this callsign or this identity)
  → pending_challenge  (opt-in RF challenge is on; CALL received, not yet proven)
  → pinned             (TOFU after CALL, or sysop pre-approval)
  → verified           (inbound RF challenge passed; a stronger pin)
```

Uniqueness is per network: one identity, one callsign, and one pin for that callsign on each network. Blocked wins over everything else. A sysop can unpin, re-pin, pre-approve (straight to pinned, which skips the challenge), or block. With the defaults, `pinned` is the steady state. An unknown, non-blocked identity may read public bulletins. `CALL` unlocks relayed posting, personal-mail read, and the AI shortcut. If the challenge is on, public bulletin read still works during `pending_challenge`; posting and personal mail wait until `verified`. A conflict is an event, not a stored state: the message is rejected, both sides are notified, the pin does not change, and there is no hold queue for `CALL`. Review mode holds only relayed bulletin bodies, not identity claims.

**RF challenge.** Already accepted as opt-in and inbound only. It also gates posting when it is on, because a first-contact impostor could otherwise submit posts attributed to that call. Default remains off. The claimant connects to this BBS over packet, types `PIN` to see a short code, and returns `PIN ABCD-1234` from the same MeshCore or Reticulum identity. Crossbeam never starts an outbound connect.

## Data model

Add a schema version 2 in `internal/store/store.go` (`migrate` today has no upgrade path). Keep this in `crossbeam.db`.

- `identity_pins` — `callsign`, `network` (`reticulum` or `meshcore`), `address`, optional `full_key`, `state` (`pinned` / `verified` / `pending_challenge`), `pinned_at`, `verified_at`, `note`. Unique on `(network, address)` and unique on `(network, callsign)`.
- `identity_blocks` — a callsign, a `(network, address)`, or both, with `created_at` and `reason`.
- `identity_challenges` — `callsign`, `network`, `address`, `code`, `expires_at`, `created_at`.
- `identity_grace` — legacy approved AI senders: `network`, `address`, `expires_at`, `last_reminded`, `reminds_on`.
- `relay_posts` — `id`, `network`, `address`, `callsign`, `title`, `to_addr`, `at_addr`, `body` (sender text only), `attrib` (the official first line), `state` (`pending_review` / `queued` / `forwarded` / `rejected` / `killed`), `article_row_id` (set once saved), `created_at`, `forwarded_at`, `detail`. This is the rate-limit source (count `pending_review` and `queued`/`forwarded` for that identity with `created_at` on the local calendar day) and the cleanup source for not-yet-forwarded posts.
- `identity_audit` — `at`, `callsign`, `network`, `address`, `decision` (`pinned`, `allowed`, `rejected`, `blocked`, `unpinned`, `challenged`, `verified`, `grace_reminded`, `grace_expired`, `fcc_unknown`, `fcc_unchecked`, `relayed`, `relay_held`, `relay_rejected`, `relay_approved`, `relay_killed`), `via` (`reticulum`, `meshcore`, `sysop`), optional `relay_id`, optional short `detail`. No licensee names, addresses, or FRNs.

File mode stays with the state directory (`0700`) and the database.

## Other config

| Key | Default | Meaning |
|-----|---------|---------|
| `identity.rf_challenge` | `false` | When true, a new `CALL` stays `pending_challenge` until the inbound RF check succeeds, or the sysop pre-approves the pair. Personal mail and relayed posting wait until then. Public bulletin read does not. |
| `identity.grace` | `30` | Days that an already-approved AI sender keeps assistant access without `CALL`. Grace does not grant posting. |

There is no `fcc.required` switch. The grace reminder window (start when 5 days remain, at most two messages a day, only on that same MeshCore or Reticulum connection) is fixed policy. `ai.require_approval` is retired for both networks; the pin, or a still-live grace row, is the AI gate.

## Message flow

1. MeshCore DMs already reach `session.reply` and the BBS prompt. The LXMF bridge also forwards `LIST`, `READ`, `CALL`, `PIN`, `SEND`/`POST`, `?`, and `BYE`. Unsigned or badly signed LXMF is still dropped. The BBS path does not require `ai.enabled`.
2. If the identity or callsign is blocked: no board access, no AI, no post, no reply, audit `blocked`.
3. `LIST` and `READ` for public bulletins are served to any non-blocked identity, on the same connection only.
4. Personal-mail read, when that exists, is allowed only for a pin (or verified pin) to that callsign on this network.
5. `CALL K5LEB` is the only way to claim a callsign. A display name may be hinted but never pins by itself. A valid first `CALL` on a free callsign writes the pin (`pending_challenge` if the challenge is on). An FCC miss is tagged `unknown` or `fcc_unchecked` and does not stop the pin. A conflict or a second callsign is rejected, with notices, and the pin is not changed.
6. `SEND` runs the relay path above. The only article write these sessions may perform is that path, and only with the station call as author.
7. AI is allowed for a pinned, verified, or in-grace identity. The answer stays on the same connection and is not stored as an article.

## Sysop UX

The Identities section remains as already specified: pin, block, or unpin by identity or by callsign, or both; recent first pins, pending challenges, live grace rows, and recent rejections at the top.

A "Relayed posts" section (panel and CLI) lists held, queued, and recent forwarded or killed posts: title, category, distribution, time, pinned call, network, short identity, FCC tag, and state. The sysop can approve or reject a held post, or delete or kill a queued or already-saved bulletin. Blocking from Identities also says how many not-yet-forwarded posts were removed.

```text
crossbeam identity list
crossbeam identity pin reticulum:ADDRESS CALL
crossbeam identity pin meshcore:ADDRESS CALL
crossbeam identity unpin CALL
crossbeam identity block CALL | reticulum:ADDRESS | meshcore:ADDRESS
crossbeam identity unblock CALL | reticulum:ADDRESS | meshcore:ADDRESS
crossbeam identity log
crossbeam relay list
crossbeam relay approve ID
crossbeam relay reject ID
crossbeam relay kill ID
```

Alerts for conflicts, filter refusals, and new held posts go to the Crossbeam log and to a visible count on the panel. Times are in the station's local time.

## Code to change

| Area | Where |
|------|--------|
| Trust layer | New package `internal/identity` (decide, pin, block, challenge, grace, audit). |
| Relay path | New package or the same identity package: parse `SEND`, apply filters and quotas, write attribution, save through `store.SaveArticle` only with `station.callsign` as author, record `relay_posts`. |
| Schema | `internal/store/store.go`: `schemaVersion` 2 and a real `migrate`. Mark an article row forwarded when `bulletin.Forward` gets a peer `+` for that BID, so cleanup can tell queued from forwarded. |
| Settings | `internal/settings` (identity keys, `relay.*`), `docs/settings.md`. |
| Radio is never FCC-gated | `internal/link/radio_license.go` and the `License` contract in `internal/link/link.go`. Update `docs/radio.md` and `internal/link/kiss_test.go`. |
| FCC still fixed | `internal/fcc/fcc.go` (`Client.round`): stop sending `Accept: application/zip`. Treat a daily zip without `HD.dat` as no changes. Drop or stop depending on the retired license-view API. Cache the weekly parse. Split the "could not check" and "not an active license" messages. See `/workspace/crossbeam-0106-test/fcc-issue-draft.md`. |
| Reticulum bridge | `contrib/reticulum/crossbeam-lxmf-ai`, `internal/ai/socket.go`: pass `LIST` / `READ` / `CALL` / `PIN` / `SEND`. |
| MeshCore | `internal/meshcore/session.go` and `frame.go`: `CALL` / `PIN` / `SEND` and compose sessions; parse a full key from a chat advert once the layout is confirmed. |
| BBS | `internal/bbs/bbs.go` `CommandWith`: add `SEND`/`POST` when the session is a relay-capable MeshCore or Reticulum pin. Help text lists it only then. Packet prompt behavior is not changed here. |
| Hard write guard | These sessions may create a type `B` article only through the relay path. No private mail, no NTS, no direct `Forward`, no radio transmit. |
| AI approval | `internal/ai/senders.go`, `internal/ai/messages.go` (`screen`): a pinned, verified, or in-grace identity skips the pending list. |
| Panel and CLI | `internal/admin/handlers.go`, `internal/admin/web/templates.html`, `cmd/crossbeam`. |
| Docs | New `docs/identity.md`, plus short updates in `docs/ai.md`, `docs/bulletin.md`, `docs/meshcore.md`, `docs/radio.md`, and `docs/PLAN.md`. |

## Migration

Opening the database upgrades schema 1 → 2 and adds empty identity and relay tables. There are no existing pins or relayed posts to import.

Radio behavior changes on upgrade: the KISS link is no longer dropped because the FCC could not be read, and a tactical call (tagged `unknown`) is no longer kept off the air. The 403 fix should still ship.

Reticulum and MeshCore rows in `ai-senders.json` are superseded as already specified: blocked addresses become `identity_blocks`; approved addresses get a 30-day AI grace (reminders only in the last 5 days, at most twice a day, on that same connection) and must `CALL` to pin before posting or reading personal mail; pending entries are dropped; the Identities section replaces the AI senders approval path.

## Test plan

- Identity: first `CALL` pins, a second identity on the same network is rejected, a second callsign on one identity is rejected, the same callsign may be pinned once on Reticulum and once on MeshCore, block by callsign or by identity, challenge pass / expire, grace does not allow `SEND`.
- Read path: a non-blocked, unpinned identity can `LIST` and `READ` bulletins and cannot `SEND`; a blocked identity cannot read or post.
- Relay: an unpinned `SEND` is refused; a pinned `SEND ALL @ TX Title` stores an article whose `Author` is the station call, never the user; the body starts with the official attribution line (and `, unverified` for a tactical call); the sender cannot omit that line; a fourth post the same day is refused; `@WW` is refused under the default policy; `WW` on a non-empty allowlist is accepted; a profane or encoded body is refused; `relay.review=true` holds the post out of the article store until approve; after approve, `Forward` offers it with From equal to the station call; blocking the identity deletes a queued or held post and leaves an already-forwarded article until `kill` or `article delete`.
- Hard guard: a crafted command from these sessions cannot `SaveArticle` except through the relay path, and cannot create private mail or start `Forward`.
- FCC: `Client.round` without the Accept header; radio and these paths continue when `Active` returns an error or false.
- AI: a pinned or in-grace identity reaches the model; answers are not stored as articles.
- Panel and CLI: CSRF as with `/ai/senders`; approve, reject, and kill; `pin` / `block` accept a callsign, a `reticulum:` or `meshcore:` identity, or both.

## Part 97

The sysop remains the control operator for this station. A relayed bulletin is third-party traffic that the station has accepted and is sending under `station.callsign`. It does not go out as the MeshCore or Reticulum user's own RF transmission. The attribution line and the audit log (callsign, identity, time, decision, relay id) are the traceability for who submitted it.

The filters are there to reduce obvious Part 97 problems: obscenity, messages with obscured meaning or encryption, and business or advertising communications (47 CFR 97.113). They are best-effort. They do not take the responsibility off the sysop. Review mode (`relay.review`) is for a station that wants every relayed post held until the sysop has read it. MeshCore and Reticulum users still never key the packet radio themselves, and AI answers still go back only on the same connection they arrived on.

## Decisions

1. **Claiming a callsign.** Confirmed. Senders claim a callsign with an explicit `CALL` command. A display name is only a hint, never a pin.
2. **Sysop-relayed posting.** Brodie's later decision, superseding the earlier read-only rule. Pinned, non-blocked MeshCore and Reticulum users may post bulletins in the first version, but never under their own identity on the air. The station call is the author and FBB From. A mandatory attribution line names the origin. They cannot reply as themselves on RF, cannot create personal mail, and cannot key the radio or forward under their own call. Unpinned users can still read public bulletins.
3. **Conflicts.** Confirmed. A different identity on the same network claiming a pinned callsign is rejected. There is no hold queue for `CALL`. The sysop and the sender are notified.
4. **FCC is advisory only.** Confirmed. There is no `fcc.required` setting and no fail-closed radio mode. A failed lookup, an inactive record, or a tactical call tagged `unknown` never blocks the radio or a read. The 403 and the other lookup bugs are still fixed.
5. **One callsign per identity, once per network.** Confirmed. A club call must use its own identity. The same callsign may be pinned once on Reticulum and once on MeshCore. The sysop can unpin and re-pin.
6. **RF challenge, inbound only, opt-in.** Confirmed. It helps with the first-contact race before personal mail or a relayed post. It is not required for public bulletin read. Default remains off. Crossbeam never starts an outbound connect.
7. **AI approval.** Confirmed. A pinned identity skips the old `ai.require_approval` path. Already-approved AI senders get `identity.grace` (default 30 days), with reminders only in the last 5 days, at most twice a day. After grace expires without `CALL`, they must `CALL` to pin before AI, mail, or posting. They can still read public bulletins if they are not blocked. Grace does not grant posting.
8. **Tactical calls.** Confirmed. On VHF packet there will not be foreign calls. Tactical calls are allowed and tagged `unknown`, and the attribution line adds `unverified`. The identity pin is the real control.
9. **MeshCore pins.** Confirmed. A MeshCore caller is pinned to the 6-byte (12 hex) prefix on each DM. If the full 32-byte public key can be parsed from a chat advert, it is stored too, and a prefix clash with a different key is treated as a conflict.
10. **Who can read what.** Confirmed. Public bulletins are one shared board on packet, MeshCore, and Reticulum. Any non-blocked identity may read them with no `CALL`. Personal mail is readable only by the identity pinned to that callsign on that network. Licensed packet users still post as themselves. Pinned MeshCore and Reticulum users post only through the relay in decision 2.
11. **Relay safeguards.** Rate limit, body cap, distribution allowlist (default: no `@WW` / `@USA`), best-effort content filter, and optional review (default off) are all automatic and sysop-configurable, as specified above.

The earlier withdrawal of `SEND` and of sender-chosen category and distribution is itself withdrawn, in the form described here. A packet-`SEND` follow-up for AX.25 callers is still out of scope.
