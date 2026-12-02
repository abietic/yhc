"""Prepare a private offline dependency catalog for a captured benchmark app.

Call this from an operator preparation stage before creating the isolated
verifier. The operator supplies compatible wheel tags and a trusted wheel
catalog. This command does not install, import, or run captured code.
"""

import argparse
from base64 import b64decode
from hashlib import new as new_hash, sha256
import json
from pathlib import Path, PurePosixPath
import re
import shutil
from urllib.parse import urlsplit

from scripts.terminal_bench.public_dependencies import (
    DependencyError, compatible_pypi_wheel, has_compatible_wheel, npm_tarball,
)


class DependencyPreparationError(DependencyError):
    """The collected artifact cannot be prepared for the offline verifier."""


def digest(path, algorithm='sha256'):
    result = new_hash(algorithm)
    with path.open('rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            result.update(chunk)
    return result.hexdigest()


def read_pinned_manifest(root, relative, limit):
    relative = Path(relative)
    item = root / relative
    if (relative.is_absolute() or '..' in relative.parts or not item.is_file()
            or item.resolve() != item or item.stat().st_size > limit):
        raise DependencyPreparationError('artifact_manifest_path_or_size_unqualified')
    return item.read_bytes()


def python_pins(raw):
    try:
        text = raw.decode('utf-8')
    except UnicodeError as error:
        raise DependencyPreparationError('python_requirements_invalid_encoding') from error
    pins = [line.split('#', 1)[0].strip() for line in text.splitlines()]
    pins = [line for line in pins if line]
    if not pins or any(not re.fullmatch(r'[a-zA-Z0-9][a-zA-Z0-9_.-]*==[a-zA-Z0-9][a-zA-Z0-9.!+_-]*', x)
                       for x in pins):
        raise DependencyPreparationError('python_requirements_not_exact_public_pins')
    return ('\n'.join(pins) + '\n').encode('utf-8')


def registered_package_digest(record):
    try:
        resolved = urlsplit(record['resolved'])
        value = record['integrity']
        prefix, primary = value.split('-', 1)
        checksum = b64decode(primary, validate=True)
    except (KeyError, ValueError, TypeError) as exc:
        raise DependencyPreparationError('npm_registry_or_integrity_unqualified') from exc
    if (resolved.scheme, resolved.netloc, prefix, len(checksum)) != ('https', 'registry.npmjs.org', 'sha512', 64):
        raise DependencyPreparationError('npm_registry_or_integrity_unqualified')
    if not resolved.path.endswith('.tgz') or resolved.query or resolved.fragment or record.get('link'):
        raise DependencyPreparationError('npm_registry_or_integrity_unqualified')
    return checksum.hex()


def package_projection(package, lock, npm_cache, *, require_cached=True):
    if type(lock.get('lockfileVersion')) is not int or lock['lockfileVersion'] != 3:
        raise DependencyPreparationError('npm_lock_version_unsupported')
    packages = lock.get('packages')
    if not isinstance(packages, dict) or not isinstance(packages.get(''), dict):
        raise DependencyPreparationError('npm_lock_packages_missing')
    declared = packages['']
    if package.get('workspaces') or declared.get('workspaces'):
        raise DependencyPreparationError('npm_workspace_lock_unsupported')
    clean = dict(name='bench-dependency-preparation', version='1.0.0', private=True)
    for key in ('dependencies', 'devDependencies', 'optionalDependencies', 'peerDependencies'):
        before, after = package.get(key, {}), declared.get(key, {})
        if not isinstance(before, dict) or before != after:
            raise DependencyPreparationError('npm_artifact_manifest_lock_mismatch')
        if before:
            clean[key] = before
    body = {}
    for key, row in packages.items():
        if key == '':
            continue
        path = PurePosixPath(key)
        if not path.parts or path.parts[0] != 'node_modules' or '..' in path.parts or not isinstance(row, dict):
            raise DependencyPreparationError('npm_artifact_package_path_unqualified')
        checksum = registered_package_digest(row)
        relative = '_cacache/content-v2/sha512/' + checksum[:2] + '/' + checksum[2:4] + '/' + checksum[4:]
        local = npm_cache / relative
        if not local.exists():
            if not require_cached or row.get('optional') is True:
                continue
            raise DependencyPreparationError('npm_locked_dependency_missing')
        if not local.is_file() or local.resolve() != local or digest(local, 'sha512') != checksum:
            raise DependencyPreparationError('npm_cached_package_integrity_mismatch')
        body[relative] = local
    return clean, body


def manifest_object(raw):
    try:
        value = json.loads(raw)
    except (ValueError, TypeError) as error:
        raise DependencyPreparationError('npm_manifest_invalid_json') from error
    if not isinstance(value, dict):
        raise DependencyPreparationError('npm_manifest_not_object')
    return value


def project(root, catalog, output, *, requirements_path, package_path, lock_path):
    """Freeze dependency inputs before an isolated resolver gets a filesystem."""
    if not root.is_dir() or root.resolve() != root.absolute():
        raise DependencyPreparationError('collected_artifact_root_unqualified')
    root = root.absolute()
    first = read_pinned_manifest(root, requirements_path, 65536)
    pkg = read_pinned_manifest(root, package_path, 1 << 18)
    lock = read_pinned_manifest(root, lock_path, 4 << 20)
    requirements = python_pins(first)
    manifest, sources = package_projection(manifest_object(pkg), manifest_object(lock), catalog)

    output.mkdir(mode=0o700)
    (output / 'requirements.txt').write_bytes(requirements)
    (output / 'package.json').write_text(json.dumps(manifest))
    (output / 'package-lock.json').write_bytes(lock)
    selected = {}
    for relative, source in sources.items():
        target = output / 'npm-cache' / relative
        target.parent.mkdir(mode=0o700, exist_ok=True, parents=True)
        shutil.copyfile(source, target)
        selected[relative] = digest(target)
    return dict(source_manifest_sha256={'requirements.txt': sha256(first).hexdigest(),
                                       'package.json': sha256(pkg).hexdigest(), 'package-lock.json': sha256(lock).hexdigest()},
                npm_cache_files=selected, normalized_requirements_sha256=sha256(requirements).hexdigest(),
                package_scripts_passed_to_resolver=False)


def _compatible_npm(row, target_os, target_arch):
    for field, target in (("os", target_os), ("cpu", target_arch)):
        allowed = row.get(field, [])
        if not isinstance(allowed, list) or any(not isinstance(tag, str) for tag in allowed):
            raise DependencyPreparationError("npm_target_constraints_unqualified")
        positives = [tag for tag in allowed if not tag.startswith("!")]
        if "!" + target in allowed or positives and target not in positives and "any" not in positives:
            return False
    return True


def prepare(root, case, npm_base, wheel_base, wheel_pins, *, requirements_path, package_path, lock_path,
            target_os, target_arch, wheel_tags):
    """Stage missing public distributions and project inputs into a new private directory.

    The sealed catalog supplies known wheels, including transitive Python
    dependencies. Additional top-level wheels are selected by the fixed
    verifier's ordered tag list. Offline resolution still verifies the closure.
    """
    root = root.absolute()
    if not root.is_dir() or root.resolve() != root:
        raise DependencyPreparationError("collected_artifact_root_unqualified")
    lock_raw = read_pinned_manifest(root, lock_path, 4 << 20)
    package_raw = read_pinned_manifest(root, package_path, 1 << 18)
    requirements_raw = read_pinned_manifest(root, requirements_path, 65536)
    lock = manifest_object(lock_raw)
    package = manifest_object(package_raw)
    requirements = python_pins(requirements_raw)
    # Validate declarations and lock structure before opening any connection.
    _, cached = package_projection(package, lock, npm_base, require_cached=False)
    if (not wheel_base.is_dir() or wheel_base.resolve() != wheel_base
            or {p.name: digest(p) for p in wheel_base.iterdir() if p.is_file() and p.resolve() == p} != wheel_pins
            or len(list(wheel_base.iterdir())) != len(wheel_pins)):
        raise DependencyPreparationError("base_wheel_catalog_unverified")

    jobs = {}
    for key, row in lock["packages"].items():
        if not key or row.get("optional") is True and not _compatible_npm(row, target_os, target_arch):
            continue
        checksum = registered_package_digest(row)
        location = f"_cacache/content-v2/sha512/{checksum[:2]}/{checksum[2:4]}/{checksum[4:]}"
        if (npm_base / location).is_file():
            continue
        job = key.rsplit("node_modules/", 1)[-1], row.get("version"), row["resolved"], row["integrity"]
        if location in jobs and jobs[location] != job:
            raise DependencyPreparationError("npm_unique_release_identity_changed")
        jobs[location] = job

    wheel_jobs = []
    for requirement in requirements.decode("utf-8").splitlines():
        raw, version = requirement.split("==")
        if not has_compatible_wheel(raw, version, wheel_pins, wheel_tags):
            wheel_jobs.append((raw, version))
    if len(jobs) + len(wheel_jobs) > 25:
        raise DependencyPreparationError("public_dependency_fetch_set_too_large")

    case.mkdir(mode=0o700)
    npm, wheels = case / "catalog", case / "wheel-cache"
    npm.mkdir(mode=0o700)
    # Project only the verified content-addressed entries, never cache indexes,
    # symlinks, or arbitrary files from a catalog.
    for location, source in cached.items():
        target = npm / location
        target.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        shutil.copyfile(source, target)
    shutil.copytree(wheel_base, wheels)
    volume = 0
    wheels_added = {}
    for location, job in jobs.items():
        blob = npm_tarball(*job)
        volume += len(blob)
        if volume > 64 << 20:
            raise DependencyPreparationError("public_dependency_fetch_bytes_exceeded")
        dest = npm / location
        dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with dest.open("xb") as stream:
            stream.write(blob)
    for name, version in wheel_jobs:
        filename, blob = compatible_pypi_wheel(name, version, wheel_tags)
        volume += len(blob)
        if volume > 64 << 20:
            raise DependencyPreparationError("public_dependency_fetch_bytes_exceeded")
        dest = wheels / filename
        with dest.open("xb") as stream:
            stream.write(blob)
        wheels_added[filename] = digest(dest)
    projection = project(root, npm, case / "inputs", requirements_path=requirements_path,
                         package_path=package_path, lock_path=lock_path)
    if projection["source_manifest_sha256"] != {
            "requirements.txt": sha256(requirements_raw).hexdigest(),
            "package.json": sha256(package_raw).hexdigest(),
            "package-lock.json": sha256(lock_raw).hexdigest()}:
        raise DependencyPreparationError("collected_dependency_manifests_changed")
    return dict(projection, materialized_wheel_pins={**wheel_pins, **wheels_added},
                public_npm_objects_added=list(jobs), public_wheels_added=wheels_added)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("artifact", "output", "npm-catalog", "wheel-catalog", "wheel-pins"):
        parser.add_argument("--" + name, type=Path, required=True)
    for name in ("requirements", "package", "lock", "target-os", "target-arch"):
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--wheel-tag", action="append", required=True, help="Repeat in verifier priority order")
    args = parser.parse_args()
    outcome = prepare(args.artifact, args.output, args.npm_catalog.absolute(), args.wheel_catalog.absolute(),
                      manifest_object(args.wheel_pins.read_bytes()), requirements_path=args.requirements,
                      package_path=args.package, lock_path=args.lock, target_os=args.target_os,
                      target_arch=args.target_arch, wheel_tags=args.wheel_tag)
    print(json.dumps(outcome, sort_keys=True))


if __name__ == "__main__":
    main()
