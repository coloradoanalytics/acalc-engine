# Acalc Engine Community 0.1.3

| Platform | Download |
| --- | --- |
| Linux x86-64 | [acalc-engine-0.1.3-linux-x86_64.tar.gz](https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases/0.1.3/acalc-engine-0.1.3-linux-x86_64.tar.gz) |
| Windows x86-64 | [acalc-engine-0.1.3-windows-x86_64.zip](https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases/0.1.3/acalc-engine-0.1.3-windows-x86_64.zip) |

Extract the service archive into a writable folder. Install the matching
[ISO engine](https://github.com/coloradoanalytics/engine-iso/tree/main/releases)
into the included `engines/` directory beside the service executable, keeping
the extracted archive folder and versioned executable names. Start the service and open <http://127.0.0.1:8342>.
QGIS connects to <http://127.0.0.1:8343> with no API key, on the same computer.
The **Engines** page scans automatically; use **Refresh** after installing
another version. Toggle an engine on or off, or choose a version in the dropdown
when several are detected. Version changes save immediately. The overview lists
the API address under **Connection Settings**.

Verify archive hashes with `sha256sum -c SHA256SUMS`, or PowerShell
`Get-FileHash .\acalc-engine-0.1.3-windows-x86_64.zip -Algorithm SHA256`.
[BUILD-INFO.json](https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases/0.1.3/BUILD-INFO.json) records source, binary and toolchain provenance;
Source file and runtime-input hashes identify the preserved executables when
only packaging changes. Source links follow the public `main` branch.
Each archive contains only the service executable, consolidated `LICENSES.txt`,
and a real empty `engines/` directory. Each installed family (ISO or room) is
selected independently on a fresh installation; choose a version on **Engines**
if several are installed. Install room engine runtime archives into `engines/`
in the same way, preserving their extracted folder and any required libraries.
Existing configured and disabled selections are preserved across restarts.
Configuration is optional; the service creates its data directory on first run.
API/protocol guides and the sample config remain in the repository.
Native Windows qualification is separate from cross-compilation/Wine.

See [all releases](../README.md) and [build/release instructions](../../docs/RELEASING.md).
