"""Pinned Harbor evaluator seam: separate verification without any network.

Use IsolatedVerifierTrial.create and IsolatedDockerEnvironment together. The
agent's network policy is unchanged; unqualified verifier configurations fail
before the native agent starts. This module requires requirements.txt.
"""

import asyncio
import copy
import hashlib
from importlib.metadata import version
import json
import os
from pathlib import Path
import re
import shlex
import signal
import tarfile
import tempfile
from uuid import uuid4

from harbor.environments.docker.docker import DockerEnvironment, _sanitize_docker_compose_project_name
from harbor.models.task.config import ArtifactConfig, NetworkMode, TaskOS, VerifierEnvironmentMode
from harbor.models.task.verifier_mode import resolve_effective_verifier_env_config
from harbor.models.trial.config import TrialConfig
from harbor.models.trial.paths import EnvironmentPaths
from harbor.trial.trial import Trial, TrialEvent
from harbor.utils.scripts import build_execution_command

from scripts.terminal_bench import verifier_stall
from scripts.terminal_bench.artifact_closeout import CloseoutError, project_native_session_artifacts
from scripts.terminal_bench.trial_policy import (
    PolicyError, verify_compose, verify_container, verify_proof_directory,
)


# Harbor derives its legacy Compose substitutions from the mount basename.
_AGENT_CAPTURE_PATH = Path("/harbor/operator/agent")


def _artifact_tar_filter(member, destination):
    filtered = tarfile.data_filter(member, destination)
    if filtered.isdir():
        # The data filter drops directory modes entirely. Keep source read and
        # search bits so a verifier that drops privileges sees the same tree.
        return filtered.replace(mode=member.mode & 0o755)
    return filtered


def _immutable_image(image):
    return (isinstance(image, str) and "://" not in image
            and re.fullmatch(r"(?:[A-Za-z0-9][A-Za-z0-9._:/-]*@)?sha256:[0-9a-f]{64}", image) is not None)


def _project_artifacts(artifacts, workspace):
    entries = [entry if isinstance(entry, str) else entry.model_dump(exclude_defaults=True)
               for entry in artifacts]
    try:
        projected = project_native_session_artifacts(entries, workspace)
    except CloseoutError as error:
        raise PolicyError(str(error)) from error
    return [entry if isinstance(entry, str) else ArtifactConfig.model_validate(entry) for entry in projected]


def isolated_task(task, *, native_session_workspace=None):
    """Clone runtime policy, retaining immutable task files and agent semantics."""
    cloned = copy.copy(task)
    cfg = task.config.model_copy(deep=True)
    if native_session_workspace is not None:
        if cfg.environment.os != TaskOS.LINUX:
            raise PolicyError("native_session_artifact_os_unqualified")
        cfg.artifacts = _project_artifacts(cfg.artifacts, native_session_workspace)
        for step in cfg.steps or []:
            step.artifacts = _project_artifacts(step.artifacts, native_session_workspace)
    # Resolve every inherited definition before changing any defaults.
    definitions = [(step, resolve_effective_verifier_env_config(task.config, step))
                   for step in (task.config.steps or [None])]
    targets = cfg.steps or [None]
    for target, (_, original) in zip(targets, definitions):
        if original is None:
            raise PolicyError("shared_verifier_unqualified")
        if original.os != TaskOS.LINUX or not _immutable_image(original.docker_image):
            raise PolicyError("verifier_requires_pinned_linux_image")
        environment = original.model_copy(deep=True)
        environment.network_mode = NetworkMode.NO_NETWORK
        environment.allowed_hosts = []
        verifier = cfg.verifier if target is None else target.verifier
        verifier.environment_mode = VerifierEnvironmentMode.SEPARATE
        verifier.environment = environment
        verifier.network_mode = NetworkMode.NO_NETWORK
        verifier.allowed_hosts = []
    cloned.config = cfg
    return cloned


class IsolatedTrialConfig(TrialConfig):
    # The operator supplies the verified physical workspace for both arms.
    native_session_workspace: str | None = None
    separate_agent_capture: bool = False


class IsolatedVerifierTrial(Trial):
    @classmethod
    async def create(cls, config):
        if config.source_trial is not None:
            raise PolicyError("source_trial_recovery_unqualified")
        workspace = getattr(config, "native_session_workspace", None)
        separate_capture = getattr(config, "separate_agent_capture", False)
        if workspace is not None or separate_capture:
            config = config.model_copy(deep=True)
        if workspace is not None:
            config.artifacts = _project_artifacts(config.artifacts, workspace)
        if separate_capture:
            if os.name != "posix":
                raise PolicyError("agent_capture_requires_posix_host")
            requested = config.agent.kwargs.get("environment_logs_dir")
            if requested is not None and str(requested) != str(_AGENT_CAPTURE_PATH):
                raise PolicyError("agent_capture_path_conflict")
            config.agent.kwargs["environment_logs_dir"] = _AGENT_CAPTURE_PATH
            config.environment.kwargs["separate_agent_capture"] = True
        elif config.environment.kwargs.get("separate_agent_capture"):
            raise PolicyError("agent_capture_config_unqualified")
        trial = await super().create(config)
        if separate_capture and trial.agent.environment_logs_dir != _AGENT_CAPTURE_PATH:
            raise PolicyError("agent_capture_path_unverified")
        if workspace is not None:
            async def check_workspace(_event):
                result = await trial.agent_environment.exec("pwd -P", timeout_sec=15)
                if result.return_code != 0 or result.stdout.rstrip("\n") != workspace:
                    raise PolicyError("native_session_workspace_mismatch")

            trial.add_hook(TrialEvent.AGENT_START, check_workspace)
        return trial

    @staticmethod
    async def _load_task(config):
        if version("harbor") != "0.22.0":
            raise PolicyError("unqualified_harbor_version")
        if config.verifier.disable or config.environment.import_path is None:
            raise PolicyError("isolated_verifier_adapter_required")
        # Qualify the actual configured class, not its string name.
        from harbor.environments.factory import import_class
        cls = import_class(config.environment.import_path, label="environment")
        if not issubclass(cls, IsolatedDockerEnvironment):
            raise PolicyError("isolated_verifier_adapter_required")
        task, download = await Trial._load_task(config)
        return isolated_task(task, native_session_workspace=getattr(config, "native_session_workspace", None)), download


async def _stop_compose_group(process):
    # Only used for a client spawned with start_new_session=True. The Docker
    # CLI can exit while its Compose plugin still owns the output pipe.
    def signal_group(sig):
        try:
            os.killpg(process.pid, sig)
        except ProcessLookupError:
            return False
        return True

    async def join():
        await process.communicate()
        while signal_group(0):
            await asyncio.sleep(0.02)

    if signal_group(signal.SIGTERM):
        try:
            await asyncio.wait_for(join(), timeout=5)
            return
        except asyncio.TimeoutError:
            signal_group(signal.SIGKILL)
    await join()


class IsolatedDockerEnvironment(DockerEnvironment):
    """Only an explicit all-no-network role enters this restricted topology.

    Rendered Compose is checked before startup; running-container attestation
    finishes inside start(), before Harbor can upload model-produced artifacts.
    The agent's public/allowlist environment still uses Harbor's normal path.
    """

    @staticmethod
    async def _collect_buffered_output(process, *, timeout_sec, stdin_data=None, own_group=False):
        # Harbor 0.22 cleans its streamed client on cancellation, but its buffered
        # path only handles an inner timeout. Trial's outer verifier timeout
        # cancels that path. Reap the managed local client before propagating;
        # this does not stop or attest the remote command/container.
        try:
            return await DockerEnvironment._collect_buffered_output(
                process, timeout_sec=timeout_sec, stdin_data=stdin_data)
        except BaseException:
            if own_group or process.returncode is None:
                async def stop():
                    try:
                        # Keep Harbor's five-second TERM grace, with a bounded
                        # extra second for KILL/join. Failed teardown is not a
                        # successfully propagated cancellation.
                        if own_group:
                            await asyncio.wait_for(_stop_compose_group(process), timeout=6)
                        else:
                            try:
                                await asyncio.wait_for(DockerEnvironment._terminate_process(process), timeout=6)
                            except ProcessLookupError:
                                await asyncio.wait_for(process.wait(), timeout=1)
                    except (asyncio.TimeoutError, OSError) as error:
                        raise PolicyError('managed_client_cleanup_unverified') from error

                cleanup = asyncio.create_task(stop())
                while not cleanup.done():
                    try:
                        await asyncio.shield(cleanup)
                    except asyncio.CancelledError:
                        # An outer deadline may cancel again during termination.
                        continue
                cleanup.result()
                if process.returncode is None:
                    raise PolicyError('managed_client_cleanup_unverified')
            raise

    @staticmethod
    def _requires_egress_control(*, startup_network_policy, phase_network_policies):
        policies = [startup_network_policy, *phase_network_policies]
        if all(policy.network_mode == NetworkMode.NO_NETWORK for policy in policies):
            # Native Docker none needs no networked nftables sidecar.
            return False
        return DockerEnvironment._requires_egress_control(
            startup_network_policy=startup_network_policy,
            phase_network_policies=phase_network_policies)

    @property
    def capabilities(self):
        capabilities = super().capabilities
        if (self.network_policy.network_mode == NetworkMode.NO_NETWORK
                and all(p.network_mode == NetworkMode.NO_NETWORK for p in self._phase_network_policies)):
            overrides = {"disable_internet": True, "dynamic_network_policy": False}
            if getattr(self, "_isolated", False):
                # Harbor must download completed logs instead of assuming that
                # the grader writes directly into a host bind.
                overrides["mounted"] = False
            return capabilities.model_copy(update=overrides)
        return capabilities

    def __init__(self, *args, verifier_proof_dir=None, separate_agent_capture=False, **kwargs):
        super().__init__(*args, **kwargs)
        self._isolated = self.network_policy.network_mode == NetworkMode.NO_NETWORK
        self._isolation_overlay_dir = None
        self._isolation_overlay = None
        self._compose_verified = False
        self._node_verifier = None
        self._agent_capture_source = None
        if verifier_proof_dir is None:
            raise PolicyError("host_owned_verifier_proof_required")
        self._proof_directory = Path(verifier_proof_dir)
        verify_proof_directory(self._proof_directory, {"services": {"main": {"volumes": [
            {"type": "bind", "source": str(self.trial_paths.agent_dir.resolve())},
            {"type": "bind", "source": str(self.trial_paths.verifier_dir.resolve())},
            {"type": "bind", "source": str(self.trial_paths.artifacts_dir.resolve())},
            {"type": "bind", "source": str(self.trial_paths.user_agent_dir.resolve())},
        ]}}})
        if not self._isolated:
            if separate_agent_capture:
                self._relocate_agent_capture()
            return
        if (self._is_windows_container or self._enable_egress_control
                or any(p.network_mode != NetworkMode.NO_NETWORK for p in self._phase_network_policies)):
            raise PolicyError("verifier_network_transition_unqualified")
        image = self.task_env_config.docker_image or ""
        if not _immutable_image(image):
            raise PolicyError("verifier_requires_pinned_linux_image")
        directory = self._proof_directory
        directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        self._log_dir = str(self.trial_paths.verifier_dir.resolve())
        if directory == Path(self._log_dir) or Path(self._log_dir) in directory.parents:
            raise PolicyError("verifier_proof_exposed_to_container")
        # Docker Desktop can report a shared file's owner as its caller, making
        # chmod(0700) ineffective against an unprivileged artifact subprocess.
        # Keep grading output on the container's Linux filesystem. Remove only
        # Harbor's exact log mount; never silently discard an arbitrary mount.
        expected_log_mount = {"type": "bind", "source": self._log_dir, "target": "/logs/verifier"}
        if self._mounts not in ([], [expected_log_mount]):
            raise PolicyError("verifier_mount_request_unqualified")
        self._mounts = []
        name = hashlib.sha256(self.session_id.encode()).hexdigest() + ".json"
        self.verifier_proof_path = directory / name
        if self.verifier_proof_path.exists() or self.verifier_proof_path.is_symlink():
            raise PolicyError("verifier_proof_already_exists")
        self._isolation_overlay_dir = tempfile.TemporaryDirectory(prefix="yhc-verifier-")
        self._isolation_overlay = Path(self._isolation_overlay_dir.name) / "none.yaml"
        # Reset inherited networks explicitly. Compose's rendered output, not
        # this intended overlay, is the admission fact checked below.
        # Docker's none network omits the container hostname from /etc/hosts.
        # Use its built-in loopback name so runtimes can resolve their own host.
        self._isolation_overlay.write_text(
            "services:\n  main:\n    network_mode: none\n    networks: !reset []\n"
            "    hostname: localhost\n    pull_policy: never\n")

    def _relocate_agent_capture(self):
        if self._is_windows_container:
            raise PolicyError("agent_capture_requires_linux")
        source = str(self.trial_paths.agent_dir.resolve())
        default = str(EnvironmentPaths.agent_dir)
        target = str(_AGENT_CAPTURE_PATH)
        candidates = [mount for mount in self._mounts if
                      mount.get("target") in (default, target) or mount.get("source") == source]
        expected = {"type": "bind", "source": source, "target": default}
        if candidates != [expected]:
            raise PolicyError("agent_capture_mount_request_unqualified")
        self._mounts = [dict(mount, target=target) if mount == expected else mount for mount in self._mounts]
        self._agent_capture_source = source

    def _verify_agent_capture(self, config):
        target = str(_AGENT_CAPTURE_PATH)
        mounts = [(name, mount) for name, service in (config.get("services") or {}).items()
                  for mount in service.get("volumes") or []
                  if mount.get("target") in (str(EnvironmentPaths.agent_dir), target)
                  or mount.get("source") == self._agent_capture_source]
        if len(mounts) != 1:
            raise PolicyError("agent_capture_mount_unverified")
        name, mount = mounts[0]
        if (name != "main" or mount.get("type") != "bind" or mount.get("target") != target
                or mount.get("source") != self._agent_capture_source or mount.get("read_only")):
            raise PolicyError("agent_capture_mount_unverified")

    @property
    def _docker_compose_paths(self):
        paths = super()._docker_compose_paths
        if self._isolation_overlay:
            paths.append(self._isolation_overlay)
        return paths

    async def _run_docker_compose_command(self, command, **kwargs):
        if (os.name == 'posix' and self._isolated and command[0] == 'exec'
                and kwargs.get('check') is False and kwargs.get('on_output') is None
                and kwargs.get('stdin_data') is None):
            return await self._run_verifier_exec(command, kwargs.get('timeout_sec'))
        if command[0] in ("up", "create", "start", "run"):
            rendered = await super()._run_docker_compose_command(["config", "--format", "json"])
            config = json.loads(rendered.stdout)
            verify_proof_directory(self._proof_directory, config)
            if self._isolated:
                verify_compose(config, image=self.task_env_config.docker_image,
                               log_dir=self._log_dir)
                self._compose_verified = True
            elif self._agent_capture_source is not None:
                self._verify_agent_capture(config)
        return await super()._run_docker_compose_command(command, **kwargs)

    async def _run_verifier_exec(self, command, timeout_sec):
        # Harbor 0.22 has no spawn hook. Mirror its buffered exec argv and
        # environment, but give this local client a private process group.
        args = ['docker', 'compose', '--project-name', _sanitize_docker_compose_project_name(self.session_id),
                '--project-directory', str(self.environment_dir.resolve())]
        for path in self._docker_compose_paths:
            args.extend(['-f', str(path.resolve())])
        process = await asyncio.create_subprocess_exec(
            *args, *command, env=self._compose_env_vars(include_os_env=True), start_new_session=True,
            stdin=asyncio.subprocess.DEVNULL, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.STDOUT)
        # Route command deadlines through the same shielded cleanup as trial
        # cancellation, instead of letting Harbor time out only the CLI leader.
        try:
            async with asyncio.timeout(timeout_sec or None):
                return await self._collect_buffered_output(process, timeout_sec=None, own_group=True)
        except asyncio.TimeoutError as error:
            raise RuntimeError(f"Command timed out after {timeout_sec} seconds") from error

    async def _apply_network_policy(self, network_policy):
        if self._isolated:
            raise PolicyError("verifier_network_transition_unqualified")
        return await super()._apply_network_policy(network_policy)

    async def _download_dir_with_exclusions_impl(self, *, source_dir, target_dir, exclude, service):
        # Harbor 0.22 only exposes the standard data filter. Use the same
        # guest-side selection and copy while keeping safe directory modes.
        archive = f"/tmp/.yhc-artifact-{uuid4().hex}.tar.gz"
        flags = " ".join(f"--exclude={shlex.quote(pattern)}" for pattern in exclude)
        source = shlex.quote(source_dir)
        target = Path(target_dir)
        target.mkdir(parents=True, exist_ok=True)
        try:
            result = await self.service_exec(
                f"umask 077; tar czf {archive} {flags} -C {source} .",
                service=service, timeout_sec=120, user="root")
            if result.return_code != 0:
                raise PolicyError("filtered_artifact_archive_failed")
            with tempfile.TemporaryDirectory(prefix="yhc-artifact-") as temporary:
                local = Path(temporary) / "artifact.tar.gz"
                await self.service_download_file(source_path=archive, target_path=local, service=service)
                with tarfile.open(local, "r:gz") as packed:
                    packed.extractall(path=target, filter=_artifact_tar_filter)
        finally:
            cleanup = await self.service_exec(f"rm -f -- {archive}",
                                              service=service, timeout_sec=120, user="root")
            if cleanup.return_code != 0:
                self.logger.warning("Failed to remove filtered artifact archive")

    async def start(self, force_build):
        if not self._isolated:
            return await super().start(force_build)
        if force_build:
            raise PolicyError("verifier_build_unqualified")
        # Fail before Harbor can pull a missing image or start any container.
        image = self.task_env_config.docker_image
        cached = await self._inspect("image", image)
        content_id = cached.get("Id", "")
        if (cached.get("Os") != "linux" or not isinstance(content_id, str)
                or not re.fullmatch(r"sha256:[0-9a-f]{64}", content_id)
                or image.startswith("sha256:") and content_id != image):
            raise PolicyError("verifier_cached_image_unverified")
        await super().start(force_build=False)
        if not self._compose_verified:
            raise PolicyError("verifier_compose_unverified")
        result = await super()._run_docker_compose_command(["ps", "--quiet", "main"])
        ids = result.stdout.split()
        if len(ids) != 1:
            raise PolicyError("verifier_container_unverified")
        row = await self._inspect("container", ids[0])
        verify_container(row, image=content_id, log_dir=self._log_dir)
        proof = dict(version=2, session_id=self.session_id, container_id=row["Id"],
                     image_id=row["Image"], image_reference=image, network_mode="none", compose_verified=True,
                     stage="before_artifact_upload", log_storage="container_private", can_resume_agent=False)
        with self.verifier_proof_path.open("x") as out:
            json.dump(proof, out, sort_keys=True)
            out.write("\n")
            out.flush()
            os.fsync(out.fileno())
        self.verifier_proof_path.chmod(0o400)
        if (self.environment_dir.name == 'tests'
                and re.fullmatch(r'[0-9a-f]{64}', row['Id'])
                and verifier_stall.supported((row.get('Config') or {}).get('Env') or [])):
            self._node_verifier = row['Id']

    async def exec(self, command, cwd=None, env=None, timeout_sec=None, user=None):
        grade = build_execution_command('/tests/test.sh', '/logs/verifier/test-stdout.txt',
                                        task_os=TaskOS.LINUX)
        if (not self._node_verifier or command != grade
                or 'NODE_OPTIONS' in (self._merge_env(env) or {})):
            return await super().exec(command, cwd=cwd, env=env, timeout_sec=timeout_sec, user=user)

        watch = verifier_stall.StallWatch(self._node_verifier,
                                          self.verifier_proof_path.with_suffix('.stall.json'))
        observer = asyncio.create_task(watch.observe())
        try:
            return await super().exec(command, cwd=cwd, env={**(env or {}), 'NODE_OPTIONS': watch.options},
                                      timeout_sec=timeout_sec, user=user)
        finally:
            # Diagnostics cannot replace a grade, timeout or cancellation.
            observer.cancel()
            await asyncio.gather(observer, return_exceptions=True)

    async def stop(self, delete):
        self._node_verifier = None
        try:
            return await super().stop(delete)
        finally:
            if delete and self._isolation_overlay_dir:
                self._isolation_overlay_dir.cleanup()

    @staticmethod
    async def _inspect(kind, identity):
        process = await asyncio.create_subprocess_exec(
            "docker", kind, "inspect", identity, stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE)
        try:
            out, _ = await asyncio.wait_for(process.communicate(), timeout=30)
        except BaseException:
            if process.returncode is None:
                process.kill()
            await process.communicate()
            raise
        if process.returncode:
            raise PolicyError("verifier_inspect_failed")
        rows = json.loads(out)
        if len(rows) != 1:
            raise PolicyError("verifier_inspect_failed")
        return rows[0]


def collect_verifier_proofs(trial):
    """Read host proofs using Harbor's actual (possibly shortened) session IDs."""
    directory = Path(trial.config.environment.kwargs["verifier_proof_dir"])
    keys = [step.name for step in (trial.task.config.steps or [])] or ["trial"]
    proofs = []
    for key in keys:
        session = trial._separate_verifier_session_id(key)
        path = directory / (hashlib.sha256(session.encode()).hexdigest() + ".json")
        if not path.is_file() or path.is_symlink():
            return []
        try:
            row = json.loads(path.read_text())
        except (OSError, ValueError):
            return []
        if not isinstance(row, dict):
            return []
        if (row.get("version") != 2 or row.get("log_storage") != "container_private"
                or row.get("session_id") != session or row.get("network_mode") != "none"
                or row.get("compose_verified") is not True or row.get("stage") != "before_artifact_upload"):
            return []
        proofs.append(row)
    return proofs
