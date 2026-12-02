<!-- markdownlint-disable no-inline-html no-emphasis-as-heading first-line-h1 -->
# faadb

<div align="center">

![faadb Banner](./assets/faadb.png)
**Fast, offline FAA aircraft registration lookup from the command line or API.**

</div>

**faadb** is a local-first command-line application with an optional HTTP API.
It looks up aircraft registrations by registration number, commonly called an
**N-number** or **tail number**.

Searches use a local SQLite database and work without an internet connection.
Use `faadb update` to download and import the latest FAA registrations.

## Features

- Search FAA aircraft registration data offline
- Find partial matches or require an exact N-number
- Produce brief, color-table, HTML, JSON, Markdown, or plain-text output
- Refresh the local registration database from the FAA
- Serve registration lookups through an HTTP API
- Configure the server address, port, timeouts, trusted proxies, and debug mode
- Shut down gracefully when receiving `SIGINT` or `SIGTERM`

<!-- TABLE OF CONTENTS -->
<details>
  <summary>
    <h2 style="display: inline-block">Table of Contents</h2>
  </summary>

- [Installation](#installation)
- [Quick start](#quick-start)
- [Database location](#database-location)
- [Usage](#usage)
  - [Search aircraft registrations](#search-aircraft-registrations)
    - [Search options](#search-options)
    - [Search examples](#search-examples)
  - [Update the local database](#update-the-local-database)
  - [Run the API server](#run-the-api-server)
    - [Swagger documentation](#swagger-documentation)
    - [Run with Docker](#run-with-docker)
    - [Run with Docker Compose](#run-with-docker-compose)
    - [Server options](#server-options)
    - [Server examples](#server-examples)
  - [Get help](#get-help)
- [License](#license)

</details>

## Installation

Precompiled binaries are available for popular operating systems and
architectures. Download the appropriate binary from the
[GitHub Releases](https://github.com/pierow2k/faadb/releases) page and place
the executable somewhere on your `PATH`.

Verify the installation:

```bash
faadb --version
```

## Quick start

Download the FAA registration CSV and import it into SQLite.

```bash
faadb update
```

Search for an exact N-number.

```bash
faadb search --exact N1776X
```

Both commands use the same [default database](#database-location).
See [Run the API server](#run-the-api-server) for HTTP lookups.

## Database location

`faadb update`, `faadb search`, and `faadb server` use `faadb/faa_reg.sqlite`
under the directory returned by Go's `os.UserConfigDir()`.

| Platform | Default path |
| --- | --- |
| macOS | `$HOME/Library/Application Support/faadb/faa_reg.sqlite` |
| Windows | `%AppData%\faadb\faa_reg.sqlite` |
| Linux | `$XDG_CONFIG_HOME/faadb/faa_reg.sqlite` when `XDG_CONFIG_HOME` is nonempty, otherwise `$HOME/.config/faadb/faa_reg.sqlite` |

On Linux, `XDG_CONFIG_HOME` must be an absolute path when set. `faadb update`
creates the default directory if needed and logs the absolute
path to the database. Use `--db PATH` with any of the three commands to select
a different database. Relative paths are resolved from the working directory.
To keep using an existing database in that directory, pass `--db ./faa_reg.sqlite`.

## Usage

`faadb` organizes its functionality into commands:

```text
faadb [command]
```

| Command | Description |
| --- | --- |
| `search` | Look up aircraft registrations by N-number |
| `update` | Download FAA registrations and refresh the SQLite database |
| `server` | Start the HTTP API server |
| `help` | Show help for a command |

Global options:

| Option | Description |
| --- | --- |
| `-h`, `--help` | Show help |
| `-v`, `--version` | Show the installed version |

### Search aircraft registrations

Use `search` followed by an N-number or partial N-number:

```text
faadb search [options] <N-number>
```

A normal search returns records containing the supplied value. Add `--exact`
when the registration must match the search term exactly. You can include the
leading `N`, but the search term must contain at least one character after it.

Search logs the date of the last database refresh to stderr and suggests an
update when more than 90 days have elapsed. If the date is unknown, run
`faadb update` to record it. Use the same `--db` path if you selected a
different database for the search.

#### Search options

| Option | Description |
| --- | --- |
| `--db <path>` | SQLite database path (see [Database location](#database-location)) |
| `-e`, `--exact` | Require an exact match |
| `-b`, `--brief` | Write selected fields as CSV with one header row |
| `-c`, `--color` | Output a color table |
| `-x`, `--html` | Output HTML |
| `-j`, `--json` | Output JSON |
| `-m`, `--markdown` | Output a Markdown table |
| `-t`, `--text` | Output an ASCII text table |
| `-h`, `--help` | Show help for the command |

#### Search examples

Find every registration containing `733T`:

```bash
faadb search 733T
```

Require an exact match:

```bash
faadb search --exact N1776X
```

Return an exact match as JSON:

```bash
faadb search --exact --json N1776X
```

Format partial-match results as a Markdown table:

```bash
faadb search --markdown 733T
```

Show a brief result:

```bash
faadb search --brief N1776X
```

### Update the local database

Download the latest FAA registrations and refresh the database used by search.

```bash
faadb update
```

To update a different SQLite file, pass `--db PATH` and make sure its parent
directory exists. Searches use the new data after the update commits. When the
normalized CSV is identical to the previous import, the command records the
refresh time and keeps the existing snapshot and its search cursors.

If your database predates snapshot checksums, build a fresh one with
`faadb update --db ./faa_reg-new.sqlite`. Use the new path with `faadb search`
and `faadb server`.

Pass `--transaction-log` to keep a record of the changes.

```bash
faadb update --db ./registrations.sqlite --transaction-log
```

The log is a JSON Lines file in the working directory, named with the local
update start time, for example `2026-12-01_14-30-00.123456789-0600.jsonl`.
It includes the new record for additions, the old record for deletions, and
both versions for modifications. Changes are matched by FAA Unique ID. An
initial import logs each row as an addition. An identical refresh creates an
empty log.

If log preparation fails, the database keeps its previous data. If the database
commits and the final log cannot be published, the command reports both paths.
Resolve the file error and rerun `faadb update` for the same database to publish
the prepared log before the next refresh.

### Run the API server

The optional HTTP API server is designed for single-user automation, such as
looking up a large batch of N-numbers from a script. It uses the same local
SQLite database as `faadb search`.

SQLite supports concurrent reads and allows one writer per database file.
Lookups may wait while `faadb update` writes to the database, so a busy
deployment serving multiple users may outgrow this setup.
[SQLite concurrency guidance](https://www.sqlite.org/whentouse.html#situations_where_a_client_server_rdbms_may_work_better)

After running `faadb update`, start the server in one terminal. Binding it to
`127.0.0.1` makes it available on your machine.

```bash
faadb server --address 127.0.0.1
```

From a second terminal, run an exact N-number search. The JSON response
includes matching registrations in `records` and the UTC date of the last
committed database refresh in `databaseUpdatedDate`. The date uses
`YYYY-MM-DD` and appears on every successful response, including empty
results. Older databases without a recorded refresh date return `null`
until their next successful update.

```bash
curl 'http://127.0.0.1:8080/search?term=N1776X&exact=true'
```

Both exact and partial API searches return up to 100 records per page by
default. Set `limit` to a value from 1 to 500 to choose a page size.

```bash
curl 'http://127.0.0.1:8080/search?term=733T&limit=10'
```

When the response includes `nextCursor`, pass it as `cursor` with the same
`term` and `exact` values to continue in import order. An empty result has an
empty `records` array. A response without `nextCursor` is the last page. If a
new snapshot is installed between pages, the server returns HTTP `409`.
Restart the search without a cursor.

The server supports configurable network binding, request timeouts, trusted
proxy networks, and debug logging. It also handles `SIGINT` and `SIGTERM`
gracefully so in-flight requests can finish before shutdown.

#### Swagger documentation

With the server running, open the [Swagger UI](http://127.0.0.1:8080/swagger/index.html)
to browse the API endpoints, query parameters, and responses. The server also
provides the [Swagger JSON specification](http://127.0.0.1:8080/swagger/doc.json).
If you use a different address or port, substitute it in both URLs.

#### Run with Docker

Start the API with the FAA database bundled in the image. Docker pulls the
latest successful build from GitHub Container Registry.

```bash
docker run --rm --pull always -p 127.0.0.1:8080:8080 ghcr.io/pierow2k/faadb:latest
```

From a second terminal, look up a registration.

```bash
curl 'http://127.0.0.1:8080/search?term=N1776X&exact=true'
```

The image supports Linux amd64 and arm64. The nightly build packages the latest
published app release and a fresh FAA import. `databaseUpdatedDate` in the API
response gives the UTC import date. Use a dated
`snapshot-YYYY-MM-DD-<run-id>-<attempt>` tag or an image digest to pin the results
to a specific snapshot.

#### Run with Docker Compose

From the repository root, start the API with the bundled database. Run the same
command again to pull a newer snapshot and recreate the service when the image
changes.

```bash
docker compose up -d --pull always
```

Set `FAADB_IMAGE` to a pinned image reference to keep using the same snapshot.
To use host port `8081`, replace the active port mapping with the commented one
in [compose.yaml](compose.yaml) and use `8081` in your requests.

To serve your own database, put `faa_reg.sqlite` in `./data` and save this example
as `compose.local.yaml` alongside `compose.yaml`. The read-only bind mount
replaces the bundled database for that container.

```yaml
services:
  faadb:
    volumes:
      - type: bind
        source: ./data
        target: /data
        read_only: true
        bind:
          create_host_path: false
```

```bash
docker compose -f compose.yaml -f compose.local.yaml up -d --pull always
```

To build from the current source checkout and run that image locally, use
`FAADB_IMAGE` with `--pull never`.

```bash
docker build -t faadb:local .
FAADB_IMAGE=faadb:local docker compose up -d --pull never
```

Stop the service with `docker compose down`.

#### Server options

| Option | Default | Description |
| --- | --- | --- |
| `--db <path>` | [User configuration directory](#database-location) | SQLite database path |
| `-a`, `--address <address>` | `0.0.0.0` | Address on which the server listens |
| `-p`, `--port <port>` | `8080` | Port on which the server listens |
| `-r`, `--read-timeout <duration>` | `10s` | Request read timeout |
| `-w`, `--write-timeout <duration>` | `10s` | Response write timeout |
| `-t`, `--trust <networks>` | `none` | Comma-separated proxy IPs or CIDR ranges allowed to supply client IPs |
| `-d`, `--debug` | Disabled | Run the server in debug mode |
| `-h`, `--help` | — | Show help for the command |

#### Server examples

Listen on the default address and port:

```bash
faadb server
```

Listen on port `80`:

```bash
faadb server --port 80
```

Bind to a specific address and port:

```bash
faadb server --address 192.168.1.20 --port 443
```

The default `none` uses the connection address and ignores forwarded client IP headers.
Pass the IP addresses or CIDR ranges of your reverse proxies to enable forwarding.

**NOTE:** This is only necessary if requests are served using a proxy server.

```bash
faadb server --trust 192.168.1.0/24,10.0.0.0/8
```

Disable trusted proxies explicitly:

```bash
faadb server --trust none
```

Enable debug mode:

```bash
faadb server --debug
```

Use longer read and write timeouts:

```bash
faadb server --read-timeout 30s --write-timeout 30s
```

### Get help

Use the built-in help at any level:

```bash
faadb --help
faadb search --help
faadb update --help
faadb server --help
```

## License

`faadb` is distributed under the MIT License. See the [LICENSE](LICENSE) file
for details.
