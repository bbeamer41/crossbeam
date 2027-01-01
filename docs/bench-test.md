# No-Radio Bench Test

The bench test runs two real Crossbeam stations (`K5TST-1` and `K5TST-2`) end to end on one Linux computer with no radios, no antennas, and no kernel loopback module.

## How it works

Each Crossbeam station connects over KISS TCP (`--kiss`) to its own Dire Wolf 1200-baud AFSK modem. Both Dire Wolf instances talk to a private, temporary PulseAudio daemon that creates two null sinks:

- Dire Wolf A transmits into `dw_a_tx` and receives from `dw_b_tx.monitor`.
- Dire Wolf B transmits into `dw_b_tx` and receives from `dw_a_tx.monitor`.

Real AX.25 frames (`SABM`, `UA`, `I`, `RR`, `DISC`) are modulated to 1200-baud Bell 202 AFSK audio by one Dire Wolf instance and demodulated from audio by the other. Host audio settings are untouched, and `snd-aloop` is not needed.

Crossbeam talks to any KISS TCP TNC via `--kiss` (Graywolf in packaged installs, or Dire Wolf directly). Using Dire Wolf here exercises the same KISS TCP link layer and AX.25 stack that real users run.

## Prerequisites

On Debian or Ubuntu:

```bash
sudo apt-get update
sudo apt-get install -y direwolf pulseaudio pulseaudio-utils libasound2-plugins
```

Go (matching `go.mod`) is required to build Crossbeam unless `CROSSBEAM_BIN` is set.

## Running the bench test

### Shell script

```bash
./scripts/bench/run.sh
```

Optional environment variables:

- `CROSSBEAM_BIN`: path to a prebuilt `crossbeam` binary (skips `go build`).
- `BENCH_LOG_DIR`: directory where `pa.log`, `dw_a.log`, `dw_b.log`, `cb_a.log`, `cb_b.log`, and `session.log` are kept after the run.
- `BENCH_PORT_BASE`: starting TCP port for local KISS, HTTP, and FBB listeners (default `18300`).

### Go integration test

The Go integration test is behind the `bench` build tag so normal `go test ./...` and `go test -race ./...` stay fast and do not require Dire Wolf or PulseAudio:

```bash
go test -v -tags=bench -timeout=2m -run TestBenchNoRadio ./cmd/crossbeam
```

The Go test allocates free local TCP ports dynamically and synchronizes on the `K5TST-1>` BBS prompt rather than fixed sleeps.

## Scenarios covered

1. **Connect and BBS greeting over 1200-baud AFSK**: Station B (`K5TST-2`) runs `crossbeam connect K5TST-1` with no `link.peers` or `telnet.peers`, forcing the connection over KISS TCP and Dire Wolf AFSK audio. Verifies the SID banner (`[CROSSBEAM-...-FHM$]`), greeting, and prompt.
2. **List and read a bulletin over 1200-baud AFSK**: Station A holds a seeded bulletin (`"Bench Bulletin"`). Station B sends `LIST` and `READ 1` over AX.25 and verifies the title, author, and body.
3. **Post and read back personal mail, Heard list, and clean disconnect over 1200-baud AFSK**: Station B sends `SP K5TST-1 ...`, checks `LM`, `RM 1`, `HEARD`, and disconnects with `BYE`. The test also checks both Dire Wolf logs to confirm real `SABM`, `UA`, and `I` frames were decoded from audio.
4. **Bulletin forwarding over FBB TCP**: Station A runs `crossbeam bulletin send K5TST-2` over FBB TCP (`--fbb` / `--fbb-peers`) and verifies `sent 1 received 0` and that Station B's `article list` contains the forwarded bulletin.
   - *Note on RF forwarding*: Crossbeam's `crossbeam bulletin send` only initiates outbound forwarding to peers listed in `link.peers` (AX/UDP) or `fbb.peers` (FBB TCP); it does not initiate outbound forwarding over KISS RF. Inbound FBB forwarding over KISS RF also requires the caller's callsign to pass the advisory FCC license lookup.

## What this proves — and what it does NOT prove

**Proves:**
- Crossbeam's KISS TCP client, AX.25 framing, connected-mode state machine (`SABM`/`UA`/`I`/`RR`/`DISC`), BBS prompt, bulletin listing/reading, personal mail (`SP`/`LM`/`RM`), Heard tracking, and FBB TCP forwarding all work end to end.
- Packets survive real 1200-baud Bell 202 AFSK modulation and demodulation through Dire Wolf.

**Does NOT prove (still needs a quick on-air confirmation later):**
- Real RF propagation, fading, noise, hidden-node collisions, or digipeaters.
- Real transceiver behavior: PTT keying (VOX, serial RTS/DTR, CM108, CAT), TXDELAY/TXTAIL tuning on physical radios, or RF interference / ground loops.
- Real sound card / Digirig / SignaLink input and output audio levels.
- Packaged Graywolf wizard and systemd service setup on a target host.
