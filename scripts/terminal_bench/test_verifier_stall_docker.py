"""Offline Node verifier stall, against an explicitly cached Docker image only."""

import asyncio
import json
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch
from uuid import uuid4

from harbor.models.task.config import EnvironmentConfig, NetworkMode, NetworkPolicy
from harbor.models.trial.paths import TrialPaths
from harbor.trial.trial import Trial

from scripts.terminal_bench import verifier_stall
from scripts.terminal_bench.harbor_trial import IsolatedDockerEnvironment


# This script is installed only in the disposable fixture container's writable
# layer. Wait for the test to acknowledge the capture before finishing.
_FIXTURE = """#!/bin/sh
set -eu
cat >/tmp/fixture.cjs <<'END'
const { Worker, isMainThread } = require('node:worker_threads');
const fs = require('node:fs');
if (isMainThread) {
    process.title = 'node (vitest)';
    new Worker(__filename);
    const child = require('node:child_process').spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)']);
    fs.writeFileSync('/tmp/expected-pid', String(process.pid));
    setInterval(() => {
        if (fs.existsSync('/tmp/resume-fixture')) {
            child.kill();
            process.exit(0);
        }
    }, 100);
} else {
    setInterval(() => {}, 1000);
}
END
node /tmp/fixture.cjs
printf '1\\n' >/logs/verifier/reward.txt
"""


@unittest.skipUnless(os.environ.get('YHC_BENCH_NODE_VERIFIER'), 'explicit cached Node image required')
class DockerStallTests(unittest.IsolatedAsyncioTestCase):
    async def test_stall_snapshot_does_not_stop_grading(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            directory = root / 'tests'
            directory.mkdir()
            paths = TrialPaths(root / 'trial')
            paths.verifier_dir.mkdir(parents=True)
            cfg = EnvironmentConfig(docker_image=os.environ['YHC_BENCH_NODE_VERIFIER'], cpus=2, memory_mb=4096)
            env = IsolatedDockerEnvironment(
                environment_dir=directory, environment_name='node-stall', session_id='yhc-stall-' + uuid4().hex[:12],
                trial_paths=paths, task_env_config=cfg, mounts=Trial._verifier_env_mounts(SimpleNamespace(paths=paths), cfg),
                network_policy=NetworkPolicy(network_mode=NetworkMode.NO_NETWORK), verifier_proof_dir=str(root / 'proofs'))
            task = None
            try:
                await env.start(False)
                fixture = directory / 'test.sh'
                fixture.write_text(_FIXTURE)
                await env.exec('mkdir -p /logs/verifier /tests')
                await env.upload_file(fixture, '/tests/test.sh')
                await env.exec('chmod +x /tests/test.sh')
                target = env.verifier_proof_path.with_suffix('.stall.json')
                with patch.object(verifier_stall, 'POLL_SECONDS', 0.4), patch.object(verifier_stall, 'STALL_SECONDS', 3):
                    task = asyncio.create_task(env.exec('(/tests/test.sh) > /logs/verifier/test-stdout.txt 2>&1',
                                                        env={'FIXTURE_SECRET': 'canary-must-not-escape'}))
                    async with asyncio.timeout(45):
                        while not target.exists():
                            self.assertFalse(task.done())
                            await asyncio.sleep(0.1)
                raw = target.read_text()
                self.assertNotIn('canary-must-not-escape', raw)
                report = json.loads(raw)
                self.assertEqual(report['status'], 'captured', report)
                self.assertEqual(report['pid'], int((await env.exec('cat /tmp/expected-pid')).stdout))
                self.assertEqual(report['candidate_count'], 2)
                self.assertIn(report['pid'], [t['tid'] for t in report['tasks']])
                self.assertEqual(report['container_id'], json.loads(env.verifier_proof_path.read_text())['container_id'])
                self.assertEqual([t['id'] for t in report['threads']], [0, 1])
                for thread in report['threads']:
                    self.assertTrue(thread['native'])
                    self.assertIn('timer', thread['handles'])
                self.assertFalse(task.done())
                await env.exec('touch /tmp/resume-fixture')
                self.assertEqual((await asyncio.wait_for(task, 12)).return_code, 0)
                result = await env.exec('cat /logs/verifier/reward.txt')
                self.assertEqual(result.stdout.strip(), '1')
            finally:
                if task is not None and not task.done():
                    task.cancel()
                    await asyncio.gather(task, return_exceptions=True)
                await env.stop(delete=True)
