import json
import sqlite3
import subprocess
import sys
import unittest
from contextlib import closing
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from agentdock.corpus import (
    build_index,
    build_index_batch,
    inspect_index,
    read_snapshot,
    refresh_index,
    search_index,
)


class CorpusTests(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = Path(directory.name)
        self.index = self.directory / "index #?.sqlite3"
        self.source = self.directory / "notes.md"
        self.source.write_text("Lease expiry.\n\nLease fencing.\nFencing token.\n", encoding="utf-8")

    def test_ranks_matches_and_preserves_stored_excerpt_after_source_disappears(self):
        result = build_index(self.index, [self.source, self.source])
        self.assertEqual(result, {"sources": 1, "passages": 3})
        self.source.unlink()
        self.assertEqual(search_index(self.index, 'LEASE "fencing"*', limit=1), [{
            "source": str(self.source.resolve()),
            "start_line": 3,
            "end_line": 3,
            "text": "Lease fencing.",
        }])
        self.assertEqual(search_index(self.index, "unknown"), [])

    def test_rebuild_replaces_entire_snapshot_and_failed_rebuild_keeps_it(self):
        build_index(self.index, [self.source])
        replacement = self.directory / "replacement.txt"
        replacement.write_text("Durable checkpoints.\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "regular file"):
            build_index(self.index, [replacement, self.directory / "missing.txt"])
        self.assertTrue(search_index(self.index, "lease"))

        build_index(self.index, [replacement])
        self.assertEqual(search_index(self.index, "lease"), [])
        self.assertEqual(search_index(self.index, "checkpoints")[0]["source"],
                         str(replacement.resolve()))

    def test_cli_sync_updates_changed_sources_and_prunes_removed_sources(self):
        stable = self.directory / "stable.md"
        stable.write_text("Stable document.\n", encoding="utf-8")
        removed = self.directory / "removed.md"
        removed.write_text("Obsolete document.\n", encoding="utf-8")
        build_index(self.index, [self.source, stable, removed])
        self.source.write_text("\nLatest leases.\n", encoding="utf-8")
        removed.unlink()
        added = self.directory / "added.md"
        added.write_text("New checkpoints.\n", encoding="utf-8")

        result = subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.corpus", "sync", str(self.index),
             str(self.source), str(stable), str(added)],
            capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {
            "added": 1, "updated": 1, "removed": 1, "unchanged": 1, "passages": 3,
        })
        self.assertEqual(search_index(self.index, "obsolete fencing"), [])
        self.assertEqual(search_index(self.index, "latest")[0]["start_line"], 2)
        self.assertEqual(search_index(self.index, "stable")[0]["source"], str(stable.resolve()))
        self.assertEqual(search_index(self.index, "checkpoints")[0]["source"], str(added.resolve()))

    def test_invalid_sync_keeps_previous_snapshot(self):
        build_index(self.index, [self.source])
        replacement = self.directory / "replacement.md"
        replacement.write_text("New checkpoints.\n", encoding="utf-8")
        result = subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.corpus", "sync", str(self.index),
             str(replacement), str(self.directory / "missing.md")],
            capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn("regular file", result.stderr)
        self.assertEqual(search_index(self.index, "checkpoints"), [])
        self.assertTrue(search_index(self.index, "lease"))

    def test_context_stops_at_blank_lines_and_suppresses_overlapping_results(self):
        build_index(self.index, [self.source])
        passages = search_index(self.index, "fencing", limit=2, context_lines=3)
        self.assertEqual(passages, [{
            "source": str(self.source.resolve()),
            "start_line": 3,
            "end_line": 4,
            "text": "Lease fencing.\nFencing token.",
        }])

    def test_context_preserves_passage_cap_and_continues_to_later_matches(self):
        first = "Lease lease " + "x" * 780
        self.source.write_text(f"Before the match\n{first}\nLease\n\nLease notes\nDetails.\n",
                               encoding="utf-8")
        other = self.directory / "other.md"
        other.write_text("Background.\n", encoding="utf-8")
        build_index(self.index, [self.source, other])
        passages = search_index(self.index, "lease", limit=2, context_lines=3)
        self.assertEqual([(row["start_line"], row["end_line"], row["text"]) for row in passages],
                         [(2, 3, first + "\nLease"), (5, 6, "Lease notes\nDetails.")])

    def test_preserves_unrelated_database_and_search_does_not_create_missing_index(self):
        with self.assertRaises(sqlite3.OperationalError):
            search_index(self.index, "lease")
        self.assertFalse(self.index.exists())

        with closing(sqlite3.connect(self.index)) as connection, connection:
            connection.execute("CREATE TABLE unrelated (text)")
        original = self.index.read_bytes()
        with self.assertRaisesRegex(ValueError, "not an AgentDock corpus index"):
            build_index(self.index, [self.source])
        self.assertEqual(self.index.read_bytes(), original)

    def test_cli_build_and_search_across_processes(self):
        command = [sys.executable, "-B", "-m", "agentdock.corpus"]
        build = subprocess.run([*command, "build", str(self.index), str(self.source)],
                               capture_output=True, text=True)
        self.assertEqual(build.returncode, 0, build.stderr)
        self.assertEqual(json.loads(build.stdout), {"sources": 1, "passages": 3})
        search = subprocess.run([*command, "search", str(self.index), "fencing token"],
                                capture_output=True, text=True)
        self.assertEqual(search.returncode, 0, search.stderr)
        self.assertEqual(json.loads(search.stdout)[0]["start_line"], 4)


    def test_inspect_reports_sorted_inventory_from_saved_passages(self):
        earlier = self.directory / "earlier.txt"
        earlier.write_text("\nFirst passage.\n \nSecond passage.\n\n", encoding="utf-8")
        blank = self.directory / "blank.txt"
        blank.write_text(" \n", encoding="utf-8")
        build_index(self.index, [self.source, earlier, blank])
        earlier_path = str(earlier.resolve())
        earlier.unlink()
        result = inspect_index(self.index)
        self.assertEqual(result, {
            "schema_version": 1,
            "source_count": 2,
            "passage_count": 5,
            "sources": [
                {"source": earlier_path, "passages": 2, "start_line": 2, "end_line": 4},
                {"source": str(self.source.resolve()), "passages": 3, "start_line": 1, "end_line": 4},
            ],
        })
        command = [sys.executable, "-B", "-m", "agentdock.corpus", "inspect", str(self.index)]
        inspect = subprocess.run(command, capture_output=True, text=True)
        self.assertEqual(inspect.returncode, 0, inspect.stderr)
        self.assertEqual(json.loads(inspect.stdout), result)

    def test_inspect_reports_empty_passage_inventory(self):
        self.source.write_text("\n \n", encoding="utf-8")
        build_index(self.index, [self.source])
        self.assertEqual(inspect_index(self.index), {
            "schema_version": 1,
            "source_count": 0,
            "passage_count": 0,
            "sources": [],
        })

    def test_refresh_replaces_changed_lines_and_keeps_other_sources(self):
        other = self.directory / "other.txt"
        other.write_text("Stable checkpoints.\n", encoding="utf-8")
        build_index(self.index, [self.source, other])
        self.source.write_text("Revised notes.\nRecovery uses fencing.\n", encoding="utf-8")
        self.assertEqual(refresh_index(self.index, [self.source]),
                         {"sources": 1, "passages": 2})
        self.assertEqual(search_index(self.index, "lease"), [])
        self.assertEqual(search_index(self.index, "checkpoints")[0]["source"],
                         str(other.resolve()))
        result = search_index(self.index, "fencing", context_lines=1)[0]
        self.assertEqual((result["start_line"], result["end_line"]), (1, 2))

    def test_refresh_limit_rolls_back_updates(self):
        sources = []
        for number in range(32):
            path = self.directory / f"file-{number}.txt"
            path.write_text(f"Original entry {number}.", encoding="utf-8")
            sources.append(path)
        build_index(self.index, sources)
        sources[0].write_text("Uncommitted replacement.", encoding="utf-8")
        extra = self.directory / "extra.txt"
        extra.write_text("Overflow source.", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "exceeds 32"):
            refresh_index(self.index, [sources[0], extra])
        self.assertEqual(search_index(self.index, "uncommitted"), [])
        self.assertEqual(search_index(self.index, "overflow"), [])
        self.assertTrue(search_index(self.index, "original"))

    def test_brief_uses_indexed_excerpts_and_does_not_replace_output(self):
        build_index(self.index, [self.source])
        self.source.unlink()
        output = self.directory / "brief.json"
        command = [sys.executable, "-B", "-m", "agentdock.corpus", "brief", str(self.index),
                   "fencing", "--limit", "1", "--context-lines", "1", "--output", str(output)]
        brief = subprocess.run(command, capture_output=True, text=True)
        self.assertEqual(brief.returncode, 0, brief.stderr)
        original = output.read_bytes()
        evidence = [{
            "source": str(self.source.resolve()), "start_line": 3, "end_line": 4,
            "text": "Lease fencing.\nFencing token.",
        }]
        self.assertEqual(json.loads(original), {
            "findings": [{"text": evidence[0]["text"], "citation": 1}],
            "evidence": evidence,
        })
        again = subprocess.run(command, capture_output=True, text=True)
        self.assertNotEqual(again.returncode, 0)
        self.assertEqual(output.read_bytes(), original)

    def test_batch_preserves_query_order_duplicates_and_no_matches(self):
        build_index(self.index, [self.source])
        queries = self.directory / "queries.json"
        queries.write_text(json.dumps(["fencing", "unknown", "fencing"]), encoding="utf-8")
        command = [sys.executable, "-B", "-m", "agentdock.corpus", "batch", str(self.index),
                   str(queries), "--limit", "1"]
        batch = subprocess.run(command, capture_output=True, text=True)
        self.assertEqual(batch.returncode, 0, batch.stderr)
        first, second, third = json.loads(batch.stdout)
        self.assertEqual(first["query"], "fencing")
        self.assertEqual(len(first["evidence"]), 1)
        self.assertEqual(first, third)
        self.assertEqual(second, {"query": "unknown", "findings": [], "evidence": []})

        for invalid in ({}, ["word"] * 33, ["!"], ["x" * 1001], ["word", None]):
            with self.subTest(invalid=invalid):
                queries.write_text(json.dumps(invalid), encoding="utf-8")
                batch = subprocess.run(command, capture_output=True, text=True)
                self.assertEqual(batch.returncode, 2)
                self.assertIn("1–32 searchable queries", batch.stderr)
                self.assertEqual(batch.stdout, "")

    def test_batch_opens_one_read_snapshot(self):
        build_index(self.index, [self.source])
        with patch("agentdock.corpus.read_snapshot", wraps=read_snapshot) as read:
            reports = build_index_batch(self.index, ["lease", "fencing"])
        read.assert_called_once_with(self.index)
        self.assertEqual([report["query"] for report in reports], ["lease", "fencing"])
