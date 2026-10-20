"""Release writer/guard checks; no Go, npm, network or running service required."""
import copy
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile
import tarfile

spec = importlib.util.spec_from_file_location("acalc_package", Path(__file__).with_name("package.py"))
package = importlib.util.module_from_spec(spec)
spec.loader.exec_module(package)


class Releases(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.source = self.root / "source"
        self.source.mkdir()
        self.releases = self.root / "releases"
        self.files = ("COPYRIGHT", "LICENSE", "THIRD_PARTY_NOTICES.md")
        for name in self.files:
            (self.source / name).write_text(name + " fixture\n")
        (self.source / "util.go").write_text('package engine\nconst Version = "0.1.0"\n')
        self.binaries = {"linux": b"Linux verified executable", "windows": b"Windows verified executable"}
        self.inputs = {"util.go": "runtime", "docs/guide.md": "docs"}
        self.info = {"version": "0.1.0", "source_commit": "original-binary-source",
                     "source_tree_sha256": "original-tree", "source_input_sha256": self.inputs,
                     "built_at_utc": "2026-10-20T00:00:00+00:00",
                     "binaries": {p: {"sha256": package.sha(data), "name": package.PLATFORMS[p]}
                                  for p, data in self.binaries.items()}}
        self.epoch = 1792454400
        for name, value in [("ROOT", self.source), ("LICENSE_FILES", self.files)]:
            mocker = patch.object(package, name, value)
            mocker.start()
            self.addCleanup(mocker.stop)

    def write(self, info=None, binaries=None, directory=None, replace=False):
        package.write_packages(info or self.info, binaries or self.binaries,
                               self.epoch, directory or self.releases, replace)

    def snapshot(self, root=None):
        root = root or self.releases
        return {str(p.relative_to(root)): p.read_bytes() for p in root.rglob("*") if p.is_file()}

    def test_version_paths(self):
        self.assertEqual(package.release_version(), "0.1.0")
        for version in ["0.1.0", "2.0.0-rc.1+build.3", "0.0.0", "12.3.4"]:
            self.assertEqual(package.validate_version(version), version)
        for version in ["../escape", "/tmp/escape", "v0.1.0", "0.1", "0.01.0", "0.1.0/other", "0.1.0-00", "0.1.0-..", "", None]:
            with self.subTest(version=version), self.assertRaises(ValueError):
                package.validate_version(version)
        self.releases.mkdir()
        (self.releases / "0.1.0").symlink_to(self.source, target_is_directory=True)
        with self.assertRaises(ValueError):
            package.release_path(self.releases, "0.1.0")

    def test_layout_checksums_provenance_and_determinism(self):
        self.write()
        release = self.releases / "0.1.0"
        expected = {"README.md", "BUILD-INFO.json", "SHA256SUMS"} | {
            package.archive_name("0.1.0", p) for p in package.PLATFORMS}
        self.assertEqual({p.name for p in release.iterdir()}, expected)
        for line in (release / "SHA256SUMS").read_text().splitlines():
            digest, name = line.split()
            self.assertEqual(package.sha((release / name).read_bytes()), digest)
        for platform in package.PLATFORMS:
            path = release / package.archive_name("0.1.0", platform)
            self.assertEqual(package.read_binary(path, platform), self.binaries[platform])
            if platform == "linux":
                with tarfile.open(path) as archive:
                    names = [n.rstrip("/") for n in archive.getnames()]
                    self.assertTrue(archive.getmember("engines").isdir())
                    notices = archive.extractfile("LICENSES.txt").read()
                    self.assertEqual(archive.getmember("acalc-engine").mode, 0o755)
            else:
                with zipfile.ZipFile(path) as archive:
                    names = [n.rstrip("/") for n in archive.namelist()]
                    self.assertTrue(archive.getinfo("engines/").is_dir())
                    notices = archive.read("LICENSES.txt")
            self.assertEqual(set(names), {package.PLATFORMS[platform], "LICENSES.txt", "engines"})
            self.assertEqual(len(names), 3)
            for name in self.files:
                self.assertIn((self.source / name).read_bytes(), notices)
            self.assertIn(b"https://github.com/coloradoanalytics/acalc-engine/tree/original-binary-source", notices)
            external = json.loads((release / "BUILD-INFO.json").read_text())
            self.assertEqual(external["licenses_sha256"], package.sha(notices))
            self.assertEqual({n.rstrip("/") for n in external["archive_files"][platform]}, set(names))
        self.write(directory=self.root / "another")
        self.assertEqual(self.snapshot(), self.snapshot(self.root / "another"))
        self.assertIn(package.RELEASE_URL + "/0.1.0/" + package.archive_name("0.1.0", "linux"), (release / "README.md").read_text())

    def test_identical_noop_and_explicit_overwrite_preserve_other_versions(self):
        previous = copy.deepcopy(self.info)
        previous["version"] = "0.0.9"
        self.write(info=previous)
        old = self.snapshot()
        self.write()
        before = self.snapshot()
        times = {p: p.stat().st_mtime_ns for p in self.releases.rglob("*") if p.is_file()}
        self.write()
        self.assertEqual(before, self.snapshot())
        self.assertEqual(times, {p: p.stat().st_mtime_ns for p in times})
        changed = {**self.binaries, "linux": b"different executable"}
        with self.assertRaisesRegex(ValueError, "--replace"):
            self.write(binaries=changed)
        self.assertEqual(before, self.snapshot())
        self.write(binaries=changed, replace=True)
        for name, data in old.items():
            if name.startswith("0.0.9/"):
                self.assertEqual(self.snapshot()[name], data)
        index = (self.releases / "README.md").read_text()
        self.assertLess(index.index("0.1.0 (current)"), index.index("0.0.9"))

    def test_index_prefers_highest_stable_then_highest_prerelease(self):
        for version in ["0.2.0-rc.2", "0.2.0-rc.10"]:
            info = copy.deepcopy(self.info)
            info["version"] = version
            self.write(info=info)
        index = (self.releases / "README.md").read_text()
        self.assertLess(index.index("0.2.0-rc.10 (current)"), index.index("0.2.0-rc.2"))
        self.write()
        index = (self.releases / "README.md").read_text()
        self.assertLess(index.index("0.1.0 (current)"), index.index("0.2.0-rc.10"))
        self.assertIn(package.RELEASE_URL + "/0.1.0/" + package.archive_name("0.1.0", "linux"), index)

    def test_validate_existing_and_fail_closed_on_changed_or_corrupt_release(self):
        self.write()
        before = self.snapshot()
        package.existing_release(self.releases, "0.1.0", self.inputs)
        self.assertEqual(before, self.snapshot())
        with self.assertRaisesRegex(ValueError, "inputs differ"):
            package.existing_release(self.releases, "0.1.0", {"util.go": "changed"})
        archive = self.releases / "0.1.0" / package.archive_name("0.1.0", "linux")
        archive.write_bytes(b"broken")
        with self.assertRaisesRegex(ValueError, "checksum mismatch"):
            package.existing_release(self.releases, "0.1.0", self.inputs)

    def test_cli_validates_without_building_and_rejects_changed_inputs_before_build(self):
        self.write()
        before = self.snapshot()
        with patch("sys.argv", ["package.py", "--output-dir", str(self.releases)]), \
             patch.object(package, "input_hashes", return_value=self.inputs), \
             patch.object(package, "run") as build:
            package.main()
            build.assert_not_called()
        self.assertEqual(before, self.snapshot())
        with patch("sys.argv", ["package.py", "--output-dir", str(self.releases)]), \
             patch.object(package, "input_hashes", return_value={"util.go": "changed"}), \
             patch.object(package, "run") as build, self.assertRaisesRegex(ValueError, "--replace"):
            package.main()
            build.assert_not_called()
        self.assertEqual(before, self.snapshot())

    def test_repack_preserves_binary_origin_and_rejects_runtime_changes(self):
        self.write()
        target = self.root / "repacked"
        current = {**self.inputs, "docs/guide.md": "new instructions"}
        with patch.object(package, "input_hashes", return_value=current), \
             patch.object(package, "output", return_value="new-package-source"):
            package.repack(self.releases / "0.1.0", target, "0.1.0", self.epoch)
        info = json.loads((target / "0.1.0/BUILD-INFO.json").read_text())
        self.assertEqual(info["binary_source_commit"], self.info["source_commit"])
        self.assertEqual(info["binary_source_tree_sha256"], self.info["source_tree_sha256"])
        self.assertEqual(info["built_at_utc"], self.info["built_at_utc"])
        for platform in package.PLATFORMS:
            self.assertEqual(package.read_binary(target / "0.1.0" / package.archive_name("0.1.0", platform), platform), self.binaries[platform])
        before = self.snapshot(target)
        with patch.object(package, "input_hashes", return_value={"util.go": "new runtime"}), \
             self.assertRaisesRegex(SystemExit, "Runtime source inputs changed"):
            package.repack(target / "0.1.0", target, "0.1.0", self.epoch, True)
        self.assertEqual(before, self.snapshot(target))

    def test_hash_only_snapshot_and_future_repack(self):
        info = copy.deepcopy(self.info)
        info.pop("source_commit")
        info["source_url"] = "https://github.com/coloradoanalytics/acalc-engine/tree/main"
        info["binary_runtime_input_sha256"] = package.runtime_inputs(self.inputs)
        self.write(info=info)
        release = self.releases / "0.1.0"
        with zipfile.ZipFile(release / package.archive_name("0.1.0", "windows")) as archive:
            notices = archive.read("LICENSES.txt")
        self.assertIn(info["source_url"].encode(), notices)
        self.assertNotIn(b"original-binary-source", notices)
        target = self.root / "next-package"
        with patch.object(package, "input_hashes", return_value=self.inputs), \
             patch.object(package, "output", return_value="new-public-packaging-source"):
            package.repack(release, target, "0.1.0", self.epoch)
        repacked = json.loads((target / "0.1.0/BUILD-INFO.json").read_text())
        self.assertNotIn("binary_source_commit", repacked)
        self.assertEqual(repacked["binary_runtime_input_sha256"], info["binary_runtime_input_sha256"])
        self.assertEqual(package.read_binary(target / "0.1.0" / package.archive_name("0.1.0", "linux"), "linux"), self.binaries["linux"])

    def test_legacy_migration_verifies_binary_hashes(self):
        self.write()
        source = self.releases / "0.1.0"
        for platform in package.PLATFORMS:
            suffix = "tar.gz" if platform == "linux" else "zip"
            (source / package.archive_name("0.1.0", platform)).rename(source / f"acalc-engine-{platform}-x86_64.{suffix}")
        target = self.root / "migration"
        with patch.object(package, "input_hashes", return_value=self.inputs), \
             patch.object(package, "output", return_value="reviewed-source"):
            package.repack(source, target, "0.1.0", self.epoch)
        for platform in package.PLATFORMS:
            self.assertEqual(package.read_binary(target / "0.1.0" / package.archive_name("0.1.0", platform), platform), self.binaries[platform])
        info = json.loads((source / "BUILD-INFO.json").read_text())
        info["binaries"]["linux"]["sha256"] = "wrong"
        (source / "BUILD-INFO.json").write_text(json.dumps(info))
        with patch.object(package, "input_hashes", return_value=self.inputs), \
             self.assertRaisesRegex(SystemExit, "differs from provenance"):
            package.repack(source, self.root / "rejected", "0.1.0", self.epoch)
        self.assertFalse((self.root / "rejected").exists())


if __name__ == "__main__":
    unittest.main()
