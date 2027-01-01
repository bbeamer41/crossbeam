# Troubleshooting

Start by checking the service and its log on the Crossbeam computer:

```bash
systemctl status crossbeam --no-pager
sudo journalctl -u crossbeam -b -n 100 --no-pager
```

The package installs Crossbeam but does not start it. `sudo systemctl enable --now crossbeam` starts it now and after every reboot. If you share a log with someone to ask for help, remove any `setup code` line first.

## Can't reach the panel

1. Check that `systemctl status crossbeam` says `active (running)`. If not, read the log with the command above.
2. Find the address the running panel uses:

```bash
sudo crossbeam status --socket /run/crossbeam/crossbeam.sock
sudo ss -lntup
```

3. On the Crossbeam computer, open `https://127.0.0.1:8443`. From another computer, run `hostname -I` on the Crossbeam computer and open `https://` with one of those addresses and `:8443`.
4. If the panel works on the Crossbeam computer but not from another computer, check the firewall as described in [ports.md](ports.md). Also check **Panel address** under **Advanced** on the Settings page: if it is set to `127.0.0.1:8443`, only this computer can open it. If it names one network address, use that address.

| What you see | What to do |
| --- | --- |
| `listen tcp 0.0.0.0:8443: bind: address already in use` in the log | Another program uses the port. Crossbeam exits and the service tries again every 2 seconds. Use `sudo ss -lntup` to see which program, then stop that program or move Crossbeam to another port as shown below. |
| `Client sent an HTTP request to an HTTPS server.` | The address starts with `http://`. Change it to `https://`. |
| `host is not allowed` | You opened the panel by a computer name, such as `raspberrypi.local`, or through an address it does not accept. Use the numeric IP address and port printed by `crossbeam status --socket`. |
| A certificate warning | This is expected with Crossbeam's self-signed certificate. Compare its SHA-256 fingerprint with the one from `crossbeam status --socket`. If the computer's address changed, restart Crossbeam and compare again. |
| `admin.listen refuses public address` or `cannot resolve` in the log | The saved Panel address is not an address Crossbeam will use, or its name could not be looked up. Set `admin.listen` to a local IP address, or clear it to return to the default, and restart. |
| `crossbeam: telnet ... That port stays closed and the panel stays open.` | Another program uses the telnet or FBB port. Change or clear **Telnet address** or **Forwarding address** under **Advanced** on the Settings page, or stop the other program, then restart Crossbeam. |

To move the panel to port 8444:

```bash
sudo systemctl stop crossbeam
sudo -u crossbeam crossbeam settings set admin.listen 0.0.0.0:8444 --state /var/lib/crossbeam
sudo systemctl start crossbeam
```

Then open the panel on port 8444 and allow that port in the firewall if other computers need it.

`sudo -u crossbeam crossbeam status --state /var/lib/crossbeam` reads the saved settings from disk. It prints `url: (running process)` and exits with status 0 even when Crossbeam is stopped, as long as the state directory and database can be read. It does not print the setup code. To check whether the service is running, use `systemctl status crossbeam` or `crossbeam status --socket /run/crossbeam/crossbeam.sock`. With no service on that socket, the second command prints `crossbeam: socket is not running` and exits with status 1.

## Setup code

The setup code is needed only until the first sysop password is saved. A browser on the Crossbeam computer that opens `https://127.0.0.1:8443` does not need it. Any connection that does not come from a loopback address needs it, including a browser on the same computer that uses that computer's network address.

- **Find the code.** Run `sudo crossbeam status --socket /run/crossbeam/crossbeam.sock`, or look for the latest line starting with `setup code` in `sudo journalctl -u crossbeam -b`.
- **`That setup code is not right.`** Every start of Crossbeam without a saved password creates a new code. The journal can contain older codes, so use the current one from the status command. Upper and lower case do not matter, and the dash and spaces are ignored.
- **`Too many attempts. Wait a minute and try again.`** After eight wrong codes from one address, Crossbeam refuses further attempts from that address, including the correct code, for one minute. Wait and try again.
- **No setup code appears.** If a password is already saved, the code is no longer shown and `/setup` sends you to **Sign in**. `crossbeam status --state` never shows the code; use `--socket`.
- **You forgot the password.** The setup code does not reset a password. Set a new one on the Crossbeam computer. The command asks for it twice:

```bash
sudo -u crossbeam crossbeam sysop password --state /var/lib/crossbeam
```

Open the panel directly rather than through a proxy. Crossbeam decides whether a connection is local from the address of that connection and ignores proxy headers, so a proxy on the same computer would make remote visitors look local.

## No radio or serial device

The radio wizard says `No packet radio was found. Plug in a USB radio, a USB sound interface, or a KISS TNC, then choose Detect. The onboard sound device is not a packet radio.` when it finds nothing. It may also say `No sound device was found. Plug in the interface and choose Detect.`

1. Turn on the radio or interface and use a USB cable that carries data. Plug it directly into the computer if you are using a hub.
2. List what Crossbeam sees:

```bash
sudo -u crossbeam crossbeam devices
ls -l /dev/serial/by-id/
arecord -l
aplay -l
```

If no serial ports are present, `crossbeam devices` prints `No USB serial ports are plugged in.` `arecord` and `aplay` list sound cards; they come with the `alsa-utils` package, which you can install if they are missing.

3. To see whether Linux noticed the device, unplug it, plug it back in, and run `sudo dmesg | tail -n 30`.
4. Return to the radio wizard and press **Detect** again.

The same serial ports are listed under **USB devices** on the Settings page. Use the `/dev/serial/by-id` name for radio control, because it stays the same when ports are numbered differently after a reboot.

**Detect** on the Settings page and `crossbeam devices --detect` report `busy` for a port another program has open, and `no answer` when the device does not reply. Stop the other program, or check that the radio is on. If the page says `Detect just ran. Wait a few seconds and try again.`, wait and retry.

If Settings reports `the radio did not open` or `radio unplugged`, check the USB port chosen under **Radio dial**, which is under **Advanced** on the Settings page. You can set the radio to Off under Radio dial and tune the radio by hand. If it says `rigctld is not installed`, install the dependency with `sudo apt install libhamlib-utils`.

## Graywolf connection

Radio appears in the panel menu only after you save a callsign and write a bulletin. If you open the wizard earlier, it says `Save your callsign first.` or `Write one bulletin first.` Normally the wizard starts Graywolf itself.

Check Graywolf:

```bash
systemctl status graywolf --no-pager
sudo journalctl -u graywolf -b -n 100 --no-pager
sudo ss -lntup
```

- **`Graywolf did not start.`** The wizard could not start the service. Start it yourself with `sudo systemctl start graywolf`, then confirm the wizard step again. If it still fails, read Graywolf's log.
- **`Graywolf GET /api/auth/setup: ... Confirm this step again when Graywolf answers.`** The wizard could not reach Graywolf's web interface at `http://127.0.0.1:8080`. Check that Graywolf is running and listening on 8080.
- **The password step fails with `Graywolf POST /api/auth/login returned ...`.** If Graywolf already has a password, enter that existing password. Crossbeam does not save the Graywolf password, so the wizard asks for it again after a restart.
- **You need to use a different sound device.** Open `/radio` on the panel, for example `https://127.0.0.1:8443/radio`, press **Detect**, and choose the new sound device. The wizard reuses the Graywolf rows it named before and updates them. If Graywolf still has duplicate rows left by an older version of the wizard, those duplicates are not deleted automatically. See [radio.md](radio.md) and [graywolf.md](graywolf.md).
- **Settings says `The modem address is saved. Nothing is listening there yet.`** Graywolf is stopped or has no KISS interface. Graywolf should listen on `127.0.0.1:8001`, and **Modem address** (`kiss.tnc`) in Crossbeam should be the same address. Crossbeam tries a modem connection again every 2 seconds without writing each failed attempt to its log.
- **The modem is connected, but the other station does not answer.** Check that both radios are on the same packet frequency in FM. In Graywolf, use a 1200 baud AFSK channel, set PTT, and use a KISS TCP server in modem mode. Turn on `allow_connected_mode`; it is off by default, and Graywolf then drops connected frames. `txbackend: no backend registered for channel` means the KISS interface is in the wrong mode or has no channel behind it. See [graywolf.md](graywolf.md).

The Connect page says `The radio is not on yet. Open the radio wizard.` when Crossbeam cannot use the radio, and `The station did not answer.` when the other station does not reply. Prompt in the panel still works without a radio.

To check that Crossbeam can exchange packets through Dire Wolf without using a radio, see the developer bench test in [bench-test.md](bench-test.md). It uses two Dire Wolf modems and software audio, so it does not test the Graywolf wizard, a sound card, or radio transmission.

## Permissions

- **`permission denied` from `crossbeam status --socket` or `crossbeam connect`.** The directory `/run/crossbeam` and its sockets are open only to the `crossbeam` user and group. Put `sudo` before the command, or add your account to the group:

```bash
sudo usermod -aG crossbeam "$USER"
```

  Then log out completely and log back in. Check with `id`. After purging and reinstalling the package, add each user to the group again.
- **`state directory does not exist` or `permission denied` with `--state`.** `/var/lib/crossbeam` is private to the `crossbeam` user. Run commands against it as that user, for example `sudo -u crossbeam crossbeam settings --state /var/lib/crossbeam`. Without `--state` or `--socket`, commands look for a directory named `crossbeam-state` in the current directory, so always include one of the two options with the packaged service.
- **Restored files are owned by root.** If you copied a backup back with `sudo` and the service cannot read it, stop the service and fix the owner before starting it. See [install.md](install.md#backup-and-restore).
- **A serial port reports `permission denied`.** Check `ls -l /dev/ttyUSB* /dev/ttyACM*`. The Crossbeam service runs as `crossbeam` and is added to `dialout` when installed. Graywolf runs as `graywolf`, in the `audio`, `dialout`, `plugdev`, and `gpio` groups. If the `crossbeam` user is missing from `dialout`, run `sudo usermod -aG dialout crossbeam` and `sudo systemctl restart crossbeam`. The packaged Crossbeam service can open only `ttyUSB` and `ttyACM` devices.

## Restart needed

Saving shows **Settings saved.** Some settings are marked as needing a restart. If a saved change is waiting, the panel shows **Restart needed.** and names the settings until Crossbeam restarts. Saving settings stores them, but some changes start only after:

```bash
sudo systemctl restart crossbeam
```

Restart after saving the first callsign and after changing the callsign. Also restart after changing the panel address, `admin.public`, the modem address set by hand, telnet, FBB, the AX/UDP link, any of their peer lists, or the MeshCore device. Until then, the panel stays on its old address and the station keeps using the ports and peers it started with.

If the startup log says `telnet and forwarding wait until the callsign is saved`, save your callsign and restart Crossbeam. If a telnet connection to port 8010 is refused, check that you restarted and that `telnet.listen` is not empty.

The radio wizard applies the modem address it sets without a restart. Changes to **Radio dial** are applied when you save them. An upgrade with apt does not restart Crossbeam, so restart it yourself after upgrading.
