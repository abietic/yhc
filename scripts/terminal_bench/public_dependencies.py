"""Fetch exact public dependency archives for an offline benchmark verifier.

The operator supplies release identities after validating the captured artifact.
This module only returns bounded, verified bytes. Installation and execution
belong in the isolated verifier.
"""

import base64
import hashlib
from http.client import HTTPException
import json
import re
from urllib.parse import quote, urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener


_NPM = "registry.npmjs.org"
_PYPI = "pypi.org"
_PYPI_FILES = "files.pythonhosted.org"
_METADATA_LIMIT = 2 << 20
_ARCHIVE_LIMIT = 24 << 20
_VERSION = r"[0-9]+\.[0-9]+\.[0-9]+(?:[.+-][A-Za-z0-9.-]+)?"


class DependencyError(ValueError):
    """The requested dependency could not be qualified for offline use."""


class _NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, request, fp, code, msg, headers, newurl):
        return None


def _url(url, host, suffix):
    if not isinstance(url, str) or not re.fullmatch(r"[\x21-\x7e]{1,2048}", url):
        raise DependencyError("public_registry_url_unqualified")
    try:
        parsed = urlsplit(url)
    except ValueError as error:
        raise DependencyError("public_registry_url_unqualified") from error
    if ((parsed.scheme, parsed.netloc) != ("https", host)
            or "?" in url or "#" in url or not parsed.path.endswith(suffix)):
        raise DependencyError("public_registry_url_unqualified")


def _read(url, limit):
    # Avoid implicit proxy credentials and reject all redirects. The caller
    # verifies the original registry URL before calling this function.
    opener = build_opener(ProxyHandler({}), _NoRedirect())
    try:
        request = Request(url, headers={"User-Agent": "YHC-offline-benchmark/1"})
        with opener.open(request, timeout=20) as response:
            if response.status != 200 or response.geturl() != url:
                raise DependencyError("public_registry_response_unqualified")
            data = response.read(limit + 1)
    except (OSError, HTTPException) as error:
        raise DependencyError("public_registry_unavailable") from error
    if len(data) > limit:
        raise DependencyError("public_registry_response_too_large")
    return data


def _metadata(url):
    try:
        data = json.loads(_read(url, _METADATA_LIMIT))
    except (UnicodeError, json.JSONDecodeError) as error:
        raise DependencyError("public_registry_metadata_invalid") from error
    if not isinstance(data, dict):
        raise DependencyError("public_registry_metadata_invalid")
    return data


def npm_tarball(name, version, resolved, integrity):
    """Return the public npm tarball matching a lockfile's URL and SHA-512."""
    _url(resolved, _NPM, ".tgz")
    if (not isinstance(name, str) or len(name) > 214
            or not re.fullmatch(r"(?:@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*", name)
            or not isinstance(version, str) or len(version) > 64 or not re.fullmatch(_VERSION, version)
            or not isinstance(integrity, str) or not integrity.startswith("sha512-") or len(integrity) != 95):
        raise DependencyError("npm_lock_entry_unqualified")
    try:
        expected = base64.b64decode(integrity[7:], validate=True)
    except ValueError as error:
        raise DependencyError("npm_lock_entry_unqualified") from error
    if len(expected) != hashlib.sha512().digest_size:
        raise DependencyError("npm_lock_entry_unqualified")

    metadata = _metadata(f"https://{_NPM}/{quote(name, safe='@/')}/{quote(version)}")
    dist = metadata.get("dist")
    if (metadata.get("name") != name or metadata.get("version") != version
            or not isinstance(dist, dict) or dist.get("integrity") != integrity or dist.get("tarball") != resolved):
        raise DependencyError("npm_release_mismatch")
    data = _read(resolved, _ARCHIVE_LIMIT)
    if hashlib.sha512(data).digest() != expected:
        raise DependencyError("npm_tarball_integrity_mismatch")
    return data


def _normalized_name(name):
    return re.sub(r"[-_.]+", "-", name).lower()


def _pypi_identity(name, version):
    if (not isinstance(name, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,199}", name)
            or not isinstance(version, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.]{0,63}", version)):
        raise DependencyError("pypi_wheel_request_unqualified")
    return _normalized_name(name)


def _filename_stem(name, version):
    return name.replace("-", "_") + "-" + version + "-"


def _qualified_filename(name, version, filename):
    stem = _filename_stem(name, version)
    return (isinstance(filename, str) and len(filename) <= 255 and filename.startswith(stem)
            and re.fullmatch(r"[A-Za-z0-9_.-]+\.whl", filename[len(stem):]) is not None)


def _pypi_release(name, version):
    metadata = _metadata(f"https://{_PYPI}/pypi/{name}/{version}/json")
    info, urls = metadata.get("info"), metadata.get("urls")
    if (not isinstance(info, dict) or not isinstance(info.get("name"), str)
            or _normalized_name(info["name"]) != name or info.get("version") != version
            or not isinstance(urls, list)):
        raise DependencyError("pypi_release_mismatch")
    return [row for row in urls if isinstance(row, dict) and row.get("packagetype") == "bdist_wheel"
            and row.get("yanked") is False]


def _wheel_data(record, filename):
    digests = record.get("digests")
    expected = digests.get("sha256") if isinstance(digests, dict) else None
    if not isinstance(expected, str) or not re.fullmatch(r"[0-9a-f]{64}", expected):
        raise DependencyError("pypi_wheel_unqualified")
    url = record.get("url")
    _url(url, _PYPI_FILES, "/" + filename)
    data = _read(url, _ARCHIVE_LIMIT)
    if hashlib.sha256(data).hexdigest() != expected:
        raise DependencyError("pypi_wheel_integrity_mismatch")
    return data


def pypi_wheel(name, version, filename):
    """Return one exact wheel whose bytes match the public PyPI release."""
    name = _pypi_identity(name, version)
    if not _qualified_filename(name, version, filename):
        raise DependencyError("pypi_wheel_request_unqualified")
    candidates = [row for row in _pypi_release(name, version) if row.get("filename") == filename]
    if len(candidates) != 1:
        raise DependencyError("pypi_wheel_unqualified")
    return _wheel_data(candidates[0], filename)


def _tag_rank(name, version, filename, tags):
    if not _qualified_filename(name, version, filename):
        return None
    segments = filename[len(_filename_stem(name, version)):-4].split("-")
    if len(segments) not in (3, 4) or len(segments) == 4 and not re.fullmatch(r"[0-9][A-Za-z0-9_]*", segments[0]):
        return None
    parts = [segment.split(".") for segment in segments[-3:]]
    return next((i for i, tag in enumerate(tags)
                 if all(value in group for value, group in zip(tag.split("-"), parts))), None)


def _validate_tags(tags):
    if (not isinstance(tags, (list, tuple)) or not 0 < len(tags) <= 2048
            or any(not isinstance(tag, str) or not re.fullmatch(r"[a-z0-9_]+-[a-z0-9_]+-[a-z0-9_]+", tag)
                   for tag in tags)):
        raise DependencyError("pypi_wheel_tags_unqualified")


def has_compatible_wheel(name, version, filenames, tags):
    """Check whether a trusted seed catalog already contains a compatible wheel."""
    name = _pypi_identity(name, version)
    _validate_tags(tags)
    return any(_tag_rank(name, version, filename, tags) is not None for filename in filenames)


def compatible_pypi_wheel(name, version, tags):
    """Return the wheel matching the highest-priority trusted verifier tag."""
    name = _pypi_identity(name, version)
    _validate_tags(tags)
    matches = []
    for record in _pypi_release(name, version):
        filename = record.get("filename")
        rank = _tag_rank(name, version, filename, tags)
        if rank is not None:
            matches.append((rank, filename, record))
    if not matches:
        raise DependencyError("pypi_no_compatible_wheel")
    best = min(row[0] for row in matches)
    first = [row for row in matches if row[0] == best]
    if len(first) != 1:
        raise DependencyError("pypi_compatible_wheel_ambiguous")
    _, filename, record = first[0]
    return filename, _wheel_data(record, filename)
