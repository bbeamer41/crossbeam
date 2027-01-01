# Ports and firewall

You do not need to open a firewall port or forward a port on your router to set up Crossbeam and use a radio. Radio traffic does not use these network ports. Open a port only if another computer needs to reach it.

## Port table

| Port | What listens | Default | What it is for | Who should reach it |
| --- | --- | --- | --- | --- |
| 8443/TCP | Crossbeam panel (`admin.listen`) | Every interface, as soon as Crossbeam starts | The HTTPS web panel. It requires the sysop password. | This computer, and the computers on your trusted LAN or VPN that you use to run the station. |
| 8010/TCP | Crossbeam telnet (`telnet.listen`) | `0.0.0.0:8010`, after a callsign is saved and the service restarts | The station prompt for a telnet program, and bulletin forwarding from `telnet.peers`. Cleartext, no password. | This computer, or trusted computers on a LAN or VPN. |
| 8011/TCP | Crossbeam FBB (`fbb.listen`) | `0.0.0.0:8011`, after a callsign is saved and the service restarts | Bulletin exchange between bulletin boards. Forwarding is accepted from `fbb.peers`. Cleartext, no password. | Only listed peer stations on a trusted LAN or VPN. |
| 10093/UDP | Crossbeam AX/UDP link (`link.listen`) | Off. 10093 is the suggested port, not a default. | Connections to Crossbeam or LinBPQ stations over a network. Forwarding is accepted from `link.peers`. Cleartext. | Only trusted stations on a LAN or VPN. |
| 8080/TCP | Graywolf web page | `0.0.0.0:8080`, once Graywolf starts | Graywolf's HTTP setup page, which the Crossbeam radio wizard uses on the same computer. The connection is not encrypted. | Usually no firewall rule is needed. For access from another computer, allow only a trusted LAN or VPN and set Graywolf's password first. |
| 8001/TCP | Graywolf KISS | `127.0.0.1:8001` when the radio wizard sets it up | Crossbeam connects here, using `kiss.tnc`, to send and receive packets. Crossbeam itself does not listen on this port. | This computer only. Do not open it in the firewall. |
| 8000/TCP | Graywolf AGW | Off. Graywolf suggests `0.0.0.0:8000` | An optional interface for other programs that use AGW. Crossbeam does not use it. | Leave it off unless another program needs it. Then use `127.0.0.1:8000` or allow only trusted computers. |
| A free port chosen at start, TCP | Hamlib `rigctld` | `127.0.0.1`, when a radio is chosen under **Radio dial** in **Advanced** on the Settings page | Crossbeam uses it to set the radio's frequency and mode. | This computer only. |

The command line uses local Unix sockets, not network ports: `/run/crossbeam/crossbeam.sock`, `/run/crossbeam/terminal.sock`, and `/run/crossbeam/ai.sock`. MCP uses standard input and output and opens no port.

Crossbeam also connects out to the peer stations you list and to download FCC license data. The AI assistant connects to the model address you set. A firewall that allows outgoing traffic, the usual default, needs no extra rule for these.

## IPv4 and IPv6

On Linux with IPv6 available, a wildcard address such as `0.0.0.0:8010` or `[::]:8010` accepts both IPv4 and IPv6 connections. This applies to the panel, telnet, FBB, and AX/UDP. If IPv6 is not available, a listener set to `0.0.0.0` falls back to IPv4. The log can show `telnet [::]:8010` even when the saved setting is `0.0.0.0:8010`.

In the panel, **Panel address**, **Telnet address**, **Forwarding address**, and the AX/UDP link and peer settings are under **Advanced** on the Settings page.

To accept connections only from this computer, use `127.0.0.1` and the port. To accept them on one network only, use this computer's address on that network, such as `192.168.1.20:8010`. Clear `telnet.listen`, `fbb.listen`, or `link.listen` to turn that port off. Restart Crossbeam after changing a listening address.

## Peer forwarding

Peer forwarding over the AX/UDP link, telnet, and FBB trusts the peer's IP address and asks for no password. Any program on a listed peer's computer can forward bulletins as that station. Use peer forwarding on a trusted LAN or VPN only, never on the open internet. Do not forward any of these ports on your router, and do not open them to every address in the firewall. Anyone who can reach the telnet port can also use the station prompt. See [peers.md](peers.md) and [link.md](link.md).

## Firewall with ufw

Check whether ufw is on:

```bash
sudo ufw status verbose
```

The examples use `192.168.1.0/24` for your home LAN and `192.168.1.21` for one peer station. Replace them with your own addresses. `ip -4 route` shows your networks. Run only the commands for the ports you need.

Allow the panel from your LAN:

```bash
sudo ufw allow from 192.168.1.0/24 to any port 8443 proto tcp
```

Allow telnet, FBB, or AX/UDP from one peer on your LAN:

```bash
sudo ufw allow from 192.168.1.21 to any port 8010 proto tcp
sudo ufw allow from 192.168.1.21 to any port 8011 proto tcp
sudo ufw allow from 192.168.1.21 to any port 10093 proto udp
```

A firewall rule does not make that computer a peer. Also add it to the matching peer list under **Advanced** on the Settings page, such as `fbb.peers` set to `W1AW-1@192.168.1.21:8011`, and restart Crossbeam.

For Tailscale, allow one VPN computer by its Tailscale address:

```bash
sudo ufw allow in on tailscale0 from 100.64.1.2 to any port 8443 proto tcp
```

Replace `100.64.1.2` with that computer's Tailscale address. For another VPN, use its interface or the peer's VPN address.

If you need Graywolf's page or AGW port from another computer on your LAN, use a similar rule for TCP 8080 or 8000. Do not add a rule for 8001.

If ufw is off and you want to turn it on while connected over SSH, allow SSH first so you do not lock yourself out:

```bash
sudo ufw allow OpenSSH
sudo ufw enable
```

The LAN rules above cover IPv4. If other computers reach the station over IPv6, add separate rules for their local IPv6 addresses. To see which ports are listening:

```bash
sudo ss -lntup
```

To remove a rule, list the numbered rules, then delete the number you no longer want:

```bash
sudo ufw status numbered
sudo ufw delete 2
```

## Firewall with firewalld

If the computer uses firewalld instead of ufw:

```bash
sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="192.168.1.0/24" port port="8443" protocol="tcp" accept'
sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="192.168.1.21" port port="8011" protocol="tcp" accept'
sudo firewall-cmd --reload
sudo firewall-cmd --list-all
```

Use port 8010 with `tcp`, or port 10093 with `udp`, for the other peer ports. Check `--list-all` for existing wider rules, because adding a narrow rule does not remove a wider one.
