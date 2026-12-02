#!/usr/bin/env python3
"""SQLite session-storage service example.

The host sends one JSON request per line and keeps this process alive while it
uses the materialized JSONL files.  ``begin`` opens an SQLite transaction and
hydrates the projection, then ``commit`` captures JSONL changes atomically.
Only JSONL entries belong to this provider. Other files in the directory are
host-owned sidecars and are never read, removed, or written by this program.
"""

import hashlib
import json
import os
import sqlite3
import stat
import sys
import tempfile
from pathlib import Path


PROTOCOL_VERSION = 1
SCHEMA_VERSION = 1
DATABASE_NAME = ".yhc-session-store.sqlite3"
APPLICATION_ID = 0x59484353  # YHCS
TABLE_SQL = (
    "CREATE TABLE transcripts "
    "(name TEXT PRIMARY KEY, content BLOB NOT NULL, digest TEXT NOT NULL, modified_ns INTEGER NOT NULL)"
)
MAX_REQUEST_BYTES = 64 * 1024


class ProtocolError(Exception):
    def __init__(self, code):
        super().__init__(code)
        self.code = code


def reply(status, code=None):
    message = {"version": PROTOCOL_VERSION, "status": status}
    if code:
        message["code"] = code
    sys.stdout.write(json.dumps(message, separators=(",", ":")) + "\n")
    sys.stdout.flush()


def request(source):
    line = source.readline(MAX_REQUEST_BYTES + 1)
    if not line:
        return None
    if len(line) > MAX_REQUEST_BYTES:
        raise ProtocolError("invalid_request")
    try:
        value = json.loads(line)
    except (TypeError, ValueError, UnicodeError) as error:
        raise ProtocolError("invalid_request") from error
    version = value.get("version") if isinstance(value, dict) else None
    if not isinstance(version, int) or isinstance(version, bool) or version != PROTOCOL_VERSION:
        raise ProtocolError("incompatible_format")
    operation = value.get("op")
    if not isinstance(operation, str):
        raise ProtocolError("invalid_request")
    return value


def regular_file(path, absent=False):
    try:
        info = os.lstat(path)
    except FileNotFoundError:
        if absent:
            return False
        raise ProtocolError("unsafe_path")
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
        raise ProtocolError("unsafe_path")
    return True


def transcript_name(name):
    if not isinstance(name, str) or not name.endswith(".jsonl"):
        raise ProtocolError("unsafe_path")
    candidate = Path(name)
    if candidate.name != name or name == ".jsonl" or any(char in name for char in ("\x00", "\\", ":")):
        raise ProtocolError("unsafe_path")
    return name


class Store:
    def __init__(self, directory):
        if not isinstance(directory, str) or not os.path.isabs(directory):
            raise ProtocolError("unsafe_path")
        os.umask(0o077)
        self.directory = Path(directory)
        self.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        directory_status = os.lstat(self.directory)
        if not stat.S_ISDIR(directory_status.st_mode):
            raise ProtocolError("unsafe_path")
        self.database = self.directory / DATABASE_NAME
        self.database_existed = self.database.exists()
        self._check_database_files()
        if self.database_existed and self.database.stat().st_size == 0:
            raise ProtocolError("incompatible_format")
        if not self.database_existed and self._has_projection():
            raise ProtocolError("incompatible_format")
        try:
            self.connection = sqlite3.connect(self.database, isolation_level=None)
            self.connection.execute("PRAGMA trusted_schema=OFF")
            self._create_schema()
            self.connection.execute("PRAGMA journal_mode=WAL")
            self.connection.execute("PRAGMA synchronous=FULL")
            self.connection.execute("BEGIN IMMEDIATE")
        except sqlite3.OperationalError as error:
            raise ProtocolError("storage_error") from error
        except sqlite3.DatabaseError as error:
            raise ProtocolError("incompatible_format") from error

    def _check_database_files(self):
        for suffix in ("", "-journal", "-wal", "-shm"):
            regular_file(str(self.database) + suffix, absent=True)

    def _has_projection(self):
        with os.scandir(self.directory) as entries:
            for entry in entries:
                if entry.name.endswith(".jsonl"):
                    regular_file(entry.path)
                    return True
        return False

    def _create_schema(self):
        version = self.connection.execute("PRAGMA user_version").fetchone()[0]
        if self.database_existed:
            app = self.connection.execute("PRAGMA application_id").fetchone()[0]
            schema = self.connection.execute(
                "SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY name"
            ).fetchall()
            if version != SCHEMA_VERSION or app != APPLICATION_ID or schema != [(TABLE_SQL,)]:
                raise ProtocolError("incompatible_format")
            return
        self.connection.execute("BEGIN IMMEDIATE")
        self.connection.execute(TABLE_SQL)
        self.connection.execute(f"PRAGMA user_version={SCHEMA_VERSION}")
        self.connection.execute(f"PRAGMA application_id={APPLICATION_ID}")
        self.connection.execute("COMMIT")

    def hydrate(self):
        rows = self.connection.execute("SELECT name, content, digest, modified_ns FROM transcripts ORDER BY name")
        stored = set()
        for name, content, digest, modified_ns in rows:
            name = transcript_name(name)
            if not isinstance(content, bytes) or not isinstance(digest, str) or not isinstance(modified_ns, int):
                raise ProtocolError("incompatible_format")
            if hashlib.sha256(content).hexdigest() != digest:
                raise ProtocolError("incompatible_format")
            stored.add(name)
            target = self.directory / name
            if regular_file(target, absent=True):
                with target.open("rb") as existing:
                    if hashlib.sha256(existing.read()).hexdigest() == digest:
                        continue
            self._replace_file(target, content, modified_ns)

        with os.scandir(self.directory) as entries:
            for entry in entries:
                if not entry.name.endswith(".jsonl"):
                    continue
                name = transcript_name(entry.name)
                regular_file(entry.path)
                if name not in stored:
                    os.unlink(entry.path)

    def _replace_file(self, target, content, modified_ns):
        descriptor, temporary = tempfile.mkstemp(prefix=".yhc-session-", dir=self.directory)
        try:
            with os.fdopen(descriptor, "wb") as output:
                output.write(content)
                output.flush()
                os.fsync(output.fileno())
            os.chmod(temporary, 0o600)
            os.utime(temporary, ns=(modified_ns, modified_ns))
            os.replace(temporary, target)
        except Exception:
            try:
                os.unlink(temporary)
            except FileNotFoundError:
                pass
            raise

    def capture(self):
        current = set()
        with os.scandir(self.directory) as entries:
            for entry in entries:
                if not entry.name.endswith(".jsonl"):
                    continue
                name = transcript_name(entry.name)
                regular_file(entry.path)
                current.add(name)
                with open(entry.path, "rb") as source:
                    content = source.read()
                metadata = os.stat(entry.path, follow_symlinks=False)
                digest = hashlib.sha256(content).hexdigest()
                existing = self.connection.execute("SELECT digest FROM transcripts WHERE name=?", (name,)).fetchone()
                if existing is None:
                    self.connection.execute(
                        "INSERT INTO transcripts(name, content, digest, modified_ns) VALUES(?, ?, ?, ?)",
                        (name, content, digest, metadata.st_mtime_ns),
                    )
                elif existing[0] != digest:
                    self.connection.execute(
                        "UPDATE transcripts SET content=?, digest=?, modified_ns=? WHERE name=?",
                        (content, digest, metadata.st_mtime_ns, name),
                    )
        rows = self.connection.execute("SELECT name FROM transcripts")
        for (name,) in rows:
            name = transcript_name(name)
            if name not in current:
                self.connection.execute("DELETE FROM transcripts WHERE name=?", (name,))

    def commit(self):
        self.capture()
        self._finish("COMMIT")

    def read_commit(self):
        self._finish("COMMIT")

    def _finish(self, statement):
        self.connection.execute(statement)
        self.connection.close()
        self.connection = None

    def rollback(self):
        if self.connection is not None:
            try:
                self.connection.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            self.connection.close()
            self.connection = None


def main():
    store = None
    try:
        hello = request(sys.stdin.buffer)
        if hello is None:
            return 0
        if hello["op"] != "hello":
            raise ProtocolError("invalid_request")
        reply("ok")

        begin = request(sys.stdin.buffer)
        if begin is None:
            return 0
        if begin["op"] != "begin" or not isinstance(begin.get("write"), bool):
            raise ProtocolError("invalid_request")
        store = Store(begin.get("directory"))
        store.hydrate()
        reply("ok")

        finish = request(sys.stdin.buffer)
        if finish is None:
            return 0
        if finish["op"] == "commit":
            if begin["write"]:
                store.commit()
            else:
                store.read_commit()
            store = None
            reply("ok")
            return 0
        if finish["op"] == "abort":
            store.rollback()
            store = None
            reply("ok")
            return 0
        raise ProtocolError("invalid_request")
    except ProtocolError as error:
        if store is not None:
            store.rollback()
        reply("error", error.code)
        return 1
    except (OSError, sqlite3.Error):
        if store is not None:
            store.rollback()
        reply("error", "storage_error")
        return 1
    finally:
        if store is not None:
            store.rollback()


if __name__ == "__main__":
    raise SystemExit(main())
