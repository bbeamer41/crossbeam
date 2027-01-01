# Using the panel

This page is the board after you are signed in. [install.md](install.md) opens the panel. [start.md](start.md) saves the callsign and the first bulletin. The radio wizard is [radio.md](radio.md). Every box on Settings is [settings.md](settings.md).

The header shows the saved callsign. Before a callsign is saved it says Crossbeam. The station name, when you set one, sits under that. The second line is hidden when it would repeat the first. Dark mode is the button in the header. The choice is remembered in this browser. Log out is at the end of the menu. The certificate is self-signed, so the browser warns until you trust the fingerprint in the service log.

## Menu

| Page | When it is there | What it is for |
| --- | --- | --- |
| Settings | Always | The callsign and every other setting |
| Radio | After a callsign and one bulletin, while the modem is not answering | Graywolf, one confirmed step at a time |
| Compose | Always | Write or edit one bulletin |
| Bulletins | Always | The board, and the age review |
| Prompt | Always | The words a caller types, on this computer |
| Mail | Always | Personal messages, for the sysop |
| Heard | After the callsign is saved | Callsigns the radio path decoded |
| Connect | After the callsign is saved | Call one station on the radio |

Heard and Connect stay off the menu until the callsign is saved. The Radio item is the wizard. It appears after a callsign and one bulletin, and it leaves the menu once the modem answers. It is not the frequency box. The frequency box is Radio dial, lower on Settings.

## Bulletins and Compose

Compose asks for a title and a body. Leave Author empty to use the station callsign. Leave Created empty to use the current time. ID can stay empty. Preview shows the packet bulletin and the NomadNet page before you save. Save stores one article. The field rules are [article.md](article.md).

Bulletins lists those articles, newest first. An empty board says `No bulletins yet.` Open a row to read it, then Edit to change it. While a session is up, the page shows one line: the callsign, how it is connected (`radio`, `telnet`, or `AX/UDP`), and since when. Opening Settings or another page does not disconnect that session.

Older than takes a number of days and lists bulletins whose stored time is older than that. Nothing is deleted until you check rows and press Delete. Personal mail is not on that list. There is no timer.

## Prompt

Prompt is the station prompt, on this computer. It does not key the radio and it does not open a port. The words are the same ones a caller types:

```text
?
LIST
READ 1
SP N0CALL See you at the net
LM
RM 1
KM 1
HEARD
BYE
```

`?` lists the commands. `LIST` lists bulletins. `READ` and a number opens one. `SP`, a callsign, and the rest of the line send one personal line to that callsign. `LM` lists mail to or from the caller. `RM` reads one. `KM` deletes one the caller sent or received. `HEARD` lists callsigns this station has heard. `BYE` on this page does not stop the service. The page says that station would be disconnected, and it stays open. Start again clears the screen.

A caller with unread mail sees `You have N messages.` Personal mail is not a bulletin. `LIST` does not show it, and another caller's `LM` does not show mail that is not to or from that caller. Packet is not private. Anyone monitoring the frequency can read a message as it is sent.

## Mail

Mail shows every personal message, with the sender, the recipient, and the text. An empty page says `No mail yet.` The page is for the signed-in sysop. It is not the bulletin list, and bulletin send does not offer these messages. They are not copied to NomadNet or MeshCore.

## Heard

Heard lists callsigns the radio path decoded, with the time. The page and the `HEARD` command show the same list. A frame from this station's own callsign is not listed. The list keeps at most the latest 40 and drops anything older than a day. An empty list says `No stations heard.`

Choosing a callsign opens Connect with that callsign filled in. That click does not dial and does not key the radio. The Connect page still says that pressing Connect keys the radio.

Nothing is recorded until the running service is dialing the modem and a frame arrives. Saving a callsign by hand, or typing one into Connect, does not put it on this list.

## Connect

Connect calls one station on the radio. It uses the radio even when that callsign is also listed for AX/UDP, telnet, or NET/ROM. `crossbeam connect` is the command that tries those other paths first. That command does not take a digipeater.

Before the modem answers, the page says the radio is not on yet and points at the wizard. After it answers, the page says Connect keys the radio on the packet frequency already set. If a frequency is saved, the page shows it. If not, the radio stays on its current dial.

Leave Via empty for a direct call. One digipeater callsign is optional. An empty callsign is refused and does not dial. Recent calls are buttons for the destination callsign only, not the path. This station does not digipeat.

While the call is going out, the page says `Calling` and offers Stop. When the other station answers, it says `Connected` and offers a command line and Disconnect. One radio session is open at a time. A second call is refused while one is already up. Stop and Disconnect end it.

The bytes, the timing, and the order `crossbeam connect` uses are in [radio.md](radio.md).

## Settings, the wizard, and the dial

Settings is one page. The callsign, the station name, and the modem address come first. Open Advanced to see the other settings. Saving keeps the values under Advanced even when that section is closed. An empty box leaves that part off. Faint text is an example. The i beside a box is the same sentence as [settings.md](settings.md).

Three radio jobs live in different places:

- The wizard, under Radio in the menu, sets Graywolf: the password, the 1200 baud channel, the sound card, PTT, and KISS on `127.0.0.1:8001`. Nothing is written until you confirm that step.
- Radio dial, on Settings, sets a plugged-in radio's model, USB port, frequency, and mode through hamlib. CAT PTT stays off. Graywolf still keys the transmitter. Leave the model at Off to leave the radio alone.
- USB devices, also on Settings, lists serial ports and can Detect one. Listing does not open a port. Detect is described in [radio.md](radio.md).

A model without a USB port is refused with `radio.device is required when radio.model is set`. A model without a frequency is refused with `radio.frequency is required when radio.model is set`. The mode is FM, USB, LSB, or AM. An empty mode is stored as FM. A frequency the radio rejects is reported on the page and in the log, and the node keeps running. An unplugged radio is reported the same way.

After a successful save, Settings says "Settings saved." A setting marked as needing a restart waits until Crossbeam restarts. The panel lists the saved changes that are still waiting. Run `sudo systemctl restart crossbeam` to restart the service, or stop and start `crossbeam serve` if you run it in a terminal.

Saving Settings does not rebind the panel, the modem, telnet, or forwarding. Those addresses are used the next time the service starts. The radio dial is applied when you save it, and again when the service starts. Which settings wait for a restart is listed at the top of [settings.md](settings.md).

## Identities and relayed posts

Further down Settings, Identities and Relayed posts are for MeshCore and Reticulum users. An empty list says `No one is pinned.` and `No relayed posts.` Pin asks for an identity such as `meshcore:` and a 12-hex prefix, and for a callsign. A second pin of a callsign already used on that network is refused. A pinned user can post a bulletin that this station stores under its own callsign, with an attribution line the sender cannot remove. Approve, Reject, and Kill are on the post. The commands and the rules are [identity.md](identity.md). Reading the board does not require a pin. The AI assistant still requires `ai.enabled`.
