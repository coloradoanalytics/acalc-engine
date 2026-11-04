# Acalc Engine Community

Acalc Engine Community is the local calculation service for Acalc clients,
owned and maintained by **Colorado Analytics**. It runs on the same computer as
the client and launches separately installed calculation engines. The service does not
interpret calculation inputs or results.

## Download and run

New to Acalc? Start with the **[QGIS plugin and complete setup guide](https://github.com/coloradoanalytics/acalc-qgis#install-and-run-acalc)**.
Download [acalc-qgis-0.8.3.zip](https://github.com/coloradoanalytics/acalc-qgis/raw/refs/heads/main/releases/0.8.3/acalc-qgis-0.8.3.zip), leave it zipped, and install it in QGIS
via **Plugins → Manage and Install Plugins → Install from ZIP**. Enable **Acalc**
and open **Plugins → Acalc → Acalc**. QGIS 3.34 or later in the 3.x series is required.

Download **both files for your computer**. You do not need Git, Go, Rust or Node.js.
The **[releases folder](releases/README.md)** lists current and previous versions,
checksums, provenance and install instructions.

| Computer | Acalc Engine service | ISO calculation engine |
| --- | --- | --- |
| Linux x86-64 | [acalc-engine-0.1.4-linux-x86_64.tar.gz](https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases/0.1.4/acalc-engine-0.1.4-linux-x86_64.tar.gz) | [engine-iso-0.1.4-linux-x86_64.tar.gz](https://github.com/coloradoanalytics/engine-iso/raw/refs/heads/main/releases/0.1.4/engine-iso-0.1.4-linux-x86_64.tar.gz) |
| Windows x86-64 | [acalc-engine-0.1.4-windows-x86_64.zip](https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases/0.1.4/acalc-engine-0.1.4-windows-x86_64.zip) | [engine-iso-0.1.4-windows-x86_64.zip](https://github.com/coloradoanalytics/engine-iso/raw/refs/heads/main/releases/0.1.4/engine-iso-0.1.4-windows-x86_64.zip) |

1. Extract the **service archive** into a writable folder.
2. Extract the entire ISO engine archive **into the included `engines/` folder**.
   Keep its extracted folder, executable name and license file together. For example:
   `engines/engine-iso-0.1.4-linux-x86_64/engine-iso-0.1.4` on Linux, or
   `engines/engine-iso-0.1.4-windows-x86_64/engine-iso-0.1.4.exe` on Windows.
   Windows **Extract All** may add another folder; both layouts are supported.
3. Start `acalc-engine.exe` on Windows, or run `./acalc-engine` from the service folder
   in a Linux terminal. The service also works when launched from another folder.
   Keep its console open while using QGIS; Ctrl+C stops it.
4. Open <http://127.0.0.1:8342> in your browser. **Installed engines** should
   show the ISO engine as ready. Set the Acalc QGIS plugin's service address to
   `http://127.0.0.1:8343` and leave its API key empty.

The interface is included in the service executable. Use the matching operating
system's engine download. These builds target Intel/AMD 64-bit computers, not ARM.
If a service is already using ports 8342/8343, stop it before starting this one
or configure different ports. Download calculation results before stopping;
jobs are kept in memory. Each service archive contains its executable,
`LICENSES.txt` and an empty `engines/` directory. [Checksums, build provenance and install instructions](releases/0.1.4/README.md)
are beside the downloads in the release folder. Configuration is optional.

> **Try the ISO examples:** [examples/iso17534-3](examples/iso17534-3/README.md)
> contains all 19 ISO/TR 17534-3:2015 cases as ready-to-open Acalc QGIS projects.
> Published expected results are stored as Measurements so you can run a
> calculation and compare. Keep each `.qgz` project beside its `.gpkg` model.

## Build from source

Requirements: Go 1.26 or later, Node.js 22.17 or later, npm, and Make.
The web interface is embedded in the executable; Node.js is needed only to build.

```sh
make build
./bin/acalc-engine
```

Extract the engine archive into `bin/engines/` beside `bin/acalc-engine`, keeping
its root folder. A direct engine executable in `bin/engines/`, beside the service,
or on absolute `PATH` also works. Legacy `engine-iso` / `engine-iso.exe`
installations remain supported. The **Installed engines** screen shows readiness;
install additional supported versions by extracting their archives into
`engines/`. The service starts them as separate programs using the
[engine protocol](docs/ENGINE_PROTOCOL.md).

Startup discovery checks `engines/` beside the service, including up to two
subfolder levels (the archive root and optional Windows Extract All wrapper),
then the service's own folder. Direct files and all supported subfolders form
one selection scope for each engine family: a unique legacy alias wins;
otherwise one stable `engine-iso-X.Y.Z` or `engine-room-X.Y.Z` executable is
accepted for that family. Multiple matching aliases or stable
versions require selecting an explicit path on **Engines**. Community excludes
`engine-iso-pro-*`, non-executable files and other platforms' filenames. Discovery
does not follow file or directory symlinks. Each scope is bounded to 64 folders,
4096 entries and 64 candidates. Explicit configured paths remain supported.
For `PATH`, exact alias lookup comes first, followed by versioned discovery in
absolute folders in order. Prereleases require an explicit selection.

First-run discovery saves each installed family's selected concrete path. ISO
and room engines can coexist, with separate enable switches and version choices.
If the service first ran
before an engine was installed, extract it into `engines/` and restart; an empty
saved engine list is populated automatically. Existing configured entries,
including disabled or missing selected files, are preserved. A concrete absolute or
relative path, or an exact versioned filename, is never replaced by a different
installed version. Bare `engine-iso` and `engine-room` remain discovery aliases.
To upgrade,
select the new executable on the Engines page; an old legacy alias can otherwise
shadow a new versioned file. The displayed version comes from the running
engine's handshake, not its filename or the service version.

The **Engines** page scans installed engines when opened. Use **Refresh** after
adding another archive. Every discovered version appears under its engine type,
with its own toggle. Enabling one version disables the previously enabled
version of that type and interrupts its active calculations. ISO and room may
each have an enabled version. An engine file that is found but does not load is
shown with its reason. An engine type that is not installed is not an error: only
engines that were found are shown on the Overview and Engines pages and in
`GET /v1/engines`. If none are found, those pages say "No engines detected."

Detection includes prereleases and retains existing configured selections.
Duplicate real paths are combined; Community excludes Pro executables. Scans use
separate hello probes (four at a time, two seconds each, five seconds total,
up to 64 candidates). Filename versions remain hints until the engine reports its
actual version. There is no custom engine entry form or editable limits page. Clients submit calculations to their chosen engine's API route.

### Room engine

The service discovers `engine-room` / `engine-room-X.Y.Z` (with
`.exe` on Windows). Extract its runtime archive into the same `engines/`
folder, retaining any required libraries and license files beside its executable.
The archive root and optional Windows extraction wrapper are supported just as
for ISO. Restart a fresh installation, or use **Engines → Refresh** and enable
the room engine in an existing installation. Existing saved ISO selections and
disabled engines are preserved.

Clients select the room entry from `GET /v1/engines`, read its capability link,
and submit only to that entry's calculation link. The engine owns supported
geometry, bands, units, method, version and result interpretation; the service
passes its JSON and artifacts through unchanged. Room calculations run as local
jobs with the same progress, cancellation and error routes as ISO. Community
does not distribute jobs to farm nodes.

### Room Pro engine

The canonical Room Pro executable is `engine-room-pro` / `engine-room-pro-X.Y.Z`
(with `.exe` on Windows). Fresh installations use the service name `room-pro`.
Legacy `engine-room-fdtd` executables and versioned names remain supported in
that same Pro selection group; enabling a version disables other versions in
this group while ISO and geometric Room remain independent. An exact requested
alias takes precedence, then its compatibility alias, then a unique stable
version. Ambiguous installations require an explicit selection.

Existing configured names, paths and client HTTP links, including `room-fdtd`,
are preserved. Read each entry's actual engine identity and capability links;
filename recognition does not change an old engine's reported identity or saved
results. The compatible `acalc.room-fdtd.*` wire schemas and `hybrid-fdtd-rays`
method keep their existing names. Room Pro remains a local monolithic engine;
its Pro branding does not imply farm subdivision or a new retention guarantee.

Maintainers can rebuild both downloadable archives with `make package`
(also requires Python 3). See [release instructions](docs/RELEASING.md).

Open <http://127.0.0.1:8342> to see engine readiness and configure engines.
Set the Acalc QGIS plugin's service address to `http://127.0.0.1:8343` and
leave its API key empty. Both listeners accept only loopback addresses. The
service keeps jobs in memory, so download results before stopping it.

Optional startup settings can be provided in `acalc-engine.toml` beside the executable, or a file
selected with `--config PATH`. See the [sample configuration](config/acalc-engine.toml).
Engine selections and enablement are saved in `acalc-engine-data/settings.json`
beside the executable. Job retention and request limits are managed internally.
The overview shows the local API address under **Connection Settings**. The service rejects
settings with Pro keys or farm configuration so a Pro data directory cannot be
mistaken for a community one.

The [client API](docs/API.md) is compatible with the local QGIS client and
includes jobs, progress events, results and artifacts. This edition has no API
keys, farm coordination, or farm node routes. For network access, client keys,
and farm operation, use Acalc Engine Pro, which is distributed separately.
The editions use the same default ports, so run one at a time or configure
different ports.

## Verification

```sh
make build
make mock
go test -race ./...
go vet ./...
make check
```

## Contributions

Contributions are accepted under **GPL-3.0-only**, the same license as this
project. See [CONTRIBUTING.md](CONTRIBUTING.md) for the contribution terms.

## License

Copyright (C) 2026 Colorado Analytics. Acalc Engine Community is licensed
under [GPL-3.0-only](LICENSE). See [COPYRIGHT](COPYRIGHT) and the
[third-party notices](THIRD_PARTY_NOTICES.md). Engine plugins have their own
licenses.
