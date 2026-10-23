#!/usr/bin/env python3
"""Build allowlisted Linux/Windows community archives with the production UI."""

import argparse
import datetime as dt
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import time
import zipfile

ROOT = Path(__file__).resolve().parents[1]
PLATFORMS = {"linux": "acalc-engine", "windows": "acalc-engine.exe"}
BUILD_FLAGS = ["-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w"]
PRODUCT = "acalc-engine"
RELEASE_URL = "https://github.com/coloradoanalytics/acalc-engine/raw/refs/heads/main/releases"
NUMBER = r"(?:0|[1-9][0-9]*)"
PRE_ID = r"(?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
SEMVER = re.compile(rf"{NUMBER}\.{NUMBER}\.{NUMBER}(?:-{PRE_ID}(?:\.{PRE_ID})*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?")
LICENSE_FILES = (
    "COPYRIGHT", "LICENSE", "THIRD_PARTY_NOTICES.md",
    "ui/shared/THIRD_PARTY_NOTICES.md", "ui/shared/LICENSE.shadcn-svelte.md",
)


def run(args, **kwargs):
    print("+", " ".join(map(str, args)), flush=True)
    subprocess.run(args, cwd=ROOT, check=True, **kwargs)


def output(args):
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def sha(data):
    return hashlib.sha256(data).hexdigest()


def validate_version(version):
    if not isinstance(version, str) or SEMVER.fullmatch(version) is None:
        raise ValueError(f"Invalid release version: {version!r}; use raw SemVer without a v prefix")
    return version


def release_version():
    match = re.search(r'^const Version = "([^"]+)"$', (ROOT / "util.go").read_text(), re.MULTILINE)
    if not match:
        raise ValueError("Cannot read service Version from util.go")
    return validate_version(match[1])


def archive_name(version, platform):
    validate_version(version)
    suffix = "tar.gz" if platform == "linux" else "zip"
    return f"{PRODUCT}-{version}-{platform}-x86_64.{suffix}"


def release_path(directory, version):
    destination = directory / validate_version(version)
    if destination.is_symlink():
        raise ValueError(f"Release directory must not be a symlink: {destination}")
    return destination


def release_readme(version):
    return f"""# Acalc Engine Community {version}

| Platform | Download |
| --- | --- |
| Linux x86-64 | [{archive_name(version, 'linux')}]({RELEASE_URL}/{version}/{archive_name(version, 'linux')}) |
| Windows x86-64 | [{archive_name(version, 'windows')}]({RELEASE_URL}/{version}/{archive_name(version, 'windows')}) |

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
`Get-FileHash .\\{archive_name(version, 'windows')} -Algorithm SHA256`.
[BUILD-INFO.json]({RELEASE_URL}/{version}/BUILD-INFO.json) records source, binary and toolchain provenance;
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
"""


def version_order(version):
    core = version.split("+", 1)[0]
    number, _, pre = core.partition("-")
    identifiers = tuple((0, int(p)) if p.isdigit() else (1, p) for p in pre.split(".")) if pre else ()
    return (*map(int, number.split(".")), not pre, identifiers, version)


def write_index(directory):
    versions = sorted((p.name for p in directory.iterdir()
                       if p.is_dir() and not p.is_symlink() and SEMVER.fullmatch(p.name)
                       and (p / "BUILD-INFO.json").is_file()), key=version_order, reverse=True)
    current = next((v for v in versions if version_order(v)[3]), versions[0] if versions else None)
    if current is not None:
        versions = [current] + [v for v in versions if v != current]
    rows = []
    for i, version in enumerate(versions):
        label = f"{version} (current)" if i == 0 else version
        rows.append(f"| [{label}]({version}/README.md) | "
                    f"[Linux x86-64]({RELEASE_URL}/{version}/{archive_name(version, 'linux')}) | "
                    f"[Windows x86-64]({RELEASE_URL}/{version}/{archive_name(version, 'windows')}) | "
                    f"[SHA256SUMS]({RELEASE_URL}/{version}/SHA256SUMS) · [BUILD-INFO.json]({RELEASE_URL}/{version}/BUILD-INFO.json) |")
    content = "# Acalc Engine Community releases\n\n" + \
        "Download the service for your computer and a matching [ISO engine](https://github.com/coloradoanalytics/engine-iso/tree/main/releases).\n\n" + \
        "| Version | Linux | Windows | Verification |\n| --- | --- | --- | --- |\n" + "\n".join(rows) + \
        "\n\nCurrent is the highest stable version, or highest prerelease if no stable release exists. There is no duplicate latest binary.\n\n[Build and release instructions](../docs/RELEASING.md).\n"
    path = directory / "README.md"
    if not path.exists() or path.read_text() != content:
        path.write_text(content)


def input_hashes():
    files = subprocess.check_output(
        ["git", "ls-files", "-z"], cwd=ROOT
    ).decode().split("\0")
    # Only versioned product inputs belong in public provenance. Untracked
    # workstation files and operational context must never be inventoried.
    return {
        name: sha((ROOT / name).read_bytes()) for name in sorted(set(files))
        if name and name not in {"AGENTS.md", "CLAUDE.md", "CLAUDE.local.md"}
        and not name.startswith(("downloads/", "releases/"))
        and (ROOT / name).is_file()
    }


def tar_archive(path, entries, epoch):
    with path.open("wb") as raw, gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=epoch) as gz:
        with tarfile.open(fileobj=gz, mode="w", format=tarfile.USTAR_FORMAT) as archive:
            for name, (data, executable) in sorted(entries.items()):
                info = tarfile.TarInfo(name)
                info.size, info.mtime = len(data), epoch
                info.mode = 0o755 if executable or name.endswith("/") else 0o644
                if name.endswith("/"):
                    info.type = tarfile.DIRTYPE
                archive.addfile(info, None if name.endswith("/") else io.BytesIO(data))


def zip_archive(path, entries, epoch):
    stamp = time.gmtime(max(315532800, epoch))[:6]  # ZIP begins in 1980.
    with zipfile.ZipFile(path, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for name, (data, executable) in sorted(entries.items()):
            info = zipfile.ZipInfo(name, stamp)
            info.create_system = 3
            info.external_attr = ((0o40755 if name.endswith("/") else 0o100755 if executable else 0o100644) << 16) | (0x10 if name.endswith("/") else 0)
            archive.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)


def license_bundle(info):
    source = "https://github.com/coloradoanalytics/acalc-engine"
    revision = info.get("binary_source_commit", info.get("source_commit", "main"))
    source_url = info.get("source_url", f"{source}/tree/{revision}")
    header = ("Acalc Engine Community - license and copyright notices\n\n"
              f"Corresponding source: {source_url}\n"
              "Source filenames below identify sections in this consolidated file.\n")
    if info.get("binary_runtime_tree_sha256"):
        header += f"Runtime source SHA-256: {info['binary_runtime_tree_sha256']}\n"
    return header.encode() + b"".join(
        f"\n\n===== {name} =====\n".encode() + (ROOT / name).read_bytes()
        for name in LICENSE_FILES)


def write_packages(info, binaries, epoch, directory, replace=False):
    version = validate_version(info["version"])
    destination = release_path(directory, version)
    notices = license_bundle(info)
    info = {**info, "licenses_sha256": sha(notices),
            "archive_files": {p: [exe, "LICENSES.txt", "engines/"] for p, exe in PLATFORMS.items()}}
    provenance = (json.dumps(info, indent=2, sort_keys=True) + "\n").encode()
    with tempfile.TemporaryDirectory(prefix="acalc-archives-") as work:
        archives = []
        for platform, executable in PLATFORMS.items():
            entries = {executable: (binaries[platform], True), "LICENSES.txt": (notices, False), "engines/": (b"", False)}
            archive = Path(work) / archive_name(version, platform)
            (tar_archive if platform == "linux" else zip_archive)(archive, entries, epoch)
            archives.append(archive)
        sums = "".join(f"{sha(p.read_bytes())}  {p.name}\n" for p in archives)
        files = {p.name: p.read_bytes() for p in archives}
        files.update({"BUILD-INFO.json": provenance, "SHA256SUMS": sums.encode(),
                      "README.md": release_readme(version).encode()})
        if destination.exists() and not replace:
            if all((destination / name).is_file() and (destination / name).read_bytes() == data
                   for name, data in files.items()):
                write_index(directory)
                print(f"Existing release {version} is identical; no files replaced")
                return
            raise ValueError(f"Release {version} exists and differs; use --replace explicitly")
        destination.mkdir(parents=True, exist_ok=True)
        if any((destination / name).is_symlink() for name in files):
            raise ValueError("Release files must not be symlinks")
        for name, data in files.items():
            (destination / name).write_bytes(data)
        write_index(directory)
        print(sums, end="")


def runtime_inputs(inputs):
    return {name: digest for name, digest in inputs.items()
            if name.endswith(".go") or name.startswith("ui/") or name in {"go.mod", "go.sum", "go.work"}}


def existing_release(directory, version, inputs):
    """Validate a same-input release without rebuilding or changing timestamps."""
    destination = release_path(directory, version)
    info = json.loads((destination / "BUILD-INFO.json").read_text())
    if info.get("version") != version or info["source_input_sha256"] != inputs:
        raise ValueError(f"Release {version} inputs differ; use --replace explicitly")
    expected = {archive_name(version, p) for p in PLATFORMS}
    hashes = {}
    for line in (destination / "SHA256SUMS").read_text().splitlines():
        digest, name = line.split()
        if name not in expected or name in hashes:
            raise ValueError("Unexpected or duplicate release checksum entry")
        hashes[name] = digest
    if set(hashes) != expected:
        raise ValueError("Release checksums are incomplete")
    for platform in PLATFORMS:
        path = destination / archive_name(version, platform)
        if path.is_symlink() or sha(path.read_bytes()) != hashes[path.name]:
            raise ValueError(f"Release checksum mismatch: {path}")
        if sha(read_binary(path, platform)) != info["binaries"][platform]["sha256"]:
            raise ValueError(f"Release binary mismatch: {platform}")
        if platform == "linux":
            with tarfile.open(path) as archive:
                names = [n.rstrip("/") for n in archive.getnames()]
                if not archive.getmember("engines").isdir():
                    raise ValueError("engines must be an empty directory")
                notices = archive.extractfile("LICENSES.txt").read()
        else:
            with zipfile.ZipFile(path) as archive:
                names = [n.rstrip("/") for n in archive.namelist()]
                if not archive.getinfo("engines/").is_dir():
                    raise ValueError("engines must be an empty directory")
                notices = archive.read("LICENSES.txt")
        if len(names) != 3 or set(names) != {PLATFORMS[platform], "LICENSES.txt", "engines"}:
            raise ValueError(f"Unexpected runtime archive payload: {platform}")
        if sha(notices) != info.get("licenses_sha256") or notices != license_bundle(info):
            raise ValueError(f"License notices differ: {platform}; use --replace explicitly")
    if (destination / "README.md").read_text() != release_readme(version):
        raise ValueError(f"Release {version} instructions differ; use --replace explicitly")
    write_index(directory)
    print(f"Validated existing release {version}; no files replaced")


def read_binary(path, platform):
    if platform == "linux":
        with tarfile.open(path) as archive:
            return archive.extractfile(PLATFORMS[platform]).read()
    with zipfile.ZipFile(path) as archive:
        return archive.read(PLATFORMS[platform])


def repack(source, directory, version, epoch, replace=False):
    """Refresh package documentation/provenance while keeping verified binaries."""
    info = json.loads((source / "BUILD-INFO.json").read_text())
    inputs = input_hashes()
    if runtime_inputs(inputs) != runtime_inputs(info["source_input_sha256"]):
        raise SystemExit("Runtime source inputs changed; rebuild instead of repacking")
    binaries = {}
    for platform in PLATFORMS:
        path = source / archive_name(version, platform)
        if not path.is_file():
            suffix = "tar.gz" if platform == "linux" else "zip"
            path = source / f"acalc-engine-{platform}-x86_64.{suffix}"
        binaries[platform] = read_binary(path, platform)
    for platform, binary in binaries.items():
        if sha(binary) != info["binaries"][platform]["sha256"]:
            raise SystemExit(f"Existing {platform} binary differs from provenance")
    info.pop("source_changes", None)
    if "source_commit" in info:
        info.setdefault("binary_source_commit", info["source_commit"])
        info.setdefault("binary_source_tree_sha256", info["source_tree_sha256"])
    info.update(source_commit=output(["git", "rev-parse", "HEAD"]),
                source_input_sha256=inputs,
                source_tree_sha256=sha(json.dumps(inputs, sort_keys=True).encode()),
                packaged_at_utc=dt.datetime.fromtimestamp(epoch, dt.timezone.utc).isoformat())
    info["version"] = version
    info["artifacts"] = {p: {"filename": archive_name(version, p)} for p in PLATFORMS}
    write_packages(info, binaries, epoch, directory, replace)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--skip-install", action="store_true", help="use dependencies previously installed by npm ci")
    parser.add_argument("--output-dir", type=Path, default=ROOT / "releases", help="release root; outputs go into its <version>/ subdirectory")
    parser.add_argument("--replace", action="store_true", help="explicitly replace this version; other version directories are untouched")
    parser.add_argument("--repack", action="store_true",
                        help="refresh docs/provenance in existing archives without rebuilding unchanged runtime inputs")
    parser.add_argument("--repack-from", type=Path, help="reuse verified binaries from a prior version directory or legacy downloads directory")
    args = parser.parse_args()
    go = os.environ.get("GO", "go")
    version = release_version()
    destination = release_path(args.output_dir, version)
    if destination.exists() and not args.replace:
        existing_release(args.output_dir, version, input_hashes())
        return
    epoch = int(os.environ.get("SOURCE_DATE_EPOCH", str(int(time.time()))))
    if args.repack or args.repack_from:
        repack(args.repack_from or destination, args.output_dir, version, epoch, args.replace)
        return
    if not args.skip_install:
        run(["npm", "--prefix", "ui", "ci"])
    run(["npm", "--prefix", "ui", "run", "check"])
    run(["npm", "--prefix", "ui", "run", "build"])
    ui_root = ROOT / "ui/build"
    if not (ui_root / "index.html").is_file() or not list(ui_root.rglob("*.js")):
        raise SystemExit("Production UI build is missing its shell or JavaScript assets")
    inputs = input_hashes()
    info = {
        "service": "acalc-engine", "edition": "community",
        "version": version,
        "artifacts": {p: {"filename": archive_name(version, p)} for p in PLATFORMS},
        "built_at_utc": dt.datetime.fromtimestamp(epoch, dt.timezone.utc).isoformat(),
        "source_repository": "https://github.com/coloradoanalytics/acalc-engine",
        "source_commit": output(["git", "rev-parse", "HEAD"]),
        "source_input_sha256": inputs,
        "source_tree_sha256": sha(json.dumps(inputs, sort_keys=True).encode()),
        "toolchains": {"go": output([go, "version"]), "node": output(["node", "--version"]),
                       "npm": output(["npm", "--version"]), "python": output(["python3", "--version"])},
        "build_flags": BUILD_FLAGS,
        "build_environment": {"CGO_ENABLED": "0", "GOARCH": "amd64", "GOAMD64": "v1", "GOTOOLCHAIN": "local"},
        "ui_sha256": {p.relative_to(ui_root).as_posix(): sha(p.read_bytes())
                      for p in sorted(ui_root.rglob("*")) if p.is_file()},
        "binaries": {},
    }
    with tempfile.TemporaryDirectory(prefix="acalc-package-") as work:
        work = Path(work)
        for platform, name in PLATFORMS.items():
            binary = work / platform / name
            binary.parent.mkdir()
            env = {**os.environ, **info["build_environment"], "GOOS": platform}
            run([go, "build", *BUILD_FLAGS, "-o", str(binary), "./cmd/acalc-engine"], env=env)
            info["binaries"][platform] = {"name": name, "sha256": sha(binary.read_bytes()), "bytes": binary.stat().st_size}
        # Detect source races instead of labeling binaries with a later tree.
        if inputs != input_hashes():
            raise SystemExit("Source inputs changed during packaging; rebuild from a stable checkout")
        binaries = {platform: (work / platform / name).read_bytes() for platform, name in PLATFORMS.items()}
        write_packages(info, binaries, epoch, args.output_dir, args.replace)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, KeyError, json.JSONDecodeError) as exc:
        raise SystemExit(str(exc)) from exc
