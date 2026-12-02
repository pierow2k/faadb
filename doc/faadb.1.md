---
title: faadb
section: 1
header: General Commands Manual
footer: "faadb {{version}}"
date: "{{date}}"
---

# NAME

**faadb** - search FAA aircraft registrations by N-number

# SYNOPSIS

| **faadb search** [*options*] *N-number*
| **faadb update** [*options*]
| **faadb server** [*options*]
| **faadb** `--help`
| **faadb** `--version`

# DESCRIPTION

**faadb** keeps a local copy of the FAA aircraft registration master file in
SQLite. Use **update** to download the current data and **search** to look up
registrations offline. The optional **server** provides HTTP access to the
same database.

All three commands accept `--db` *path*. Relative paths are resolved from the
working directory. The default is `faadb/faa_reg.sqlite` under the user's
configuration directory. Run
**faadb** *command* `--help` to see all flags for that command.

# SEARCH

**faadb search** looks for a case-insensitive substring and accepts a leading
**N**. Use `-e`, `--exact` to match the full N-number.

Choose one output format. The default is a color table.

- `-b`, `--brief` writes selected fields as CSV with one header row.
- `-c`, `--color` writes a color table.
- `-t`, `--text` writes a plain-text table.
- `-j`, `--json` writes JSON.
- `-m`, `--markdown` writes Markdown.
- `-x`, `--html` writes HTML.

# UPDATE

**faadb update** downloads the FAA archive, normalizes its registration file,
and refreshes the local SQLite database. It creates the default directory if
needed and logs the absolute database path. Pass `--transaction-log` to write a
timestamped JSON Lines file in the working directory. It records additions,
modifications, and deletions by FAA unique ID. An identical refresh keeps the
current search snapshot and writes an empty log if requested.

# SERVER

**faadb server** starts the optional HTTP API. The defaults are address
`0.0.0.0` and port `8080`. Use `-a`, `--address` and `-p`, `--port`
to change them. `-r`, `--read-timeout` and `-w`, `--write-timeout` each
default to `10s`.

`-t`, `--trust` accepts a comma-separated list of proxy IPs or CIDR ranges.
The default, `none`, disables trusted proxies. `-d`, `--debug` enables
server debug mode. The server shuts down gracefully on `SIGINT` or `SIGTERM`.

**GET /ping** returns `pong`. **GET /search** requires a `term` query
parameter and accepts `exact=true` for an exact match. The JSON response
contains a `records` array and includes `nextCursor` when more results are
available. Pass it as `cursor` with the same search parameters to continue.

# EXAMPLES

Download the data, then look up a registration.

```sh
faadb update
faadb search --exact --json N1776X
```

Start the optional API on the loopback interface.

```sh
faadb server --address 127.0.0.1
```

Query the running server from a second terminal.

```sh
curl 'http://127.0.0.1:8080/search?term=N1776X&exact=true'
```

# BUGS

Report issues at <https://github.com/pierow2k/faadb/issues>.

# COPYRIGHT

Copyright (C) {{copyright_date}} Pierow2K.

# LICENSE

**faadb** is distributed under the MIT License. See the `LICENSE` file.
