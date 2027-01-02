import json
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

from agentdock.execution_timeline import inspect_capture
from test_execution_timeline import OTHER_RUN, RUN, event


class ExecutionArchiveTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)
        self.archive = self.directory / "events.sqlite"
        self.capture = self.directory / "incoming.jsonl"

    def command(self, *args):
        return subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.execution_archive", *map(str, args)],
            capture_output=True, text=True, timeout=5,
        )

    def ingest(self, *records):
        with self.capture.open("wb") as stream:
            for record in records:
                stream.write(record if isinstance(record, bytes) else json.dumps(record).encode())
                stream.write(b"\n")
        return self.command("import", self.archive, self.capture)

    def export(self, tenant="local", run=RUN, *args):
        return self.command("export", self.archive, "--tenant", tenant, "--run-id", run, *args)

    def test_import_deduplicates_and_export_pages_survive_across_processes(self):
        first, second, third = event(1), event(2), event(3)
        other_tenant = event(2, tenant="different", event_id=OTHER_RUN)
        other_run = event(5, run=OTHER_RUN)
        result = self.ingest(third, first, first, other_tenant, other_run)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {"inserted": 4, "duplicates": 1})

        result = self.ingest(second, json.dumps(first, sort_keys=True).encode())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {"inserted": 1, "duplicates": 1})

        first_page = self.export("local", RUN.upper(), "--limit", 2)
        second_page = self.export("local", RUN, "--after-sequence", 2)
        for page in (first_page, second_page):
            self.assertEqual(page.returncode, 0, page.stderr)
        self.assertEqual([json.loads(line) for line in first_page.stdout.splitlines()], [first, second])
        self.assertEqual(json.loads(second_page.stdout), third)
        self.assertEqual(json.loads(self.export("different").stdout), other_tenant)

        exported = self.directory / "export.jsonl"
        exported.write_text(first_page.stdout + second_page.stdout, encoding="utf-8")
        report = inspect_capture(exported)
        self.assertEqual(report["timelines"][0]["events"], [first, second, third])
        self.assertEqual(report["timelines"][0]["missing_sequences"], [])

    def test_conflicting_or_invalid_capture_rolls_back_new_events(self):
        first = event(1)
        self.assertEqual(self.ingest(first).returncode, 0)
        cases = [
            (event(3, event_id=first["event_id"]), "conflicting event ID"),
            (event(1, event_id=OTHER_RUN), "conflicting sequence"),
            (event(3, payload=[]), "payload"),
        ]
        for conflict, reason in cases:
            with self.subTest(reason=reason):
                result = self.ingest(event(2), conflict)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertEqual(result.stdout, "")
                self.assertIn("line 2", result.stderr)
                self.assertIn(reason, result.stderr)
                self.assertEqual(json.loads(self.export().stdout), first)

    def test_export_validates_cursor_and_never_creates_missing_archive(self):
        missing = self.export()
        self.assertEqual(missing.returncode, 2, missing.stderr)
        self.assertFalse(self.archive.exists())

        self.assertEqual(self.ingest(event(1)).returncode, 0)
        for args in [("--limit", "0"), ("--after-sequence", "-1"), ("--after-sequence", str(2**63))]:
            with self.subTest(args=args):
                result = self.export("local", RUN, *args)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertNotIn("Traceback", result.stderr)
        result = self.export("local", RUN, "--after-sequence", 1)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "")

    def test_import_rejects_unrelated_database_without_modifying_it(self):
        with closing(sqlite3.connect(self.archive)) as conn, conn:
            conn.execute("CREATE TABLE notes (name TEXT)")
            conn.execute("INSERT INTO notes VALUES ('keep')")
        before = self.archive.read_bytes()
        result = self.ingest(event(1))
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn("archive", result.stderr)
        self.assertEqual(self.archive.read_bytes(), before)
