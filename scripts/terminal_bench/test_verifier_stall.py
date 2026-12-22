"""Stall observation is separate from scoring and must never decide a reward."""

import asyncio
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from scripts.terminal_bench import verifier_stall as stall


class StallTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = Path(temp.name) / 'proof.stall.json'
        self.watch = stall.StallWatch('a' * 64, self.path)

    def test_only_qualified_node_report_runtime(self):
        self.assertTrue(stall.supported(['NODE_VERSION=20.20.2']))
        for env in ([], ['NODE_VERSION=unknown'], ['NODE_VERSION=8.1.3'],
                    ['NODE_VERSION=20.20.2', 'NODE_OPTIONS=--no-warnings']):
            self.assertFalse(stall.supported(env))
        with self.assertRaises(ValueError):
            stall.StallWatch('not-a-container-id', self.path)

    def test_waits_survive_missing_native_report(self):
        self.watch.save({'pid': 15, 'tasks': [
            {'tid': 15, 'state': 'S', 'wait': 'ep_poll'},
            {'tid': 16, 'state': 'R', 'wait': '0'},
        ]})
        row = json.loads(self.path.read_text())
        self.assertEqual(row['status'], 'unavailable')
        self.assertEqual(row['threads'], [])
        self.assertEqual([t['wait'] for t in row['tasks']], ['ep_poll', None])

    @unittest.skipUnless(os.name == 'posix' and shutil.which('node'), 'requires POSIX and Node')
    def test_guest_reader_rejects_links_fifos_and_oversized_files(self):
        directory = self.path.parent
        self.path.write_text('{"ok":true}')
        (directory / 'link').symlink_to(self.path)
        os.mkfifo(directory / 'pipe')
        with (directory / 'large').open('wb') as stream:
            stream.truncate(8 * 1024 * 1024 + 1)
        js = """
            const assert = require('node:assert/strict');
            const {readReport} = require(process.argv[1]);
            assert.deepEqual(readReport('proof.stall.json'), {ok:true});
            for (const file of ['link', 'pipe', 'large']) assert.throws(() => readReport(file));
        """
        script = Path(stall.__file__).with_name('verifier_snapshot.cjs')
        subprocess.run(['node', '-e', js, str(script)], cwd=directory, check=True, timeout=5)

    async def test_capture_transport_timeout_is_recorded_without_retrying(self):
        with patch.object(stall, '_docker', side_effect=TimeoutError) as run:
            await self.watch.capture(b'14:27')
        run.assert_awaited_once()
        self.assertEqual(json.loads(self.path.read_text())['status'], 'unavailable')

    async def test_progress_resets_window_and_capture_is_one_shot(self):
        states = [b'10:1', b'10:1', b'10:2', b'10:2', b'10:2']
        with patch.object(stall, 'POLL_SECONDS', 0), patch.object(stall, 'STALL_SECONDS', 2), \
                patch.object(stall, 'monotonic', side_effect=range(10)), \
                patch.object(self.watch, 'progress', side_effect=states) as poll, \
                patch.object(self.watch, 'capture', new_callable=AsyncMock) as capture:
            await self.watch.observe()
        self.assertEqual(poll.await_count, 5)
        capture.assert_awaited_once()

    async def test_no_progress_sample_cannot_confirm_a_stall(self):
        with patch.object(stall, 'POLL_SECONDS', 0), patch.object(stall, 'STALL_SECONDS', 1), \
                patch.object(stall, 'monotonic', side_effect=range(10)), \
                patch.object(self.watch, 'progress', side_effect=[b'x', b'', b'x', asyncio.CancelledError()]), \
                patch.object(self.watch, 'capture', new_callable=AsyncMock) as capture:
            with self.assertRaises(asyncio.CancelledError):
                await self.watch.observe()
        capture.assert_not_called()

    def test_untrusted_report_is_projected_and_never_overwrites(self):
        report = {'pid': 15, 'threads': [{'id': 0, 'native': ['uv_run', '/private/secret'],
                  'handles': ['timer', 'timer', 'secret'], 'environment': 'secret'}],
                  'environment': {'token': 'secret'}}
        self.watch.save(report)
        raw = self.path.read_text()
        self.assertNotIn('secret', raw)
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o600)
        thread = json.loads(raw)['threads'][0]
        self.assertEqual(thread['native'], ['uv_run'])
        self.assertEqual(thread['handles'], {'timer': 2})
        with self.assertRaises(FileExistsError):
            self.watch.save({})
        self.assertEqual(self.path.read_text(), raw)
