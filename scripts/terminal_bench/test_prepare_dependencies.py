import base64
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from scripts.terminal_bench import prepare_dependencies as stage


class DependencyPreparationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name).resolve()
        self.app = root / "artifact"
        self.app.mkdir()
        self.cache = root / "npm"
        self.cache.mkdir()
        self.wheels = root / "wheels"
        self.wheels.mkdir()
        self.output = root / "projection"
        self.body = b"archived substitution control"
        self.digest = hashlib.sha512(self.body).hexdigest()
        self.integrity = "sha512-" + base64.b64encode(hashlib.sha512(self.body).digest()).decode()
        self.tarball = "https://registry.npmjs.org/sample/-/sample-1.2.3.tgz"
        self.tag = "cp312-cp312-manylinux_2_17_x86_64"
        self.filename = "sample_pkg-1.2.3-" + self.tag + ".whl"
        self.package = {"dependencies": {"sample": "1.2.3"}}
        self.lock = {
            "lockfileVersion": 3,
            "packages": {
                "": self.package,
                "node_modules/sample": {"version": "1.2.3", "resolved": self.tarball, "integrity": self.integrity},
            },
        }
        (self.app / "requirements.txt").write_text("sample-pkg==1.2.3\n")
        (self.app / "package.json").write_text(json.dumps(self.package))
        (self.app / "package-lock.json").write_text(json.dumps(self.lock))

    def prepare(self, **overrides):
        settings = dict(requirements_path="requirements.txt", package_path="package.json", lock_path="package-lock.json",
                        target_os="linux", target_arch="x64", wheel_tags=[self.tag])
        return stage.prepare(self.app, self.output, self.cache, self.wheels, {}, **dict(settings, **overrides))

    def test_current_manifest_extends_seed_catalog_and_projects_bytes(self):
        with patch.object(stage, "npm_tarball", return_value=self.body) as npm:
            with patch.object(stage, "compatible_pypi_wheel", return_value=(self.filename, b"wheel")) as wheel:
                result = self.prepare()
        npm.assert_called_once_with("sample", "1.2.3", self.tarball, self.integrity)
        wheel.assert_called_once_with("sample-pkg", "1.2.3", [self.tag])
        self.assertEqual(list(self.cache.iterdir()), [])
        self.assertEqual(list(self.wheels.iterdir()), [])
        projected, = result["public_npm_objects_added"]
        self.assertEqual((self.output / "inputs/npm-cache" / projected).read_bytes(), self.body)
        self.assertEqual((self.output / "wheel-cache" / self.filename).read_bytes(), b"wheel")
        self.assertFalse(result["package_scripts_passed_to_resolver"])
        self.assertEqual(result["materialized_wheel_pins"][self.filename], hashlib.sha256(b"wheel").hexdigest())

    def test_mismatching_lockfile_and_manifest_stop_before_network(self):
        (self.app / "package.json").write_text(json.dumps({"dependencies": {"sample": "1.9.9"}}))
        with patch.object(stage, "npm_tarball") as npm, patch.object(stage, "compatible_pypi_wheel") as wheel:
            with self.assertRaisesRegex(stage.DependencyPreparationError, "npm_artifact_manifest_lock_mismatch"):
                self.prepare()
        npm.assert_not_called()
        wheel.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_manifests_cannot_escape_captured_root(self):
        with self.assertRaisesRegex(stage.DependencyPreparationError, "artifact_manifest_path_or_size_unqualified"):
            self.prepare(requirements_path="../requirements.txt")
        self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
