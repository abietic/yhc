#!/usr/bin/env python3
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


BACKEND = Path(__file__).with_name("backend.py")


class BackendProcess:
    def __init__(self):
        self.process = subprocess.Popen(
            [sys.executable, str(BACKEND)],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
        )

    def send(self, payload):
        self.process.stdin.write(json.dumps(payload) + "\n")
        self.process.stdin.flush()
        return json.loads(self.process.stdout.readline())

    def close(self):
        self.process.stdin.close()
        result = self.process.wait(timeout=5)
        self.process.stdout.close()
        return result


class SQLiteSessionBackendTest(unittest.TestCase):
    def setUp(self):
        self.tempdir = tempfile.TemporaryDirectory()
        self.directory = Path(self.tempdir.name)

    def tearDown(self):
        self.tempdir.cleanup()

    def begin(self, write):
        process = BackendProcess()
        self.assertEqual(process.send({"version": 1, "op": "hello"})["status"], "ok")
        self.assertEqual(
            process.send({"version": 1, "op": "begin", "directory": str(self.directory), "write": write})["status"],
            "ok",
        )
        return process

    def test_write_then_read_only_commit_restores_projection(self):
        writer = self.begin(True)
        (self.directory / "session.jsonl").write_text("saved\n")
        self.assertEqual(writer.send({"version": 1, "op": "commit"})["status"], "ok")
        self.assertEqual(writer.close(), 0)

        (self.directory / "session.jsonl").unlink()
        reader = self.begin(False)
        self.assertEqual((self.directory / "session.jsonl").read_text(), "saved\n")
        self.assertEqual(reader.send({"version": 1, "op": "commit"})["status"], "ok")
        self.assertEqual(reader.close(), 0)

    def test_abort_keeps_previous_authoritative_value(self):
        writer = self.begin(True)
        (self.directory / "session.jsonl").write_text("stable\n")
        writer.send({"version": 1, "op": "commit"})
        writer.close()

        writer = self.begin(True)
        (self.directory / "session.jsonl").write_text("discarded\n")
        self.assertEqual(writer.send({"version": 1, "op": "abort"})["status"], "ok")
        self.assertEqual(writer.close(), 0)
        (self.directory / "session.jsonl").unlink()

        reader = self.begin(False)
        self.assertEqual((self.directory / "session.jsonl").read_text(), "stable\n")
        reader.send({"version": 1, "op": "abort"})
        reader.close()

    def test_rejects_unknown_protocol_versions(self):
        for version in (False, 2):
            process = BackendProcess()
            reply = process.send({"version": version, "op": "hello"})
            self.assertEqual(reply, {"version": 1, "status": "error", "code": "incompatible_format"})
            self.assertEqual(process.close(), 1)

    def test_missing_database_does_not_delete_existing_projection(self):
        transcript = self.directory / "session.jsonl"
        transcript.write_text("last-copy\n")
        process = BackendProcess()
        self.assertEqual(process.send({"version": 1, "op": "hello"})["status"], "ok")
        reply = process.send({"version": 1, "op": "begin", "directory": str(self.directory), "write": False})
        self.assertEqual(reply["code"], "incompatible_format")
        self.assertEqual(process.close(), 1)
        self.assertEqual(transcript.read_text(), "last-copy\n")

    def test_rejects_existing_empty_database(self):
        (self.directory / ".yhc-session-store.sqlite3").write_bytes(b"")
        process = BackendProcess()
        self.assertEqual(process.send({"version": 1, "op": "hello"})["status"], "ok")
        reply = process.send({"version": 1, "op": "begin", "directory": str(self.directory), "write": False})
        self.assertEqual(reply["code"], "incompatible_format")
        self.assertEqual(process.close(), 1)


if __name__ == "__main__":
    unittest.main()
