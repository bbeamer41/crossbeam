# MCP

The MCP write tools (`save_article`, `delete_article`, `publish_pages`, and `ingest_pages`) are frozen until after 1.0. They get no new work for now, they may change, and they are not part of the 1.0 focus. They are on by default and can change bulletins, so only connect MCP clients you trust.

Use this when a program on this computer should list, read, and save bulletins through the Model Context Protocol. The session uses standard input and standard output. It does not open a network port, and it does not start NomadNet.

The operating system user who starts the process is the boundary. There is no password on this channel. The state directory is the `--state` flag. The default is `crossbeam-state`. With the service layout, that directory is mode `0700`, so the `crossbeam` user is the one that can open it.

```bash
crossbeam mcp --state /var/lib/crossbeam --socket /run/crossbeam/crossbeam.sock
```

`--socket` is the admin socket. With the systemd layout that path is `/run/crossbeam/crossbeam.sock`. `status` uses it to report the address the service opened. Without a running socket, `status` reports the saved panel address and the saved certificate.

Messages are JSON-RPC 2.0, one JSON object per line. Standard output is only those messages. A message larger than 2 MiB ends the session.

The protocol versions `2024-11-05`, `2025-03-26`, and `2025-06-18` are accepted. Any other version is answered with `2025-06-18`.

The tools use the same store and the same page files as `crossbeam article` and `crossbeam page`. They do not change settings, dial a station, or send a bulletin.

- `list_articles` lists stored articles, newest first, without their bodies.
- `read_article` reads one article, including its body.
- `preview_article` shows the packet bulletin and the NomadNet page. An empty author uses the station callsign. Nothing is saved.
- `save_article` inserts an article, or updates one when a row is given.
- `delete_article` deletes one article by row.
- `publish_pages` writes the stored articles into the NomadNet pages directory.
- `ingest_pages` reads NomadNet pages into the article store.
- `station` reports the callsign, the program version, and whether pages, the link, the radio, telnet, FBB TCP, and MeshCore are configured.
- `status` reports the panel address, whether that address is public, and the certificate fingerprint. A running service reports the address it opened.

`station` reports the callsign, the program version, and whether pages, the link, the radio, telnet, FBB TCP, and MeshCore are configured. A path counts as configured when its listen address or its peer list is set. The radio counts as configured when `kiss.tnc` is set. MeshCore counts as configured when `mesh.device` is set. The report does not include an address, the pages directory, the serial port, or the admin URL.

A tool that cannot finish returns a short sentence. The sentence does not include a filesystem path or a database message. A missing article is `article not found`.
