# MeshCore

Use this when a MeshCore radio should answer `LIST` and `READ` from the same board as the packet prompt. The radio is a serial device, the way Graywolf is a separate program. Crossbeam does not become LoRa firmware, and it does not flash the radio.

The articles stay in the same store as the packet prompt and the NomadNet pages.

MeshCore stays off until `mesh.device` is set. The value is a companion port such as `/dev/ttyACM0`, `/dev/ttyUSB0`, or a stable name under `/dev/serial/by-id/`. Leave it empty to keep the radio off. The path is read when `crossbeam serve` starts.

The Companion port list on the settings page shows the USB serial ports on this computer, with the maker and product and a guess such as `maybe nRF52840 board, such as a RAK4631`. A guess can be wrong. Detect asks each free port for a companion and shows the node name and firmware of one that answers. `crossbeam devices --detect` does the same from the command line. The probe and what it sends are in `docs/radio.md`.

The radio has to be running companion firmware. Repeater firmware only forwards. Room-server firmware keeps its own chat history, and that history is not this bulletin list.

## Discovery

Crossbeam sets the companion radio's clock and its advert name when the port connects. The name is the station callsign. When the callsign is empty, the name is the station name, or BBS. It then sends one flood advert, so a MeshCore user can discover this station and message it the way they message another companion. Both radios have to have each other before a direct message can be read. The flood advert goes out again after three hours. It does not go out on every reconnect.

A chat advert that the companion radio did not store is saved, so this station can answer that contact. Repeater, room, and sensor adverts are not saved. Crossbeam does not change the radio's saved auto-add setting.

## Direct messages

Someone sends a direct message to this station. The reply comes back in that same conversation. A plain sentence gets one short reply that says how to list and read bulletins. The bulletin commands are the same as the packet prompt:

```text
N0CALL>
LIST
1  09-Nov  N0CALL  Net night notes
N0CALL>
READ 1
Title: Net night notes
Author: N0CALL

The Denton net meets on Thursday.
N0CALL>
BYE
Bye
```

`LIST` prints the store, newest first. The number is the row id. `READ` and that number print the packet bulletin. `?` lists the commands. `BYE` ends the reply. Personal mail is not a bulletin, so `LIST` does not show it and a MeshCore message cannot read it or store a new one. `LM`, `RM`, and `SP` are not mailbox commands on this path. They get the same short greeting as any other sentence: send `LIST` for bulletins, `READ` and a number to open one, or `?` for commands. A message on a channel is ignored, even when the text is `LIST`, and Crossbeam does not post a bulletin body on a channel.

A reply longer than 133 characters is split, and each piece starts with a mark such as `[1/3]`. At most 16 pieces are sent. The last piece says the rest of the bulletin is on the packet board. The article in the store is unchanged.

`CALL`, `PIN`, and `SEND` pin a callsign to this contact and post a bulletin that this station relays under its own callsign. A post may span several messages and ends with a message that is a single period. A blocked callsign or contact gets no reply to anything. See `docs/identity.md`.

When `ai.mesh` and `ai.enabled` are on, a message that starts with `AI` is a question for the AI assistant, and the greeting says so. Each contact keeps a short history for 30 minutes. See `docs/ai.md`.

The companion link sends one frame at a time. Crossbeam does not read channel secrets, and it does not store them.

One station gets twelve answers a minute. The radio answers at most thirty direct messages a minute. A message past either cap is ignored until that minute has passed. A direct message longer than the MeshCore text limit is ignored, and so is a message that contains a zero byte.

## Service

The packaged service is in the `dialout` group, and it may open `ttyACM` and `ttyUSB` devices. The opened port has to be one of those USB serial devices. Crossbeam holds it exclusively while the port is open. Plug in the companion radio, set `mesh.device`, and restart the service. A missing radio is reported as `the MeshCore radio is not connected`. A port the service cannot open is reported as `permission denied`. A port this service already has open is reported as `the MeshCore radio is in use`. Those lines do not include the device path. Crossbeam dials the port again after it drops.

```bash
sudo -u crossbeam crossbeam settings set mesh.device /dev/ttyACM0 --state /var/lib/crossbeam
sudo systemctl restart crossbeam
```
