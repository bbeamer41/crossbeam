# KISS radio

After the callsign is saved and one bulletin is on the board, the panel offers the radio wizard. Open Radio. Each step says what will change. Nothing is written until you confirm that step. Cancel and back write nothing. If you go back, choose another path, or choose Detect again and confirm a Graywolf step a second time, that step is not sent to Graywolf again, so the sound devices and the channel are not added twice. On the password step, leave both boxes empty to keep the password already set. After Crossbeam restarts, the wizard reads the sound devices, the channel, PTT, and the KISS listen Graywolf already has, and it does not add them again. If you choose a different sound device on that later run, the wizard points the sound devices it already added at the new one, and PTT follows, instead of adding a second copy. The password is not saved in Crossbeam, so that step asks again. The full settings page stays available. A station with no radio can stop after the first hour.

The wizard tells three kinds of hardware apart and says which one it found. You can choose a different path.

- A USB radio with built-in sound and CAT, such as an IC-705 or an IC-7300. One cable presents a sound device and a USB serial port.
- An external sound interface, such as a Digirig, a SignaLink, or a USB sound card. The radio is already on the packet frequency. The wizard does not change the dial. If a CAT port is also present, the frequency is an optional confirmed step.
- A hardware KISS TNC, such as a Mobilinkd, once the operating system presents it as TCP KISS or as a serial KISS device. Bluetooth pairing stays an operating-system step. The wizard does not start a Graywolf channel for this path. PTT stays inside the TNC.

When more than one kind is plugged in, the wizard does not pick for you. The onboard sound device is not a packet radio.

On a sound path, the confirmed steps set Graywolf's password, a 1200 baud AFSK channel (mark 1200 Hz, space 2200 Hz), the sound device, a PTT method Graywolf already supports, and KISS on `127.0.0.1:8001` with connected mode on. The digipeater, the iGate, and `gate_tx_to_is` stay off. You do not open port 8080. Graywolf stays stopped until you confirm the step that starts it. Crossbeam then dials that address. It does not open port 8001 itself. The panel says whether anything is listening.

You type the local packet frequency. There is no default. Leave the frequency empty to leave the dial alone. Hamlib may set the detected model, the `/dev/serial/by-id` port, that frequency, and FM, and only after you confirm that step. Hamlib does not modulate and does not key. CAT PTT stays off. Graywolf sends the audio and keys the transmitter on the sound paths. Graywolf and hamlib are not pointed at the same serial device.

The wizard talks to Graywolf over its HTTP interface. If a step has no supported request, the wizard stops on that step and names the missing request. It does not edit Graywolf's database by hand. The same setup by hand is [graywolf.md](graywolf.md).

## Checklist when a radio is plugged in

Use this list on the day the hardware is present. Publishing the package does not wait for it.

1. Confirm the device the wizard detected. If it found more than one kind, choose the path yourself.
2. Complete the wizard. Confirm each step only after you have read what it will change.
3. See that KISS is connected. The panel says whether anything is listening on the modem address.
4. Key once on your local packet frequency. Type that frequency yourself. Leave the APRS frequency alone. 144.390 MHz is the APRS frequency. Do not put this packet channel there. 1200 baud AFSK on FM is the only sound-modem mode. 9600 baud is not used.

This page is also the rest of the radio port: the bytes on the wire, the timing, the advisory FCC lookup, and what Crossbeam leaves alone.

Crossbeam dials a KISS TNC and carries AX.25 connected mode. It does not modulate audio. The modem does that.

The framing is the KISS protocol published by K3MC and KA9Q. A frame starts and ends with FEND, and FEND or FESC inside the frame is escaped. The first byte after FEND is the port and the command. Port 0 is the only port this station uses. A data frame is an AX.25 frame without its frame check sequence. The TNC adds that check sequence.

The radio is off until `kiss.tnc` is set. A fresh install sets it to `127.0.0.1:8001`. Clear the box to turn it off.

## Graywolf

A first setup, ending when Crossbeam is dialing the modem, is `docs/graywolf.md`.

Graywolf is the supported modem. Use modem mode, so Graywolf supplies the radio and Crossbeam is the TCP client. The TCP KISS port is 8001. On the same machine the address is `127.0.0.1:8001`. The channel is 1200 baud AFSK. Graywolf's AGW port is `0.0.0.0:8000`. Crossbeam does not dial that port.

Turn on connected mode (`allow_connected_mode`). It is off by default, and Graywolf then drops connected frames. Leave `gate_tx_to_is` off. Leave the digipeater off on that channel. Leave the iGate off. Do not enable transmit for the digipeater, the beacon, or the iGate on this interface. Do not use TNC mode. That mode expects an external TNC to dial Graywolf.

The package installs Graywolf and enables its service. The service stays stopped until you confirm the wizard step that starts it, or until you start it yourself with `systemctl start graywolf`. That confirmed step sets the password, the channel, the audio devices, PTT, and the KISS listen through Graywolf's HTTP interface. You do not have to open port 8080. The password is not stored in Crossbeam's settings. AGWPE on `0.0.0.0:8000` is for other programs. Crossbeam uses the KISS port.

9600 baud is not a supported radio mode. A serial rate of 9600 in the Graywolf handbook is the cable rate to a hardware TNC, not the on-air mode. A hardware TNC can be `host:port` or a serial device under `/dev/ttyUSB`, `/dev/ttyACM`, `/dev/rfcomm`, or `/dev/serial/by-id`. When TCP KISS can reach the TNC, the serial port is not used.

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

The FCC lookup is advisory. It never keeps the radio off the air. The control operator is still responsible for what this station sends.

Crossbeam looks up this station when the TNC connection comes up, and the other station when a radio session starts, in the background. The SSID is not a separate license: `N0CALL-1` is looked up as `N0CALL`. A record counts as active when it is amateur service (HA or HV), status Active, and not past its expiration date. When the FCC does not list a callsign as active, including a tactical call such as `EOC`, the log says so and the session goes on. When the FCC cannot be read, the log says the call was not checked and the session goes on. A completed answer is reused for an hour. A failed lookup is tried again after ten minutes.

Two things still use the answer. The AI assistant is open by default to a radio caller whose license the lookup confirmed (see `docs/ai.md`). A bulletin forward that arrives over the radio is accepted only from a station whose license the lookup confirmed. Reading and connecting are not affected.

Crossbeam reads the FCC amateur publication (`l_amat.zip`) and any daily file newer than that publication. The first read is large and can take a minute. A daily file with no license changes has no `HD.dat` and counts as no changes. The retired license-view query is no longer used. AX/UDP, telnet, FBB TCP, NET/ROM, and MeshCore do not use this lookup.

KISS timing bytes are sent first, so a hardware TNC still gets its parameters. The log names the callsign. It does not include the licensee name, the address, or the FRN.

## Connecting

`crossbeam connect CALL` tries these paths in order:

1. A callsign in `link.peers` is dialed on AX/UDP. A failure stays a failure.
2. Otherwise a callsign in `telnet.peers` is dialed over telnet. A failure stays a failure. See `docs/peers.md`.
3. Otherwise a NET/ROM route is used when one exists. A failure stays a failure. See `docs/netrom.md`.
4. Otherwise, when `kiss.tnc` is set, the callsign is dialed on the radio. It does not have to be in `link.peers`. The FCC lookup for it is advisory and is logged.
5. Otherwise the command reports that the callsign is not listed.

The panel Connect page calls one station this radio can hear. It always uses the radio, even when that callsign is also in `link.peers`, `telnet.peers`, or a NET/ROM route. `crossbeam connect` is still the command that tries the other paths first, and that command does not take a digipeater.

Leave Via empty for a direct call. The frame then has no digipeater. One digipeater callsign is optional. An empty or invalid destination or Via is refused before any dial. This station does not digipeat, and Graywolf's digipeater and iGate stay off. Recent calls store the destination callsign only, not the path. The page still says the call keys the radio.

Heard, next to Connect, lists callsigns the radio path has decoded. Choosing one fills the callsign box and does not dial. While a session is up, Bulletins and Connect show the callsign, `radio`, and the time it started. Opening another page does not disconnect it. A second radio call is refused while one is already up.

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

Leave `radio.model` empty to leave the radio alone. The settings page shows that choice as Off. Choose the model, the USB port under `/dev/serial/by-id`, the frequency in MHz, and the mode, then save. FM is the packet choice. An empty mode is stored as FM. The other accepted modes are USB, LSB, and AM. Anything else is refused with `radio.mode must be FM, USB, LSB, or AM`.

A model without a USB port is refused with `radio.device is required when radio.model is set`. A model without a frequency is refused with `radio.frequency is required when radio.model is set`. The saved settings stay as they were. The page lists only USB serial ports that have a `/dev/serial/by-id` name, plus a port you already saved. A computer with no such port offers None until you set the port with `crossbeam settings set radio.device`.

Hamlib is asked for that frequency in hertz and that mode. A frequency the radio rejects is reported as `the radio rejected the frequency`, on the settings page and in the log, and the node keeps running. An unplugged radio, or a port that does not open, is reported as `the radio did not open` or `radio unplugged`. That report does not stop the node. Saving these four settings does not rebind the modem. `kiss.tnc` still waits for the next start of `crossbeam serve`.

The package depends on `libhamlib-utils`. The service user is in the `dialout` group, which applies the next time the service starts. The service can open USB serial ports (`ttyUSB` and `ttyACM`). Disks and other hardware stay closed.

## Finding the port

The USB devices section of the settings page, and `crossbeam devices`, list every USB serial port on this computer. Each line has the stable name, the maker and product the device reports, the kernel name such as `ttyUSB0`, the driver (`cp210x`, `ftdi_sio`, `ch341`, `cdc_acm`, and so on), the USB ID, and the setting that already uses the port. Listing reads `/dev` and `/sys` only. It does not open a port.

A line can also say "maybe" and a guess, such as `maybe Icom IC-7300` or `maybe nRF52840 board, such as a RAK4631`. The guess comes from the USB ID and the names. Many radios and MeshCore boards use the same USB chip, so a guess can be wrong. A CP210x chip is on Heltec boards, on Icom radios, and on the Digirig, for example. The USB port and Companion port lists show the same names.

```bash
sudo -u crossbeam crossbeam devices
```

Detect, on the settings page or `crossbeam devices --detect`, asks each port what it is. On the settings page, each free port also has a Detect this port button, which asks only that port, like `--port`. It skips a port that `radio.device` or `mesh.device` names, and a port another program has open. When the service is running, it does the asking, so it uses the service's serial permission. Otherwise the command asks with the permission of the user who runs it.

- A port that looks like a MeshCore board, or that has no guess, gets the MeshCore companion app-start and device-query commands. A companion answers with its node name, board, and firmware. Those commands do not transmit. The BLE PIN in the answer is not kept or shown.
- A port that looks like a radio or a CAT or PTT cable gets no MeshCore bytes. When the guess names the model, or `radio.model` is saved, Detect runs `rigctl f` with that model, which reads the dial frequency. It holds RTS and DTR off and sets PTT to none. `--model N` tries a Hamlib model number on the other ports too.
- A port that does not answer is `no answer`. A port held by another program is `busy`.

```bash
sudo -u crossbeam crossbeam devices --detect
sudo -u crossbeam crossbeam devices --detect --port /dev/ttyUSB0 --model 3073
```

One Detect runs at a time, with a few seconds between runs, and a run stops after 20 seconds. Opening a USB serial port can raise RTS and DTR for an instant before Crossbeam drops them. Hamlib can also send its own setup commands when it opens a radio. If a PTT interface is wired to RTS or DTR, unplug its PTT lead, or use `--port` to leave that port alone. Detect cannot see a port that a program run by another user has open, unless the service runs as root.
