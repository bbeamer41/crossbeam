# From install to first connect

Follow these steps yourself to set up a home station or a club station. Steps 1 through 6 need only the computer and your amateur callsign. Steps 7 and 8 add a radio. If something goes wrong, see [troubleshooting.md](troubleshooting.md).

You need Debian, Ubuntu, or 64-bit Raspberry Pi OS on a 64-bit PC or 64-bit Raspberry Pi, an account that can use `sudo`, and an internet connection for the install. The package does not support 32-bit systems. Check with `dpkg --print-architecture`: the answer should be `amd64` or `arm64`.

## 1. Install Crossbeam

Run these commands on the computer that will be the station:

```bash
sudo install -d -m 0755 /etc/apt/keyrings
wget -O /tmp/crossbeam.asc https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam-archive-key.asc
wget -O /tmp/crossbeam.list https://raw.githubusercontent.com/bbeamer41/crossbeam/main/apt/crossbeam.list
gpg --show-keys /tmp/crossbeam.asc
```

Check that the fingerprint is `E6B7A9B54B63A15E37C0979FC4B7FFE1AB0D6034`. If it matches, continue:

```bash
sudo install -m 0644 /tmp/crossbeam.asc /etc/apt/keyrings/crossbeam.asc
sudo install -m 0644 /tmp/crossbeam.list /etc/apt/sources.list.d/crossbeam.list
sudo apt update
sudo apt install crossbeam
```

This installs Crossbeam and Graywolf, the modem program. Neither one starts yet. More install details are in [install.md](install.md).

## 2. Start Crossbeam

```bash
sudo systemctl enable --now crossbeam
sudo journalctl -u crossbeam -b -n 30 --no-pager
```

The first command starts Crossbeam and makes it start again after a reboot. The log shows the panel address, the certificate fingerprint, and a one-time setup code.

## 3. Open the panel and set the password

**If the browser is on the Crossbeam computer**, open [https://127.0.0.1:8443](https://127.0.0.1:8443). This page goes straight to **Set the sysop password**.

**If the Crossbeam computer has no screen or desktop**, find its address on that computer:

```bash
hostname -I
```

From another computer on the same trusted network or VPN, open `https://` followed by that address and `:8443`, for example `https://192.168.1.20:8443`. Use the IP address rather than a computer name. This page says **Enter the setup code**. Get the code by running this on the Crossbeam computer:

```bash
sudo crossbeam status --socket /run/crossbeam/crossbeam.sock
```

The `setup code:` line has ten letters and digits with a dash in the middle. You can also look for the line that starts with `setup code` in `sudo journalctl -u crossbeam -b`. Type the code and press **Continue**. The code ignores upper and lower case, spaces, and the dash. Keep it private.

The same applies if you use the computer's network address in a browser on that computer: it asks for the code, because only a connection to the loopback address (`127.0.0.1`, `localhost`, or `::1`) skips it.

The panel uses its own self-signed certificate, so the browser shows a warning. Compare the certificate's SHA-256 fingerprint in the browser with the `certificate sha256` value from Crossbeam. If they match, continue in the browser.

On **Set the sysop password**, type a password in both boxes and press **Save password**. Use at least 8 characters and at most 72 bytes. There is no default password. Saving the password signs you in and opens **Bulletins**. The setup code then stops working. Later visits ask for the password.

## 4. Save your callsign and restart

The panel's **Bulletins** page lists the setup steps under **Start here**.

Open **Settings**. Type the callsign on your license in **Callsign**, such as `N0CALL`. Crossbeam saves the callsign in uppercase. `N0CALL` is only a placeholder. Settings first shows **Callsign**, **Station name**, and **Modem address**; the other settings are under **Advanced**. Leave the other settings as they are and press **Save settings**. The page says **Settings saved.**

Before the restart, you can limit telnet and bulletin forwarding to this computer by opening **Advanced** on Settings and changing **Telnet address** to `127.0.0.1:8010` and **Forwarding address** to `127.0.0.1:8011`, or clear both boxes to turn them off. If you changed either one, press **Save settings** again. Settings under **Advanced** keep their values when you save, even if that section is closed. By default both open on every network interface, and neither asks for a password. See [ports.md](ports.md) before leaving them open.

If a saved change needs a restart, the panel shows **Restart needed.**, names the settings, and says how to restart. The notice stays until Crossbeam restarts. Restart the service:

```bash
sudo systemctl restart crossbeam
```

Reload the panel after the restart.

## 5. Write a bulletin

Open **Compose**. Type a **Title** and a **Body**, leave the other boxes empty, and press **Save**. The bulletin opens, and it is listed under **Bulletins**.

## 6. Connect to your own station without a radio

On the Crossbeam computer, open **Prompt** in the panel, type `LIST`, and press **Send**. Prompt shows the station's answer and does not use the radio.

To try a real connection from the same computer, install a telnet client and connect to the telnet port, unless you turned telnet off:

```bash
sudo apt install telnet
telnet 127.0.0.1 8010
```

Type each command and press Enter, one at a time:

```text
LIST
READ 1
BYE
```

`LIST` shows your bulletins, `READ 1` reads the bulletin numbered 1 (use the number `LIST` shows), and `BYE` ends the session. If you have no telnet client and do not want one, Prompt is enough to check the board.

You can stop here if you do not have a radio. The board stays saved on this computer. To test packet connections between two stations without a radio, a developer can run the separate test in [bench-test.md](bench-test.md).

## 7. Set up the radio

Turn on your radio and set it to your local packet frequency in FM. Use a frequency you are allowed to transmit on. Do not use 144.390 MHz, which is the APRS frequency in North America. Plug in the radio or its USB sound interface. If the radio has a separate sound interface, connect the audio and PTT cables too.

In the panel, open **Radio** and press **Detect**. If more than one kind of hardware is connected, choose the one to use. Read each proposed step and press **Confirm** when it is right. The wizard asks you to choose a password for Graywolf, which is separate from the Crossbeam password. For a sound connection, it sets up Graywolf for 1200 baud packet.

When you finish, reload **Settings**. If the page still says nothing is listening on the modem address, see [troubleshooting.md](troubleshooting.md#graywolf-connection). The menu drops **Radio** once a TCP modem answers. To open the wizard again, add `/radio` to the panel address, for example `https://127.0.0.1:8443/radio`. If you choose a different sound device after Crossbeam restarts, the wizard points the Graywolf sound devices it already added at the new one, and PTT follows, instead of adding a second copy. Details are in [radio.md](radio.md).

## 8. Make the first radio connection

Find the callsign of a packet station or another Crossbeam station on the same frequency. The **Heard** page lists stations your radio has decoded. If you have a second station of your own, give it the same callsign with a different SSID, such as `N0CALL-1`.

Open **Connect**, type the other station's callsign, and leave **Via** empty. Press **Connect**. This transmits on the radio. When the page says **Connected**, you can read and type as in any packet session. Press **Disconnect** when you are done.

To let another amateur test your board, give them your callsign and frequency. They connect to your callsign and type `?`, `LIST`, `READ 1`, and `BYE`. Anyone monitoring the frequency can read what is sent by radio.
