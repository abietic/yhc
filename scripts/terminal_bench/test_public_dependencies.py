import base64
import hashlib
import json
import os
import unittest
from email.message import Message
from io import BytesIO
from unittest.mock import patch
from urllib.response import addinfourl

from scripts.terminal_bench import public_dependencies as deps


class PublicDependencyTests(unittest.TestCase):
    def setUp(self):
        self.body = b"fixture distribution"
        self.integrity = "sha512-" + base64.b64encode(hashlib.sha512(self.body).digest()).decode()
        self.npm_url = "https://registry.npmjs.org/@a/b/-/b-1.2.3.tgz"
        self.wheel = "example_pkg-1.2.3-py3-none-any.whl"
        self.wheel_url = "https://files.pythonhosted.org/packages/a/" + self.wheel
        self.npm_metadata = {
            "name": "@a/b",
            "version": "1.2.3",
            "dist": {"integrity": self.integrity, "tarball": self.npm_url},
        }
        self.wheel_metadata = {
            "info": {"name": "example-pkg", "version": "1.2.3"},
            "urls": [{
                "filename": self.wheel,
                "url": self.wheel_url,
                "packagetype": "bdist_wheel",
                "yanked": False,
                "digests": {"sha256": hashlib.sha256(self.body).hexdigest()},
            }],
        }

    def test_reconciles_exact_npm_lock_entry_before_returning_bytes(self):
        with patch.object(deps, "_read", side_effect=[json.dumps(self.npm_metadata).encode(), self.body]) as read:
            self.assertEqual(deps.npm_tarball("@a/b", "1.2.3", self.npm_url, self.integrity), self.body)
        self.assertEqual([call.args[0] for call in read.call_args_list], [
            "https://registry.npmjs.org/@a/b/1.2.3", self.npm_url,
        ])

    def test_npm_metadata_mismatch_stops_before_tarball_request(self):
        self.npm_metadata["dist"]["tarball"] += ".other.tgz"
        with patch.object(deps, "_read", return_value=json.dumps(self.npm_metadata).encode()) as read:
            with self.assertRaisesRegex(deps.DependencyError, "npm_release_mismatch"):
                deps.npm_tarball("@a/b", "1.2.3", self.npm_url, self.integrity)
        self.assertEqual(read.call_count, 1)

    def test_invalid_lock_entry_does_not_contact_network(self):
        with patch.object(deps, "_read") as read:
            for url in ("https://registry.npmjs.org@localhost/a.tgz",
                        "https://registry.npmjs.org/a.tgz?q=1", "http://registry.npmjs.org/a.tgz",
                        "https://registry.npmjs.org/a.tgz\n"):
                with self.subTest(url=url), self.assertRaises(deps.DependencyError):
                    deps.npm_tarball("@a/b", "1.2.3", url, self.integrity)
            with self.assertRaises(deps.DependencyError):
                deps.npm_tarball("../scope", "1.2.3", self.npm_url, self.integrity)
        read.assert_not_called()

    def test_corrupt_npm_tarball_rejected(self):
        with patch.object(deps, "_read", side_effect=[json.dumps(self.npm_metadata).encode(), b"wrong"]):
            with self.assertRaisesRegex(deps.DependencyError, "npm_tarball_integrity_mismatch"):
                deps.npm_tarball("@a/b", "1.2.3", self.npm_url, self.integrity)

    def test_pypi_requires_exact_release_wheel_and_hash(self):
        with patch.object(deps, "_read", side_effect=[json.dumps(self.wheel_metadata).encode(), self.body]) as read:
            self.assertEqual(deps.pypi_wheel("example_pkg", "1.2.3", self.wheel), self.body)
        self.assertEqual([call.args[0] for call in read.call_args_list], [
            "https://pypi.org/pypi/example-pkg/1.2.3/json", self.wheel_url,
        ])
        with patch.object(deps, "_read", side_effect=[json.dumps(self.wheel_metadata).encode(), b"wrong"]):
            with self.assertRaisesRegex(deps.DependencyError, "pypi_wheel_integrity_mismatch"):
                deps.pypi_wheel("example_pkg", "1.2.3", self.wheel)

    def test_unqualified_pypi_download_stops_before_blob_request(self):
        for field, value in (("yanked", True), ("packagetype", "sdist"),
                             ("url", "https://pypi.org/" + self.wheel)):
            with self.subTest(field=field):
                bad_row = dict(self.wheel_metadata["urls"][0], **{field: value})
                bad_metadata = dict(self.wheel_metadata, urls=[bad_row])
                with patch.object(deps, "_read", return_value=json.dumps(bad_metadata).encode()) as read:
                    with self.assertRaises(deps.DependencyError):
                        deps.pypi_wheel("example_pkg", "1.2.3", self.wheel)
                self.assertEqual(read.call_count, 1)

    def test_redirect_blocked(self):
        url = "http://local.invalid/"
        headers = Message()
        headers["Location"] = "https://local.invalid/other"
        response = addinfourl(BytesIO(), headers, url, code=302)
        response.msg = "Found"
        with patch.dict(os.environ, {"http_proxy": "http://proxy.invalid:8000"}):
            with patch("urllib.request.HTTPHandler.http_open", return_value=response) as open_http:
                with self.assertRaisesRegex(deps.DependencyError, "public_registry_unavailable"):
                    deps._read(url, 8)
        open_http.assert_called_once()
        self.assertEqual(open_http.call_args.args[0].host, "local.invalid")

    def test_response_length_is_bounded(self):
        url = "http://local.invalid/"
        response = addinfourl(BytesIO(b"long response"), Message(), url, code=200)
        response.msg = "OK"
        with patch("urllib.request.HTTPHandler.http_open", return_value=response):
            with self.assertRaisesRegex(deps.DependencyError, "public_registry_response_too_large"):
                deps._read(url, 3)

    def test_wheel_selection_prefers_fixed_verifier_abi(self):
        platform = "cp312-cp312-manylinux_2_17_x86_64"
        filename = "example_pkg-1.2.3-" + platform + ".manylinux2014_x86_64.whl"
        native = dict(self.wheel_metadata["urls"][0], filename=filename,
                      url="https://files.pythonhosted.org/packages/b/" + filename)
        self.wheel_metadata["urls"].append(native)
        with patch.object(deps, "_read", side_effect=[json.dumps(self.wheel_metadata).encode(), self.body]) as read:
            self.assertEqual(deps.compatible_pypi_wheel("example-pkg", "1.2.3", [platform, "py3-none-any"]),
                             (filename, self.body))
        self.assertEqual(read.call_args.args[0], native["url"])
        self.assertFalse(deps.has_compatible_wheel("example-pkg", "1.2.3", [filename], ["cp311-cp311-manylinux_2_17_x86_64"]))


if __name__ == "__main__":
    unittest.main()
