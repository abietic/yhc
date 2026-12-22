"""Best-effort stall snapshots for isolated Node verifier containers.

The report is diagnostic data from an untrusted guest, never a score or proof.
No PID from Docker's host namespace is used to signal a process.
"""

import asyncio
from collections import Counter
import json
import os
from pathlib import Path
import re
from time import monotonic
from uuid import uuid4


POLL_SECONDS = 10
STALL_SECONDS = 45
_MAX_OUTPUT = 256 * 1024
_HANDLES = frozenset('async check fs_event fs_poll idle loop pipe poll prepare process signal stream tcp timer tty udp'.split())

# Ignore the sampler itself. PID + start ticks distinguish successive submit
# processes, even if the grader buffers stdout until the entire test is done.
_PROGRESS = r"""
for p in /proc/[0-9]*; do
    [ "$p" = "/proc/$$" ] && continue
    read -r line < "$p/stat" || continue
    set -- ${line##*) }
    printf '%s:%s\n' "${p##*/}" "${20}"
done
for f in /logs/verifier/test-stdout.txt /tmp/npm_test.log /tmp/verifier_vitest.log \
         /tmp/npm_build.log /tmp/npm_submit1.log /tmp/npm_submit2.log; do
    if [ -f "$f" ]; then stat -c '%i %s %y' "$f"; fi
done
"""


def supported(env):
    """Do not replace existing Node options or enable flags on unknown images."""
    return (any(re.fullmatch(r'NODE_VERSION=(?:20|22|24)\.\d+\.\d+', s) for s in env)
            and not any(s.startswith('NODE_OPTIONS=') for s in env))


async def _docker(*args):
    # Bound both transport time and guest-controlled stdout. Never forward
    # stderr, which may contain task arguments or snippets of input.
    proc = await asyncio.create_subprocess_exec(
        'docker', 'exec', *args, stdin=asyncio.subprocess.DEVNULL,
        stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.DEVNULL)
    try:
        async with asyncio.timeout(10):
            buf = bytearray()
            while chunk := await proc.stdout.read(16384):
                buf.extend(chunk)
                if len(buf) > _MAX_OUTPUT:
                    return b''
            return bytes(buf) if await proc.wait() == 0 else b''
    finally:
        if proc.returncode is None:
            try:
                proc.kill()
            except ProcessLookupError:
                pass
            await proc.communicate()


def _items(values, limit):
    return values[:limit] if isinstance(values, list) else []


def _symbols(values):
    # No arbitrary paths, source strings, addresses, or command lines.
    return [s for s in _items(values, 64) if isinstance(s, str) and re.fullmatch(
        r'(?:node::|v8::|uv_|__|pthread_|epoll_|futex_|os::)[a-zA-Z0-9_:.$]{1,140}', s)]


def _handles(values):
    return dict(Counter(h for h in _items(values, 512) if isinstance(h, str) and h in _HANDLES))


class StallWatch:
    def __init__(self, container, path):
        if not re.fullmatch(r'[a-f0-9]{64}', container):
            raise ValueError('expected full verifier container ID')
        self.container = container
        self.path = path
        self.directory = '/dev/shm/yhc-' + uuid4().hex

    @property
    def options(self):
        return ('--report-on-signal --report-signal=SIGWINCH '
                f'--report-filename={self.directory}/stall.json')

    async def progress(self):
        return await _docker(self.container, '/bin/sh', '-c', _PROGRESS)

    async def observe(self):
        previous = None
        while True:
            await asyncio.sleep(POLL_SECONDS)
            try:
                current = await self.progress()
            except OSError:
                current = b''
            now = monotonic()
            if not current or previous != current:
                previous, since = current, now
            elif now - since >= STALL_SECONDS:
                await self.capture(current)
                return

    async def capture(self, progress):
        identities = re.findall(rb'(?m)^\d{1,9}:\d{1,20}$', progress)[:128]
        try:
            script = Path(__file__).with_name('verifier_snapshot.cjs').read_text()
            data = await _docker('-w', '/', '-e', 'NODE_OPTIONS=', self.container,
                                 '/usr/local/bin/node', '-e', script, self.directory,
                                 b','.join(identities).decode('ascii'))
            report = json.loads(data)
        except (OSError, ValueError, RecursionError):
            report = {}
        self.save(report if isinstance(report, dict) else {})

    def save(self, report):
        threads = []
        for t in _items(report.get('threads'), 64):
            if not isinstance(t, dict) or type(t.get('id')) is not int:
                continue
            threads.append(dict(id=t['id'], native=_symbols(t.get('native', [])),
                                handles=_handles(t.get('handles', [])),
                                referenced=_handles(t.get('referenced', []))))
        tasks = []
        for t in _items(report.get('tasks'), 128):
            if not isinstance(t, dict) or type(t.get('tid')) is not int:
                continue
            if not isinstance(t.get('state'), str) or not re.fullmatch('[RSDZTtXIP]', t['state']):
                continue
            wait = t.get('wait') if isinstance(t.get('wait'), str) else ''
            tasks.append(dict(tid=t['tid'], state=t['state'],
                              wait=wait if re.fullmatch('[a-zA-Z_][a-zA-Z0-9_]{0,63}', wait) else None))
        pid = report.get('pid')
        count = report.get('candidate_count')
        row = dict(version=1, container_id=self.container, stall_seconds=STALL_SECONDS,
                   candidate_count=count if type(count) is int and 0 <= count <= 128 else None,
                   pid=pid if type(pid) is int else None, threads=threads, tasks=tasks,
                   status='captured' if any(t['native'] for t in threads) else 'unavailable')
        with open(self.path, 'x', opener=lambda path, flags: os.open(path, flags, 0o600)) as out:
            json.dump(row, out, sort_keys=True)
            out.write('\n')
