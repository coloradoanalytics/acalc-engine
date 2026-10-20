#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Colorado Analytics
"""Build the ISO/TR 17534-3 example projects with their published reference levels.

Copies the 19 reviewed full-standard Acalc models (pinned by
../engine-iso/tests/fixtures/iso17534/provenance.json), upgrades them through the current
acalc-qgis ModelStore and adds one Measurement layer per case holding the
report's published 1996 reference levels at receiver R:

- "published dBA total": only broadband_a_db, set to the exact published total.
  The octave columns stay empty so the plugin keeps the published value.
- "published unweighted octaves; dBA derived": the published unweighted
  octave levels; the plugin derives its dBA from these rounded bands.
  T19 publishes only A-weighted bands, so its octave object holds those bands
  minus the plugin's A corrections and is labelled as converted.

No calculated results are added. Run with QGIS's Python and acalc-qgis on
PYTHONPATH; existing output is never replaced. --verify checks a built
directory after relocating a copy of it.
"""

import argparse
import hashlib
import io
import json
import math
import os
from pathlib import Path
import re
import shutil
import sqlite3
import sys
import tempfile
import zipfile

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")

from qgis.core import Qgis, QgsApplication, QgsFeature, QgsProject

from acalc.api_model import prepare_calculation
from acalc.layers import geometry_from_rows, load_layer, validate_layer
from acalc.measurement import A_WEIGHTING_DB, MEASUREMENT_FIELDS
from acalc.schema import LAYER_TYPES, SCHEMA_VERSION, definition, new_id
from acalc.storage import ModelStore


CASES = [f"T{i:02}" for i in range(1, 20)]
LAYER_NAME = "Published reference levels · ISO/TR 17534-3 (1996 method)"
TOTAL_NAME = "published dBA total (1996)"
OCTAVE_NAME = "published unweighted octaves; dBA derived"
CONVERTED_NAME = "converted unweighted octaves from published dBA bands; dBA derived"
SAVE_USER = re.compile(r'\s(saveUser|saveUserFull|saveDateTime)="[^"]*"')


def public_metadata(value):
    """Keep standards identities and hashes, excluding local acquisition metadata."""
    if isinstance(value, dict):
        return {key: public_metadata(item) for key, item in value.items()
                if key not in {"local_path", "retrieved_on"}}
    if isinstance(value, list):
        return [public_metadata(item) for item in value]
    if isinstance(value, str):
        return value.replace("ISO/TR 17534-3:2015 full user-supplied report", "ISO/TR 17534-3:2015").replace(
            "The licensed report is an unchanged local source.", "Inputs are taken from the report as published.")
    return value


def sanitize_model_metadata(path, reference_hash=None):
    """Scrub model provenance, then remove obsolete bytes without changing model rows."""
    connection = sqlite3.connect(path)
    try:
        # Distribute a self-contained database, without WAL/shared-memory files.
        connection.execute("PRAGMA journal_mode=DELETE")
        connection.execute("PRAGMA secure_delete=ON")
        description, metadata = connection.execute(
            "SELECT description, metadata_json FROM acalc_project WHERE singleton=1").fetchone()
        cleaned = (public_metadata(description), json.dumps(public_metadata(json.loads(metadata))))
        if cleaned != (description, metadata):
            connection.execute("UPDATE acalc_project SET description=?, metadata_json=? WHERE singleton=1", cleaned)
        for row_id, spectrum in connection.execute("SELECT rowid, spectrum_json FROM acalc_spectra").fetchall():
            cleaned_spectrum = json.dumps(public_metadata(json.loads(spectrum)))
            if cleaned_spectrum != spectrum:
                connection.execute("UPDATE acalc_spectra SET spectrum_json=? WHERE rowid=?",
                                   (cleaned_spectrum, row_id))
        if reference_hash:
            connection.execute("UPDATE iso_current_reference_results SET reference_sha256=? WHERE reference_sha256!=?",
                               (reference_hash, reference_hash))
        connection.commit()
        connection.execute("VACUUM")
    finally:
        connection.close()


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def reference_octaves(reference):
    """Unweighted octave levels for the Measurement, and whether they were converted."""
    if "octave_levels_db" in reference:
        return list(reference["octave_levels_db"]), False
    return [round(v - a, 10) for v, a in zip(reference["a_weighted_octave_levels_db"], A_WEIGHTING_DB)], True


def notes(case_id, reference, fixture, converted, total):
    text = [
        f"ISO/TR 17534-3:2015 {case_id}, Table {reference['table']}: published reference result at receiver R.",
        f"Reference method {fixture['reference_method']}; Acalc calculates {fixture['calculation_method']}. "
        "Edition differences are expected; this is a manual comparison aid, not a pass/fail test or conformity claim.",
        f"Published tolerance ±{reference['tolerance_db']} dB applies to the 1996 method.",
    ]
    if total:
        text.append("Exact published dBA total; octave bands are left empty so it is not replaced by a sum of rounded bands.")
    elif converted:
        text.append("The report publishes only A-weighted bands for this case. These unweighted bands are the published "
                    "A-weighted bands minus the A corrections (-26.2, -16.1, -8.6, -3.2, 0, 1.2, 1.0, -1.1 dB); "
                    "they are not printed in the report.")
    else:
        text.append("Published unweighted octave levels. The dBA shown is derived from these rounded bands "
                    "and can differ slightly from the published total.")
    text.append("Original reference: " + json.dumps(reference, sort_keys=True))
    return "\n".join(text)


def add_reference_measurements(store, case, fixture):
    """Add the paired published-total and octave Measurements at receiver R."""
    position = case.get("receiver_position", fixture["common"]["receiver"])
    xyzm = tuple(position[k] for k in ("x_m", "y_m", "ground_z_m", "height_m"))
    reference = case["reference"]
    bands, converted = reference_octaves(reference)
    record = store.add_layer("measurement", LAYER_NAME)
    layer = load_layer(store, record)
    assert layer.startEditing()
    for name, values, total in (
        (TOTAL_NAME, {"broadband_a_db": reference["broadband_a_db"]}, True),
        (CONVERTED_NAME if converted else OCTAVE_NAME, dict(zip(MEASUREMENT_FIELDS, bands)), False),
    ):
        feature = QgsFeature(layer.fields())
        feature["object_id"] = new_id()
        feature["name"] = f"{case['case_id']} R - {name}"
        feature["enabled"] = 1
        feature["ground_mode"] = "per_point"
        feature["notes"] = notes(case["case_id"], reference, fixture, converted, total)
        for key, value in values.items():
            feature[key] = value
        feature.setGeometry(geometry_from_rows([(0, *xyzm)], LAYER_TYPES["measurement"]))
        assert layer.addFeature(feature)
    assert layer.commitChanges(), layer.commitErrors()
    return record, layer


def strip_save_user(qgz, reference_hash=None):
    """Remove local saving/creation metadata and acquisition notes from a .qgz."""
    with zipfile.ZipFile(qgz) as source:
        entries = [(info, source.read(info)) for info in source.infolist()]
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as target:
        for info, data in entries:
            if info.filename.endswith(".qgs"):
                text = public_metadata(SAVE_USER.sub("", data.decode("utf-8")))
                # Project creation dates describe the author's local workflow.
                text = re.sub(r'<date\s+type="Created"[^>]*/>', "", text)
                text = re.sub(r"<creation>[^<]*</creation>", "<creation/>", text)
                if reference_hash:
                    text = re.sub(r"(<iso17534_current_reference_sha256[^>]*>)[0-9a-f]{64}(</iso17534_current_reference_sha256>)",
                                  lambda match: match[1] + reference_hash + match[2], text)
                data = text.encode("utf-8")
            target.writestr(info, data)
    Path(qgz).write_bytes(buffer.getvalue())


def build_case(stage, case, fixture, reference_hash):
    case_id = case["case_id"]
    store = ModelStore.open(stage / f"{case_id}.gpkg")
    project = QgsProject()
    try:
        assert project.read(str(stage / f"{case_id}.qgz")), case_id
        project.setFilePathStorage(Qgis.FilePathType.Relative)
        project_id = store.metadata()["project_id"]
        group = next(g for g in project.layerTreeRoot().children()
                     if g.customProperty("acalc/project_id") == project_id)
        record, layer = add_reference_measurements(store, case, fixture)
        layer.setCustomProperty("acalc/project_path", f"./{case_id}.gpkg")
        project.addMapLayer(layer, False)
        group.insertLayer(2, layer)
        variants = store.variants()
        assert len(variants) == 1, case_id
        variant = variants[0]
        store.save_variant(variant["variant_id"], variant["name"],
                           definition(variant["definition"]["layer_ids"] + [record["layer_id"]]))
        metadata = project.metadata()
        metadata.setAuthor("Colorado Analytics")
        project.setMetadata(metadata)
        project.writeEntry("acalc", "model_path", project.pathResolver().writePath(store.path))
        assert project.write(), case_id
    finally:
        project.clear()
    strip_save_user(stage / f"{case_id}.qgz", reference_hash)
    sanitize_model_metadata(stage / f"{case_id}.gpkg", reference_hash)


def build(args):
    fixture = json.loads(args.fixture.read_text())
    provenance = json.loads(args.provenance.read_text())
    reference_hash = sha256(args.fixture.parent / "2024-acceptance-reference.json")
    assert [c["case_id"] for c in fixture["cases"]] == CASES
    assert sha256(args.fixture) == provenance["source_fixture_sha256"], "fixture does not match provenance"
    pinned = {c["case_id"]: c for c in provenance["cases"]}
    output = args.output.resolve()
    if os.path.lexists(output):
        sys.exit(f"Output already exists; refusing to overwrite: {output}")
    sources = []
    for case_id in CASES:
        for ext, key in (("gpkg", "model_sha256"), ("qgz", "project_sha256")):
            path = args.source_models / f"{case_id}.{ext}"
            digest = sha256(path)
            assert digest == pinned[case_id][key], f"{path} does not match provenance {key}"
            sources.append((path, digest))
    with tempfile.TemporaryDirectory(prefix=".iso17534-", dir=output.parent) as temporary:
        stage = Path(temporary) / output.name
        stage.mkdir()
        for path, _ in sources:
            shutil.copy2(path, stage / path.name)
        for case in fixture["cases"]:
            build_case(stage, case, fixture, reference_hash)
        # Upgraded source-model backups are not part of the public examples.
        for backup in stage.glob("*.schema-*-backup-*.gpkg"):
            backup.unlink()
        manifest = {
            "description": "ISO/TR 17534-3:2015 T01-T19 Acalc example projects with published reference Measurements",
            "reference_method": fixture["reference_method"],
            "calculation_method": fixture["calculation_method"],
            "document": public_metadata(fixture["source"]),
            "fixture": {"path": "../engine-iso/tests/fixtures/iso17534/cases-full.json", "sha256": sha256(args.fixture)},
            "supplementary_reference": {"path": "../engine-iso/tests/fixtures/iso17534/2024-acceptance-reference.json",
                                        "sha256": reference_hash},
            "source_models": {path.name: digest for path, digest in sources},
            "built_with": {"qgis": Qgis.QGIS_VERSION, "acalc_model_schema": SCHEMA_VERSION,
                           "acalc_qgis_revision": args.acalc_qgis_revision},
            "files": {f"{c}.{e}": sha256(stage / f"{c}.{e}") for c in CASES for e in ("gpkg", "qgz")},
        }
        (stage / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
        os.rename(stage, output)
    print(json.dumps({"output": str(output), "files": len(manifest["files"])}))


def sanitize_examples(args):
    """Refresh public metadata in shipped examples; retain geometry and observations."""
    built = args.output.resolve()
    manifest = public_metadata(json.loads((built / "manifest.json").read_text()))
    fixture = json.loads(args.fixture.read_text())
    reference_hash = sha256(args.fixture.parent / "2024-acceptance-reference.json")
    manifest["document"] = public_metadata(fixture["source"])
    manifest["fixture"]["sha256"] = sha256(args.fixture)
    manifest["supplementary_reference"] = {
        "path": "../engine-iso/tests/fixtures/iso17534/2024-acceptance-reference.json", "sha256": reference_hash}
    for case in CASES:
        sanitize_model_metadata(built / f"{case}.gpkg", reference_hash)
        strip_save_user(built / f"{case}.qgz", reference_hash)
    manifest["files"] = {f"{case}.{ext}": sha256(built / f"{case}.{ext}")
                         for case in CASES for ext in ("gpkg", "qgz")}
    (built / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    print(json.dumps({"sanitized": len(CASES), "files": len(manifest["files"])}))


def verify(args):
    """Relocate a copy and check layers, references, settings, export and privacy."""
    fixture = json.loads(args.fixture.read_text())
    capabilities = json.loads(args.capabilities.read_text())
    built = args.output.resolve()
    manifest = json.loads((built / "manifest.json").read_text())
    if "supplementary_reference" in manifest:
        reference_hash = sha256(args.fixture.parent / "2024-acceptance-reference.json")
        assert manifest["fixture"]["sha256"] == sha256(args.fixture), "fixture hash mismatch"
        assert manifest["supplementary_reference"]["sha256"] == reference_hash, "reference hash mismatch"
    shipped = {p.name for p in built.iterdir()}
    required = set(manifest["files"]) | {"manifest.json"}
    assert required <= shipped <= required | {"README.md"}, sorted(shipped)
    for name, digest in manifest["files"].items():
        assert sha256(built / name) == digest, f"{name} differs from manifest"
    report = []
    with tempfile.TemporaryDirectory() as temporary:
        relocated = Path(temporary) / "moved # examples"
        shutil.copytree(built, relocated)
        for case in fixture["cases"]:
            case_id, reference = case["case_id"], case["reference"]
            with zipfile.ZipFile(relocated / f"{case_id}.qgz") as z:
                xml = next(z.read(n).decode() for n in z.namelist() if n.endswith(".qgs"))
            assert "saveUser" not in xml and "/home/" not in xml and "/tmp/" not in xml, case_id
            if "supplementary_reference" in manifest:
                assert reference_hash in xml, f"{case_id} project reference pin"
                model_path = relocated / f"{case_id}.gpkg"
                with sqlite3.connect(model_path) as connection:
                    pins = connection.execute("SELECT DISTINCT reference_sha256 FROM iso_current_reference_results").fetchall()
                    assert pins == [(reference_hash,)], f"{case_id} model reference pin"
                raw = model_path.read_bytes()
                assert b"local_path" not in raw and b"user-supplied" not in raw, case_id
            project = QgsProject()
            assert project.read(str(relocated / f"{case_id}.qgz")), case_id
            layers = list(project.mapLayers().values())
            assert layers and all(layer.isValid() for layer in layers), case_id
            assert all(str(relocated) in layer.source() for layer in layers), case_id
            path, present = project.readEntry("acalc", "model_path", "")
            assert present and not os.path.isabs(path), case_id
            assert Path(project.pathResolver().readPath(path)) == relocated / f"{case_id}.gpkg", case_id
            store = ModelStore.open(relocated / f"{case_id}.gpkg")
            assert store.metadata()["schema_version"] == SCHEMA_VERSION, case_id
            variant_id = store.variants()[0]["variant_id"]
            assert not store.calculation_runs() and not store.receiver_results(variant_id), f"{case_id} has results"
            for record in store.layers():
                errors = validate_layer(load_layer(store, record), LAYER_TYPES[record["feature_type"]])
                assert not errors, (case_id, record["name"], errors)
            settings = store.calculation()["settings"]
            assert settings["temperature_c"] == fixture["common"]["temperature_c"], case_id
            assert settings["relative_humidity_percent"] == fixture["common"]["relative_humidity_percent"], case_id
            assert settings["ground_factor"] == case["ground_factor"], case_id
            assert settings["reflection_order"] == case["calculation_settings"]["reflection_order"], case_id
            observations = store.measurements(variant_id)
            assert len(observations) == 2, case_id
            total = next(m for m in observations if all(x is None for x in m["octave_levels"]))
            octaves = next(m for m in observations if all(x is not None for x in m["octave_levels"]))
            assert total["broadband_a_db"] == reference["broadband_a_db"], case_id
            expected, converted = reference_octaves(reference)
            assert all(math.isclose(a, b, abs_tol=1e-9) for a, b in zip(octaves["octave_levels"], expected)), case_id
            if converted:
                weighted = [v + a for v, a in zip(octaves["octave_levels"], A_WEIGHTING_DB)]
                assert all(math.isclose(a, b, abs_tol=1e-9)
                           for a, b in zip(weighted, reference["a_weighted_octave_levels_db"])), case_id
            snapshot = prepare_calculation(store, variant_id, capabilities)
            receivers = snapshot["request"]["receivers"]
            assert len(receivers) == 3, case_id
            assert len({(json.dumps(r["ground_ref"], sort_keys=True), r["height_m"]) for r in receivers}) == 1, case_id
            for observed in observations:
                assert any(m["layer_id"] == observed["layer_id"] and m["object_id"] == observed["object_id"]
                           for m in snapshot["id_mapping"].values()), case_id
            if args.requests:
                (args.requests / f"{case_id}-request.json").write_text(json.dumps(snapshot["request"], indent=2))
            report.append({"case_id": case_id, "layers": len(layers), "published_total_dba": total["broadband_a_db"],
                           "derived_octave_dba": octaves["broadband_a_db"], "converted_octaves": converted,
                           "receivers": len(receivers)})
            project.clear()
    print(json.dumps({"qgis": Qgis.QGIS_VERSION, "verified": len(report), "cases": report}, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--output", type=Path, required=True, help="examples/iso17534-3 directory")
    parser.add_argument("--fixture", type=Path, required=True, help="../engine-iso/tests/fixtures/iso17534/cases-full.json")
    parser.add_argument("--provenance", type=Path, help="../engine-iso/tests/fixtures/iso17534/provenance.json")
    parser.add_argument("--source-models", type=Path, help="reviewed full-standard T01-T19 .gpkg/.qgz")
    parser.add_argument("--acalc-qgis-revision", default="unknown")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--verify", action="store_true")
    mode.add_argument("--sanitize-public-metadata", action="store_true",
                      help="scrub acquisition metadata in an existing examples folder")
    parser.add_argument("--capabilities", type=Path, help="engine-iso --capabilities output (for --verify)")
    parser.add_argument("--requests", type=Path, help="write exported calculation requests here (for --verify)")
    arguments = parser.parse_args()
    app = QgsApplication([], False)
    app.initQgis()
    try:
        if arguments.sanitize_public_metadata:
            sanitize_examples(arguments)
        else:
            verify(arguments) if arguments.verify else build(arguments)
    finally:
        app.exitQgis()
