#!/usr/bin/env bash
# Copyright (C) 2026 K5LEB
# SPDX-License-Identifier: GPL-3.0-or-later
#
# End-to-end no-radio bench test for Crossbeam.
# Runs two Crossbeam stations (K5TST-1 and K5TST-2), each connected over KISS TCP
# to its own Dire Wolf 1200-baud AFSK modem. The two modems exchange real Bell 202
# AFSK audio through an isolated PulseAudio daemon with two null sinks.

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PORT_BASE="${BENCH_PORT_BASE:-18300}"

KISS_A=$((PORT_BASE + 1))
KISS_B=$((PORT_BASE + 2))
HTTP_A=$((PORT_BASE + 11))
HTTP_B=$((PORT_BASE + 12))
FBB_A=$((PORT_BASE + 21))
FBB_B=$((PORT_BASE + 22))

for cmd in direwolf pulseaudio pactl; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "missing required tool: $cmd" >&2
    echo "install dependencies on Debian/Ubuntu with:" >&2
    echo "  sudo apt-get install -y direwolf pulseaudio pulseaudio-utils libasound2-plugins" >&2
    exit 1
  fi
done

WORK_DIR="$(mktemp -d)"
LOG_DIR="${BENCH_LOG_DIR:-$WORK_DIR/logs}"
mkdir -p "$LOG_DIR"

PA_PID=""
DW_A_PID=""
DW_B_PID=""
CB_A_PID=""
CB_B_PID=""

dump_logs() {
  echo "--- Bench logs (in $LOG_DIR) ---" >&2
  for f in pa.log dw_a.log dw_b.log cb_a.log cb_b.log session.log; do
    if [ -s "$LOG_DIR/$f" ]; then
      echo "=== $f ===" >&2
      tail -n 40 "$LOG_DIR/$f" >&2
    fi
  done
}

cleanup() {
  local status=$?
  for pid in "$CB_A_PID" "$CB_B_PID" "$DW_A_PID" "$DW_B_PID" "$PA_PID"; do
    if [ -n "$pid" ]; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  wait 2>/dev/null || true
  if [ "$status" -ne 0 ]; then
    dump_logs
  fi
  rm -rf "$WORK_DIR"
  exit "$status"
}
trap cleanup EXIT INT TERM

wait_for_port() {
  local port="$1"
  local tries=50
  for _ in $(seq 1 "$tries"); do
    if (echo >/dev/tcp/127.0.0.1/"$port") 2>/dev/null; then
      return 0
    fi
    sleep 0.1
  done
  echo "timed out waiting for TCP port 127.0.0.1:$port" >&2
  return 1
}

if [ -n "${CROSSBEAM_BIN:-}" ]; then
  BIN="$CROSSBEAM_BIN"
else
  if ! command -v go >/dev/null 2>&1; then
    echo "missing required tool: go (or set CROSSBEAM_BIN)" >&2
    exit 1
  fi
  BIN="$WORK_DIR/crossbeam"
  echo "[bench] building crossbeam..."
  (cd "$ROOT_DIR" && go build -o "$BIN" ./cmd/crossbeam)
fi

# Start an isolated PulseAudio daemon so host audio is untouched and no kernel
# loopback module (snd-aloop) is required.
unset PULSE_SERVER PULSE_COOKIE DISPLAY
export DBUS_SESSION_BUS_ADDRESS="unix:path=/nonexistent"
export XDG_RUNTIME_DIR="$WORK_DIR/run"
export PULSE_RUNTIME_PATH="$WORK_DIR/run/pulse"
mkdir -p "$PULSE_RUNTIME_PATH"
chmod 700 "$XDG_RUNTIME_DIR" "$PULSE_RUNTIME_PATH"
export PULSE_SERVER="unix:$PULSE_RUNTIME_PATH/native"

echo "[bench] starting isolated PulseAudio with cross-wired null sinks..."
pulseaudio --daemonize=no --exit-idle-time=-1 --disallow-exit --disallow-module-loading=no \
  --use-pid-file=no \
  --load="module-native-protocol-unix socket=$PULSE_RUNTIME_PATH/native auth-anonymous=1" \
  --load="module-null-sink sink_name=dw_a_tx rate=44100 channels=1 format=s16le" \
  --load="module-null-sink sink_name=dw_b_tx rate=44100 channels=1 format=s16le" \
  -n >"$LOG_DIR/pa.log" 2>&1 &
PA_PID=$!

for _ in $(seq 1 50); do
  if pactl info >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
pactl info >/dev/null
pactl set-sink-volume dw_a_tx 65%
pactl set-sink-volume dw_b_tx 65%

cat >"$WORK_DIR/dw_a.conf" <<EOF
ADEVICE pulse
ARATE 44100
ACHANNELS 1
AGWPORT 0
KISSPORT 0
KISSPORT $KISS_A
CHANNEL 0
MYCALL K5TST-1
MODEM 1200
EOF

cat >"$WORK_DIR/dw_b.conf" <<EOF
ADEVICE pulse
ARATE 44100
ACHANNELS 1
AGWPORT 0
KISSPORT 0
KISSPORT $KISS_B
CHANNEL 0
MYCALL K5TST-2
MODEM 1200
EOF

echo "[bench] starting Dire Wolf A (KISS :$KISS_A) and Dire Wolf B (KISS :$KISS_B)..."
PULSE_SINK=dw_a_tx PULSE_SOURCE=dw_b_tx.monitor \
  direwolf -t 0 -c "$WORK_DIR/dw_a.conf" >"$LOG_DIR/dw_a.log" 2>&1 &
DW_A_PID=$!

PULSE_SINK=dw_b_tx PULSE_SOURCE=dw_a_tx.monitor \
  direwolf -t 0 -c "$WORK_DIR/dw_b.conf" >"$LOG_DIR/dw_b.log" 2>&1 &
DW_B_PID=$!

wait_for_port "$KISS_A"
wait_for_port "$KISS_B"

mkdir -p "$WORK_DIR/state-a" "$WORK_DIR/state-b"
"$BIN" settings set station.callsign K5TST-1 --state "$WORK_DIR/state-a" >/dev/null
"$BIN" settings set telnet.listen "" --state "$WORK_DIR/state-a" >/dev/null
"$BIN" settings set fbb.listen "" --state "$WORK_DIR/state-a" >/dev/null

"$BIN" settings set station.callsign K5TST-2 --state "$WORK_DIR/state-b" >/dev/null
"$BIN" settings set telnet.listen "" --state "$WORK_DIR/state-b" >/dev/null
"$BIN" settings set fbb.listen "" --state "$WORK_DIR/state-b" >/dev/null

"$BIN" article save \
  --title "Bench Bulletin" \
  --author K5TST-1 \
  --body "Bench test bulletin body sent over 1200 baud AFSK." \
  --state "$WORK_DIR/state-a" >/dev/null

echo "[bench] starting Crossbeam A (K5TST-1) and Crossbeam B (K5TST-2)..."
"$BIN" serve \
  --state "$WORK_DIR/state-a" \
  --listen "127.0.0.1:$HTTP_A" \
  --kiss "127.0.0.1:$KISS_A" \
  --fbb "127.0.0.1:$FBB_A" \
  --fbb-peers "K5TST-2@127.0.0.1:$FBB_B" \
  >"$LOG_DIR/cb_a.log" 2>&1 &
CB_A_PID=$!

"$BIN" serve \
  --state "$WORK_DIR/state-b" \
  --listen "127.0.0.1:$HTTP_B" \
  --kiss "127.0.0.1:$KISS_B" \
  --fbb "127.0.0.1:$FBB_B" \
  --fbb-peers "K5TST-1@127.0.0.1:$FBB_A" \
  >"$LOG_DIR/cb_b.log" 2>&1 &
CB_B_PID=$!

for _ in $(seq 1 50); do
  if [ -S "$WORK_DIR/state-a/terminal.sock" ] && [ -S "$WORK_DIR/state-b/terminal.sock" ]; then
    break
  fi
  sleep 0.1
done
test -S "$WORK_DIR/state-a/terminal.sock"
test -S "$WORK_DIR/state-b/terminal.sock"
sleep 1

echo "[bench] Scenario 1-3: K5TST-2 connects to K5TST-1 over KISS + Dire Wolf 1200-baud AFSK..."
(
  sleep 2
  printf "LIST\r"
  sleep 2.5
  printf "READ 1\r"
  sleep 3
  printf "SP K5TST-1 Hello from B over 1200 baud AFSK\r"
  sleep 2.5
  printf "LM\r"
  sleep 2.5
  printf "RM 1\r"
  sleep 2.5
  printf "HEARD\r"
  sleep 2.5
  printf "BYE\r"
  sleep 2
) | timeout 45 "$BIN" connect K5TST-1 --state "$WORK_DIR/state-b" | tr '\r' '\n' | tee "$LOG_DIR/session.log"

grep -q '\[CROSSBEAM-' "$LOG_DIR/session.log"
grep -q 'Crossbeam K5TST-1' "$LOG_DIR/session.log"
grep -q 'Bench Bulletin' "$LOG_DIR/session.log"
grep -q 'Bench test bulletin body sent over 1200 baud AFSK.' "$LOG_DIR/session.log"
grep -q 'Message stored.' "$LOG_DIR/session.log"
grep -q 'Hello from B over 1200 baud AFSK' "$LOG_DIR/session.log"
grep -q 'From: K5TST-2' "$LOG_DIR/session.log"
grep -q 'K5TST-2' "$LOG_DIR/session.log"
grep -q '^Bye$' "$LOG_DIR/session.log"

echo "[bench] verifying Dire Wolf decoded real AFSK AX.25 frames on both modems..."
grep -q 'K5TST-2>K5TST-1:(SABM' "$LOG_DIR/dw_a.log"
grep -q 'K5TST-1>K5TST-2:(UA' "$LOG_DIR/dw_b.log"

echo "[bench] Scenario 4: K5TST-1 forwards bulletin to K5TST-2 over FBB TCP..."
FWD_OUT="$("$BIN" bulletin send K5TST-2 --state "$WORK_DIR/state-a")"
echo "  bulletin send: $FWD_OUT"
echo "$FWD_OUT" | grep -q 'sent 1 received 0'

LIST_B="$("$BIN" article list --state "$WORK_DIR/state-b")"
echo "  K5TST-2 articles: $LIST_B"
echo "$LIST_B" | grep -q 'Bench Bulletin'

echo "[bench] PASS: all scenarios succeeded."
