"""Pinned Harbor's actual create path; no Docker or model calls."""

import asyncio
import hashlib
import os
from pathlib import Path
import signal
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch
from types import SimpleNamespace

from harbor.models.task.config import NetworkMode, NetworkPolicy, EnvironmentConfig as TaskEnvironment, TaskConfig as TaskDefinition
from harbor.models.trial.paths import TrialPaths
from harbor.models.task.task import Task
from harbor.models.trial.config import TrialConfig, TaskConfig, EnvironmentConfig
from harbor.trial.trial import Trial

from scripts.terminal_bench.harbor_trial import (
    IsolatedVerifierTrial, IsolatedDockerEnvironment, collect_verifier_proofs, isolated_task,
)
from scripts.terminal_bench.trial_policy import PolicyError


IMAGE = "sha256:" + "1" * 64


class TaskPolicyTests(unittest.TestCase):
    def test_repository_digest_keeps_task_and_agent_configuration(self):
        reference = 'registry.example:5000/team/grader:v1@sha256:' + '1' * 64
        cfg = TaskDefinition.model_validate({
            'environment': {'docker_image': IMAGE},
            'verifier': {'environment_mode': 'separate', 'environment': {'docker_image': reference}},
        })
        task = SimpleNamespace(config=cfg, instruction='ordinary task', paths=object())
        original = cfg.model_dump()
        copied = isolated_task(task)
        self.assertEqual(copied.config.verifier.environment.docker_image, reference)
        self.assertEqual(copied.config.environment, cfg.environment)
        self.assertEqual(cfg.model_dump(), original)
        self.assertIs(copied.paths, task.paths)

    def test_mutable_or_malformed_image_references_are_not_qualified(self):
        for reference in ('registry.example/grader:latest', 'grader', '--image@' + IMAGE,
                          'https://registry.example/grader@' + IMAGE, 'grader@sha256:123',
                          'grader@@' + IMAGE, 'grader@' + IMAGE + '\n'):
            cfg = TaskDefinition.model_validate({'verifier': {'environment_mode': 'separate',
                                                'environment': {'docker_image': reference}}})
            with self.subTest(reference=reference), self.assertRaises(PolicyError):
                isolated_task(SimpleNamespace(config=cfg))

    def test_inherited_steps_are_copied_without_changing_agent_or_files(self):
        cfg = TaskDefinition.model_validate({
            "environment": {"docker_image": IMAGE},
            "verifier": {"environment_mode": "separate"},
            "steps": [{"name": "first"}, {"name": "second", "verifier": {
                "environment": {"docker_image": "sha256:" + "2" * 64}}}],
        })
        task = SimpleNamespace(config=cfg, instruction="ordinary task", paths=object())
        original = cfg.model_dump()
        copied = isolated_task(task)
        self.assertEqual(task.config.model_dump(), original)
        self.assertIs(copied.paths, task.paths)
        self.assertEqual(copied.instruction, task.instruction)
        self.assertEqual(copied.config.environment, task.config.environment)
        for step in copied.config.steps:
            self.assertEqual(step.verifier.network_mode, NetworkMode.NO_NETWORK)
            self.assertEqual(step.verifier.environment.network_mode, NetworkMode.NO_NETWORK)


class ActualTrialCreateTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.task = self.root / "task"
        for name in ("environment", "tests", "solution"):
            (self.task / name).mkdir(parents=True)
        (self.task / "instruction.md").write_text("Generic local fixture.\n")
        (self.task / "environment/Dockerfile").write_text("FROM scratch\n")
        (self.task / "tests/test.sh").write_text("#!/bin/sh\nexit 0\n")
        (self.task / "task.toml").write_text(
            'schema_version = "2.0"\n[task]\nname="local/policy-fixture"\n'
            '[environment]\ndocker_image="' + IMAGE + '"\n'
            '[verifier]\nenvironment_mode="separate"\n')

    def config(self, **kwargs):
        return TrialConfig(task=TaskConfig(path=self.task), trial_name="tb4-policy-create",
                           trials_dir=self.root / "trials", environment=EnvironmentConfig(
                               type="docker", import_path="scripts.terminal_bench.harbor_trial:IsolatedDockerEnvironment",
                               kwargs={"verifier_proof_dir": str(self.root / "proofs")}), **kwargs)

    async def test_factory_binds_agent_capture_outside_task_logs(self):
        from harbor.models.trial.config import AgentConfig
        from scripts.terminal_bench.harbor_trial import IsolatedTrialConfig

        config = IsolatedTrialConfig.model_validate(self.config(
            agent=AgentConfig(import_path="scripts.terminal_bench.test_harbor_trial_docker:FixtureAgent")
        ).model_dump() | {"separate_agent_capture": True})
        original = config.model_dump()
        trial = await IsolatedVerifierTrial.create(config)
        self.addCleanup(trial._close_logger_handler)
        self.assertEqual(config.model_dump(), original)
        self.assertEqual(str(trial.agent.environment_logs_dir), "/harbor/operator/agent")
        self.assertEqual(trial.agent.logs_dir, trial.paths.agent_dir)
        captures = [mount for mount in trial.agent_environment._mounts
                    if mount.get("source") == str(trial.paths.agent_dir.resolve())]
        self.assertEqual(captures, [{"type": "bind", "source": str(trial.paths.agent_dir.resolve()),
                                     "target": "/harbor/operator/agent"}])

    async def test_factory_uses_policy_before_constructing_native_runtime(self):
        original = hashlib.sha256((self.task / "task.toml").read_bytes()).hexdigest()
        # Stop after the actual classmethod loads and qualifies the task.
        with patch("harbor.trial.single_step.SingleStepTrial", side_effect=RuntimeError("qualified")) as constructor:
            with self.assertRaisesRegex(RuntimeError, "qualified"):
                await IsolatedVerifierTrial.create(self.config())
        task = constructor.call_args.kwargs["_task"]
        self.assertEqual(task.config.verifier.network_mode, NetworkMode.NO_NETWORK)
        self.assertEqual(task.config.verifier.environment.network_mode, NetworkMode.NO_NETWORK)
        self.assertEqual(task.config.environment.network_mode, NetworkMode.PUBLIC)
        self.assertEqual(hashlib.sha256((self.task / "task.toml").read_bytes()).hexdigest(), original)
        self.assertEqual(Task(task_dir=self.task).config.verifier.network_mode, None)

    async def test_factory_projects_the_declared_workspace_before_artifact_collection(self):
        from scripts.terminal_bench.harbor_trial import IsolatedTrialConfig

        path = self.task / "task.toml"
        path.write_text(path.read_text().replace(
            '[task]', 'artifacts=[{source="/app/", exclude=["./dependency-cache"]}]\n[task]'))
        original = path.read_bytes()
        config = IsolatedTrialConfig.model_validate(self.config(artifacts=["/output/"]).model_dump()
                                                     | {"native_session_workspace": "/app"})
        with patch("harbor.trial.single_step.SingleStepTrial", side_effect=RuntimeError("qualified")) as constructor:
            with self.assertRaisesRegex(RuntimeError, "qualified"):
                await IsolatedVerifierTrial.create(config)
        task = constructor.call_args.kwargs["_task"]
        artifact, = task.config.artifacts
        self.assertEqual(artifact.source, "/app/")
        self.assertEqual(artifact.exclude, ["./dependency-cache", "./.yhc/transcripts"])
        self.assertEqual(config.artifacts, ["/output/"])
        self.assertEqual(path.read_bytes(), original)

    async def test_factory_rejects_explicit_delivery_of_native_session_files(self):
        from scripts.terminal_bench.harbor_trial import IsolatedTrialConfig

        config = IsolatedTrialConfig.model_validate(
            self.config(artifacts=["/app/.yhc/transcripts/run.jsonl"]).model_dump()
            | {"native_session_workspace": "/app"})
        with patch("harbor.trial.single_step.SingleStepTrial") as constructor:
            with self.assertRaisesRegex(PolicyError, "native_session_artifact_conflict"):
                await IsolatedVerifierTrial.create(config)
            constructor.assert_not_called()

    async def test_hook_checks_physical_workspace_before_agent_dispatch(self):
        from scripts.terminal_bench.harbor_trial import IsolatedTrialConfig
        from harbor.trial.trial import TrialEvent

        config = IsolatedTrialConfig.model_validate(self.config().model_dump()
                                                     | {"native_session_workspace": "/app"})
        execute = AsyncMock(return_value=SimpleNamespace(return_code=0, stdout="/elsewhere\n"))
        trial = SimpleNamespace(_create_bridge=AsyncMock(), agent_environment=SimpleNamespace(exec=execute),
                                add_hook=lambda event, hook: hooks.update({event: hook}))
        hooks = {}
        with patch("harbor.trial.single_step.SingleStepTrial", return_value=trial):
            self.assertIs(await IsolatedVerifierTrial.create(config), trial)
        with self.assertRaisesRegex(PolicyError, "native_session_workspace_mismatch"):
            await hooks[TrialEvent.AGENT_START](None)
        execute.assert_awaited_once_with("pwd -P", timeout_sec=15)
        execute.return_value.stdout = "/app\n"
        await hooks[TrialEvent.AGENT_START](None)

    async def test_shared_verifier_never_constructs_native_runtime(self):
        path = self.task / "task.toml"
        path.write_text(path.read_text().replace('environment_mode="separate"', 'environment_mode="shared"'))
        with patch("harbor.trial.single_step.SingleStepTrial") as constructor:
            with self.assertRaisesRegex(PolicyError, "shared_verifier_unqualified"):
                await IsolatedVerifierTrial.create(self.config())
        constructor.assert_not_called()

    async def test_stock_adapter_cannot_silently_bypass_policy(self):
        cfg = self.config()
        cfg.environment.import_path = "harbor.environments.docker.docker:DockerEnvironment"
        with patch.object(Trial, "_load_task") as load:
            with self.assertRaisesRegex(PolicyError, "isolated_verifier_adapter_required"):
                await IsolatedVerifierTrial.create(cfg)
        load.assert_not_called()

    async def test_agent_visible_proof_path_is_rejected_before_start(self):
        paths = TrialPaths(self.root / "trials" / "fresh")
        with self.assertRaisesRegex(PolicyError, "verifier_proof_exposed"):
            IsolatedDockerEnvironment(environment_dir=self.task / "environment", environment_name="fixture",
                session_id="fresh__env", trial_paths=paths, task_env_config=TaskEnvironment(docker_image=IMAGE),
                network_policy=NetworkPolicy(), verifier_proof_dir=str(paths.agent_dir.resolve() / "proofs"))

    async def test_long_ids_use_the_frameworks_actual_session_identity(self):
        import json
        config = self.config()
        config.trial_name = "long-trial-" + "x" * 100
        trial = SimpleNamespace(config=config, task=Task(task_dir=self.task))
        trial._separate_verifier_session_id = lambda key: Trial._separate_verifier_session_id(trial, key)
        session = trial._separate_verifier_session_id("trial")
        self.assertLess(len(session), len(config.trial_name))
        directory = Path(config.environment.kwargs["verifier_proof_dir"])
        directory.mkdir()
        proof = dict(version=2, session_id=session, network_mode="none", compose_verified=True,
                     stage="before_artifact_upload", log_storage='container_private')
        path = directory / (hashlib.sha256(session.encode()).hexdigest() + ".json")
        path.write_text(json.dumps(proof))
        self.assertEqual(collect_verifier_proofs(trial), [proof])
        for broken in ("", '{"session_id":', "[]", "null"):
            path.write_text(broken)
            self.assertEqual(collect_verifier_proofs(trial), [])

    def isolated_environment(self, reference):
        paths = TrialPaths(self.root / 'trials' / 'digest-fixture')
        return IsolatedDockerEnvironment(environment_dir=self.task / 'environment', environment_name='fixture',
            session_id='digest-fixture__verifier', trial_paths=paths, task_env_config=TaskEnvironment(docker_image=reference),
            network_policy=NetworkPolicy(network_mode=NetworkMode.NO_NETWORK), verifier_proof_dir=str(self.root / 'proofs'))

    async def test_stall_watch_is_scoped_and_cannot_replace_grader_result(self):
        from harbor.environments.docker.docker import DockerEnvironment
        from scripts.terminal_bench.verifier_stall import StallWatch

        env = self.isolated_environment(IMAGE)
        self.addCleanup(env._isolation_overlay_dir.cleanup)
        grade = '(/tests/test.sh) > /logs/verifier/test-stdout.txt 2>&1'
        ready = asyncio.Event()

        async def observe():
            ready.set()
            raise OSError('diagnostics unavailable')

        async def execute(*args, **kwargs):
            if 'NODE_OPTIONS' in (kwargs.get('env') or {}) and not kwargs['env']['NODE_OPTIONS'].startswith('existing'):
                await asyncio.wait_for(ready.wait(), 1)
            return 17

        with patch.object(StallWatch, 'observe', side_effect=observe) as watch, \
                patch.object(DockerEnvironment, 'exec', side_effect=execute) as run:
            await env.exec(grade)
            env._node_verifier = 'a' * 64
            await env.exec('chmod +x /tests/test.sh')
            await env.exec(grade, env={'NODE_OPTIONS': 'existing'})
            watch.assert_not_called()
            self.assertEqual(run.call_args.kwargs['env'], {'NODE_OPTIONS': 'existing'})
            original = {'LANG': 'C'}
            self.assertEqual(await env.exec(grade, env=original, timeout_sec=900), 17)
            watch.assert_awaited_once()
            self.assertEqual(run.call_args.args, (grade,))
            self.assertEqual(run.call_args.kwargs['timeout_sec'], 900)
            self.assertEqual(original, {'LANG': 'C'})
            self.assertEqual(run.call_args.kwargs['env']['LANG'], 'C')
            self.assertIn('--report-on-signal', run.call_args.kwargs['env']['NODE_OPTIONS'])

    async def test_cancelled_grade_joins_observer(self):
        from harbor.environments.docker.docker import DockerEnvironment
        from scripts.terminal_bench.verifier_stall import StallWatch

        env = self.isolated_environment(IMAGE)
        self.addCleanup(env._isolation_overlay_dir.cleanup)
        env._node_verifier = 'a' * 64
        started, stopped = asyncio.Event(), asyncio.Event()

        async def observe():
            started.set()
            try:
                await asyncio.Future()
            finally:
                stopped.set()

        async def execute(*args, **kwargs):
            await asyncio.Future()

        with patch.object(StallWatch, 'observe', side_effect=observe), \
                patch.object(DockerEnvironment, 'exec', side_effect=execute):
            task = asyncio.create_task(env.exec('(/tests/test.sh) > /logs/verifier/test-stdout.txt 2>&1'))
            await asyncio.wait_for(started.wait(), 2)
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await asyncio.wait_for(task, 2)
            self.assertTrue(stopped.is_set())

    @unittest.skipUnless(os.name == 'posix', 'requires a POSIX process group')
    async def test_verifier_cancel_reaps_compose_plugin_holding_stdout(self):
        env = self.isolated_environment(IMAGE)
        self.addCleanup(env._isolation_overlay_dir.cleanup)
        # Model docker and its CLI plugin. Both ignore TERM, and the plugin
        # keeps the output pipe open even after the launcher has been killed.
        fixture = """
import os, signal
signal.signal(signal.SIGTERM, signal.SIG_IGN)
if os.fork() == 0:
    print(os.getpid(), flush=True)
signal.pause()
"""
        spawn = asyncio.create_subprocess_exec
        ready = asyncio.get_running_loop().create_future()

        async def launch(*args, **kwargs):
            self.assertEqual(args[:2], ('docker', 'compose'))
            self.assertIn('exec', args)
            client = await spawn(sys.executable, '-c', fixture, **kwargs)
            plugin = None

            async def cleanup():
                if plugin is not None and not client.stdout.at_eof():
                    try:
                        os.kill(plugin, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                if client.returncode is None:
                    client.kill()
                await asyncio.wait_for(client.communicate(), 5)

            self.addAsyncCleanup(cleanup)
            plugin = int(await asyncio.wait_for(client.stdout.readline(), 5))
            ready.set_result((client, plugin))
            return client

        with patch.object(asyncio, 'create_subprocess_exec', launch):
            task = asyncio.create_task(env.exec('sleep infinity'))
            client, plugin = await asyncio.wait_for(ready, 8)
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await asyncio.wait_for(task, 8)
            self.assertIsNotNone(client.returncode)
            self.assertTrue(client.stdout.at_eof())
            with self.assertRaises(ProcessLookupError):
                os.kill(plugin, 0)

    @unittest.skipUnless(os.name == 'posix', 'requires a POSIX process group')
    async def test_verifier_deadline_fails_closed_if_exited_leader_left_an_unverified_group(self):
        env = self.isolated_environment(IMAGE)
        self.addCleanup(env._isolation_overlay_dir.cleanup)
        # The leader has exited, but a plugin still holds the pipe open.
        async def blocked_pipe(input=None):
            await asyncio.Event().wait()

        client = SimpleNamespace(pid=12345, returncode=0, communicate=blocked_pipe)
        with patch.object(asyncio, 'create_subprocess_exec', AsyncMock(return_value=client)), \
                patch.object(os, 'killpg', side_effect=PermissionError('denied')) as send:
            with self.assertRaisesRegex(PolicyError, 'managed_client_cleanup_unverified'):
                await asyncio.wait_for(env.exec('sleep infinity', timeout_sec=0.05), 3)
            send.assert_called_once_with(client.pid, signal.SIGTERM)

    async def test_filtered_artifact_directories_keep_source_access_under_private_umask(self):
        import io
        import os
        import shutil
        import stat
        import tarfile

        env = self.isolated_environment(IMAGE)
        archive = self.root / 'filtered.tar.gz'
        with tarfile.open(archive, 'w:gz') as stream:
            for name, mode in (('.', 0o755), ('./shared', 0o750), ('./private', 0o700), ('./sticky', 0o1777)):
                entry = tarfile.TarInfo(name)
                entry.type, entry.mode = tarfile.DIRTYPE, mode
                stream.addfile(entry)
            entry = tarfile.TarInfo('./private/data')
            entry.mode, entry.size = 0o600, 2
            stream.addfile(entry, io.BytesIO(b'ok'))

        async def download(*, target_path, **_kwargs):
            shutil.copyfile(archive, target_path)

        target = self.root / 'filtered'
        prior = os.umask(0o077)
        try:
            with patch.object(env, 'service_exec', AsyncMock(return_value=SimpleNamespace(return_code=0))), \
                 patch.object(env, 'service_download_file', download):
                await env._download_dir_with_exclusions_impl(source_dir='/workspace', target_dir=target,
                                                             exclude=['./.yhc/transcripts'], service=None)
        finally:
            os.umask(prior)
            env._isolation_overlay_dir.cleanup()
        self.assertEqual(stat.S_IMODE(self.root.stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE(target.stat().st_mode), 0o755)
        self.assertEqual(stat.S_IMODE((target / 'shared').stat().st_mode), 0o750)
        self.assertEqual(stat.S_IMODE((target / 'private').stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE((target / 'sticky').stat().st_mode), 0o755)
        self.assertEqual(stat.S_IMODE((target / 'private/data').stat().st_mode), 0o600)
        self.assertEqual((target / 'private/data').read_bytes(), b'ok')

    async def test_private_logs_do_not_mount_the_framework_host_directory(self):
        paths = TrialPaths(self.root / 'trials' / 'private-logs')
        env = IsolatedDockerEnvironment(environment_dir=self.task / 'environment', environment_name='fixture',
            session_id='private-logs__verifier', trial_paths=paths, task_env_config=TaskEnvironment(docker_image=IMAGE),
            mounts=Trial._verifier_env_mounts(SimpleNamespace(paths=paths), TaskEnvironment(docker_image=IMAGE)),
            network_policy=NetworkPolicy(network_mode=NetworkMode.NO_NETWORK), verifier_proof_dir=str(self.root / 'proofs'))
        try:
            self.assertFalse(env.capabilities.mounted)
            self.assertEqual(env._mounts, [])
        finally:
            env._isolation_overlay_dir.cleanup()

    async def test_host_bound_legacy_proof_does_not_qualify_private_logs(self):
        import json
        config = self.config()
        trial = SimpleNamespace(config=config, task=Task(task_dir=self.task))
        trial._separate_verifier_session_id = lambda key: Trial._separate_verifier_session_id(trial, key)
        session = trial._separate_verifier_session_id('trial')
        directory = Path(config.environment.kwargs['verifier_proof_dir'])
        directory.mkdir()
        proof = dict(version=1, session_id=session, network_mode='none', compose_verified=True,
                     stage='before_artifact_upload')
        (directory / (hashlib.sha256(session.encode()).hexdigest() + '.json')).write_text(json.dumps(proof))
        self.assertEqual(collect_verifier_proofs(trial), [])

    async def test_unexpected_mounts_are_rejected_instead_of_silently_removed(self):
        paths = TrialPaths(self.root / 'trials' / 'foreign-mount')
        for mount in ({'type': 'bind', 'source': '/foreign', 'target': '/logs/verifier'},
                      {'type': 'bind', 'source': str(paths.verifier_dir.resolve()), 'target': '/foreign'},
                      {'type': 'volume', 'source': 'foreign', 'target': '/logs/verifier'}):
            with self.subTest(mount=mount), self.assertRaisesRegex(PolicyError, 'verifier_mount_request_unqualified'):
                IsolatedDockerEnvironment(environment_dir=self.task / 'environment', environment_name='fixture',
                    session_id='foreign-mount__verifier', trial_paths=paths, task_env_config=TaskEnvironment(docker_image=IMAGE),
                    mounts=[mount], network_policy=NetworkPolicy(network_mode=NetworkMode.NO_NETWORK),
                    verifier_proof_dir=str(self.root / 'proofs'))

    async def test_public_agent_mounts_keep_their_original_contract(self):
        paths = TrialPaths(self.root / 'trials' / 'public-agent')
        mounts = [{'type': 'bind', 'source': str(paths.agent_dir.resolve()), 'target': '/logs/agent'}]
        env = IsolatedDockerEnvironment(environment_dir=self.task / 'environment', environment_name='fixture',
            session_id='public-agent', trial_paths=paths, task_env_config=TaskEnvironment(docker_image=IMAGE),
            mounts=mounts, network_policy=NetworkPolicy(), verifier_proof_dir=str(self.root / 'proofs'))
        self.assertTrue(env.capabilities.mounted)
        self.assertEqual(env._mounts, mounts)

    async def test_rendered_capture_mount_must_keep_the_owned_source_and_destination(self):
        import json
        from harbor.environments.docker.docker import DockerEnvironment

        paths = TrialPaths(self.root / 'trials' / 'agent-capture')
        source = str(paths.agent_dir.resolve())
        old = {'type': 'bind', 'source': source, 'target': '/logs/agent'}
        new = dict(old, target='/harbor/operator/agent')
        env = IsolatedDockerEnvironment(environment_dir=self.task / 'environment', environment_name='fixture',
            session_id='separate-agent-capture', trial_paths=paths, task_env_config=TaskEnvironment(docker_image=IMAGE),
            mounts=[old], network_policy=NetworkPolicy(), verifier_proof_dir=str(self.root / 'proofs'),
            separate_agent_capture=True)
        self.assertEqual(env._mounts, [new])
        self.assertEqual(old['target'], '/logs/agent')
        self.assertEqual(env._compose_infra_env_vars()['HOST_AGENT_LOGS_PATH'], source)
        self.assertEqual(env._compose_infra_env_vars()['ENV_AGENT_LOGS_PATH'], new['target'])
        for mounts in ([old], [new, old], [dict(new, source='/foreign')], [dict(new, read_only=True)]):
            rendered = SimpleNamespace(stdout=json.dumps({'services': {'main': {'volumes': mounts}}}))
            with self.subTest(mounts=mounts), patch.object(
                    DockerEnvironment, '_run_docker_compose_command', AsyncMock(return_value=rendered)) as run:
                with self.assertRaisesRegex(PolicyError, 'agent_capture_mount_unverified'):
                    await env._run_docker_compose_command(['up'])
                run.assert_awaited_once_with(['config', '--format', 'json'])

    async def test_named_digest_is_resolved_to_cached_content_id_before_attestation(self):
        from harbor.environments.docker.docker import DockerEnvironment
        reference = 'registry.example/grader@' + IMAGE
        content_id = 'sha256:' + '2' * 64
        env = self.isolated_environment(reference)
        env._compose_verified = True
        row = dict(Id='container', Image=content_id, State={'Running': True},
                   HostConfig={'NetworkMode': 'none'}, NetworkSettings={'Networks': {'none': {}}},
                   Mounts=[])
        try:
            with patch.object(env, '_inspect', AsyncMock(side_effect=[{'Id': content_id, 'Os': 'linux'}, row])) as inspect, \
                 patch.object(DockerEnvironment, 'start', AsyncMock()), \
                 patch.object(DockerEnvironment, '_run_docker_compose_command', AsyncMock(return_value=SimpleNamespace(stdout='container\n'))):
                await env.start(False)
            self.assertEqual(inspect.await_args_list[0].args, ('image', reference))
            import json
            proof = json.loads(env.verifier_proof_path.read_text())
            self.assertEqual(proof['image_id'], content_id)
            self.assertEqual(proof['image_reference'], reference)
        finally:
            env._isolation_overlay_dir.cleanup()

    async def test_invalid_cached_image_stops_before_container_start(self):
        from harbor.environments.docker.docker import DockerEnvironment
        for image in ({'Id': IMAGE, 'Os': 'windows'}, {'Id': 'not-an-image-id', 'Os': 'linux'}, {'Id': None, 'Os': 'linux'},
                      {'Id': 'sha256:' + '2' * 64, 'Os': 'linux'}):
            env = self.isolated_environment(IMAGE)
            try:
                with patch.object(env, '_inspect', AsyncMock(return_value=image)), \
                     patch.object(DockerEnvironment, 'start', AsyncMock()) as start:
                    with self.subTest(image=image), self.assertRaises(PolicyError):
                        await env.start(False)
                    start.assert_not_awaited()
            finally:
                env._isolation_overlay_dir.cleanup()


if __name__ == "__main__":
    unittest.main()
