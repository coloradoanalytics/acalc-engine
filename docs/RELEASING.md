# Building releases

All downloads live under `releases/<version>/`. Start at the
[release index](../releases/README.md). Each version contains its install README,
`SHA256SUMS`, `BUILD-INFO.json`, and:

- `acalc-engine-<version>-linux-x86_64.tar.gz`
- `acalc-engine-<version>-windows-x86_64.zip`

The version comes from `const Version` in `util.go` and must be raw SemVer such
as `0.1.0` or `0.2.0-rc.1`, without a `v` prefix. Filenames, directory and metadata
use that same version. Archives contain exactly two files:
`acalc-engine` / `acalc-engine.exe` and consolidated `LICENSES.txt`, plus a real
empty `engines/` directory entry (no placeholder file). Extract a matching engine
archive into that directory and keep its archive root folder. Startup discovery
works independently of the current working directory.
The complete project/dependency license and attribution texts and corresponding
source URL are retained in that notice file. Configuration is optional: built-in
defaults work without a TOML file, and the service creates its data directory.
Install instructions, `BUILD-INFO.json`, checksums, API/protocol guides and sample
configuration stay outside the archives in the release directory or repository.
There are no duplicate latest binaries or symlinks. The index lists versions in
current first (highest stable, or highest prerelease when no stable version
exists), followed by other versions in descending SemVer order. Packaging
preserves every other version directory. Archive links go directly to raw files.

Requirements: Go >=1.26, Node >=22.17, npm, Git, Make and Python 3. Commit new
product files before release packaging so source hashes and revision links are
complete. Verify recorded source-file hashes against the source being distributed.

```sh
make test-package
make package
# Reuse dependencies installed by npm ci:
make package PACKAGE_ARGS=--skip-install
```

The packager checks/builds the production UI, then cross-compiles both service
executables with CGO disabled and GOAMD64=v1. It does not use `bin/` or local data.
`--output-dir /tmp/acalc-releases` changes the release root; the version directory
is always appended. `SOURCE_DATE_EPOCH` can fix package timestamps.

An existing version is validated without rebuilding when its input hashes,
archive/binary checksums and instructions match. Different inputs or corrupted
files fail without overwriting. Replacing the current version requires an
explicit opt-in:

```sh
python3 scripts/package.py --skip-install --replace
```

Prefer a new version for a new product release. `--replace` does not remove or
modify any other version directory. Review checksums/provenance before committing
the release files and index. Packaging does not commit, push or deploy.

## Reusing verified executables

Documentation/layout-only changes can preserve executable bytes:

```sh
python3 scripts/package.py --repack --replace
# Migrate an existing version or the former downloads layout:
python3 scripts/package.py --repack-from /path/to/verified-package-directory
```

Repacking compares all Go/UI runtime input hashes, verifies both existing binary
hashes, and refuses changed runtime inputs. It updates bundled instructions and
package provenance. Runtime source-file hashes identify preserved executables;
source links use the public main branch when no Git revision is recorded. Original build time, compiler information and
executable hashes remain intact. No numerical engine is rebuilt or bundled.

Before publication, verify `SHA256SUMS` and extracted archive layout. Test the
Linux service on temporary ports/data and the Windows service on Windows or Wine
when available. Cross-compilation and Wine do not establish native Windows
qualification. Keep the existing installed service and calculation engines
untouched during release checks.
