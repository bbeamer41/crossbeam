# KISS radio

Read [graywolf.md](graywolf.md) first if the modem is not on yet. This page is the rest of the radio port: the bytes on the wire, the timing, the FCC check, and what Crossbeam leaves alone.

Crossbeam dials a KISS TNC and carries AX.25 connected mode. It does not modulate audio. The modem does that.

The framing is the KISS protocol published by K3MC and KA9Q. A frame starts and ends with FEND, and FEND or FESC inside the frame is escaped. The first byte after FEND is the port and the command. Port 0 is the only port this station uses. A data frame is an AX.25 frame without its frame check sequence. The TNC adds that check sequence.

The radio is off until `kiss.tnc` is set. A fresh install sets it to `127.0.0.1:8001`. Clear the box to turn it off.

## Graywolf

A first setup, ending when Crossbeam is dialing the modem, is `docs/graywolf.md`.

Graywolf is the supported modem. Use modem mode, so Graywolf supplies the radio and Crossbeam is the TCP client. The TCP KISS port is 8001. On the same machine the address is `127.0.0.1:8001`. The channel is 1200 baud AFSK. Graywolf's AGW port is `0.0.0.0:8000`. Crossbeam does not dial that port.

Turn on connected mode (`allow_connected_mode`). It is off by default, and Graywolf then drops connected frames. Leave `gate_tx_to_is` off. Leave the digipeater off on that channel. Leave the iGate off. Do not enable transmit for the digipeater, the beacon, or the iGate on this interface. Do not use TNC mode. That mode expects an external TNC to dial Graywolf.

The package installs Graywolf and enables its service. Start it with `systemctl start graywolf` when this port should be used. Crossbeam does not start Graywolf and does not call its web API. The web UI is port 8080. AGWPE on `0.0.0.0:8000` is for other programs. Crossbeam uses the KISS port.

9600 baud is not a supported radio mode. A serial rate of 9600 in the Graywolf handbook is the cable rate to a hardware TNC, not the on-air mode. This port is TCP only. A later serial TNC can use the same framing.

## Parameters

Each time the TCP connection comes up, including after it drops and is dialed again, Crossbeam sends the published half-duplex set:

| Command | Value | Meaning |
| --- | --- | --- |
| TX delay | 50 | 500 ms, in 10 ms units |
| Persistence | 63 | 63 of 256 |
| Slot time | 10 | 100 ms, in 10 ms units |
| TX tail | 0 | no extra key-up |
| Full duplex | 0 | half duplex |

There is no setting for these values and no baud setting. SetHardware is not sent, and the TNC is not asked to leave KISS. A software modem may ignore the timing bytes. They are still sent so a hardware TNC on the same stream gets the 1200 baud set.

## What is ignored

Frames on a KISS port other than 0 are ignored. Commands other than data are ignored. Digipeater paths are ignored. Unnumbered information is ignored, so APRS and node broadcasts stay with Graywolf and do not take a session here. A frame that is not addressed to this station is ignored. A frame sent by this station is ignored. A callsign listed in `link.peers` stays on AX/UDP and is not answered on the radio.

One session is open to a given callsign at a time.

## License

A connected frame is sent only when the FCC lists both stations as active amateur licenses. The SSID is not a separate license: `N0CALL-1` is checked as `N0CALL`. The record has to be amateur service (HA or HV), status Active, and not past its expiration date. A canceled, expired, or terminated license stays off the air. A callsign the FCC does not list stays off the air, including a tactical call and a call from outside the FCC database.

The check runs when the TNC connection comes up, for this station. It runs again when a radio session is approved, for the other station. An open session is not checked again until it ends. The next session is checked again. A callsign that was not approved is not asked again for one minute, so a retry does not hammer the FCC.

The license-view query is used when the FCC returns a license document. When that query does not return one, Crossbeam reads the FCC amateur publication (`l_amat.zip`) and any daily file newer than that publication. The first read is large and can take a minute. The radio stays quiet when neither source can be read, including when this machine has no route to the FCC. The rest of the node keeps working. AX/UDP, telnet, FBB TCP, NET/ROM, and MeshCore do not use this check.

KISS timing bytes are still sent, so a hardware TNC still gets its parameters. No UA, DM, or other connected frame is sent for a station that has not been approved. The log names the callsign. It does not include the licensee name, the address, or the FRN.

## Connecting

`crossbeam connect CALL` tries these paths in order:

1. A callsign in `link.peers` is dialed on AX/UDP. A failure stays a failure.
2. Otherwise a callsign in `telnet.peers` is dialed over telnet. A failure stays a failure. See `docs/peers.md`.
3. Otherwise a NET/ROM route is used when one exists. A failure stays a failure. See `docs/netrom.md`.
4. Otherwise, when `kiss.tnc` is set, the callsign is dialed on the radio when the FCC lists it as an active amateur license. It does not have to be in `link.peers`.
5. Otherwise the command reports that the callsign is not listed.

`crossbeam bulletin send` uses a listed AX/UDP station, or else an `fbb.peers` station. It does not use telnet, the radio, or a NET/ROM circuit. NET/ROM broadcasts stay on AX/UDP.

When the TNC is down, or a write to it fails, Crossbeam closes that TCP connection and dials again. An AX.25 session retries its own frames across that gap.

## Settings

```bash
crossbeam settings set station.callsign N0CALL --state /var/lib/crossbeam
crossbeam settings set kiss.tnc 127.0.0.1:8001 --state /var/lib/crossbeam
```

`station.callsign` is the address on the radio. Restart `crossbeam serve` after changing `kiss.tnc`. `--kiss HOST:PORT` uses another address for one start and does not change the saved setting. Validation is described in `docs/settings.md`.

## Radio control

Hamlib chooses the radio and sets the frequency and mode. Crossbeam starts `rigctld` for the saved radio. It is not a second service to edit. CAT PTT stays off, so Graywolf still keys the transmitter. A radio that is already on the packet frequency still only needs `kiss.tnc`.

Leave `radio.model` empty to leave the radio alone. Choose the model, the USB port under `/dev/serial/by-id`, the frequency in MHz, and the mode, then save. FM is the packet choice. An unplugged radio is reported on the settings page and does not stop the node.

The package depends on `libhamlib-utils`. The service user is in the `dialout` group, which applies the next time the service starts. The service can open USB serial ports (`ttyUSB` and `ttyACM`). Disks and other hardware stay closed.
