import json
import subprocess
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from agentdock.corpus import build_index
from agentdock.retrieval_eval import MAX_CASE_FILE_BYTES, evaluate


class RetrievalEvalTests(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = Path(directory.name)
        self.index = self.directory / "index.sqlite3"
        self.cases = self.directory / "cases.json"
        source = self.directory / "notes.md"
        source.write_text("Lease fencing.\n\nFencing token.\n", encoding="utf-8")
        build_index(self.index, [source])

    def write_cases(self, *cases):
        self.cases.write_text(json.dumps(cases), encoding="utf-8")

    def test_reports_rank_cutoff_and_misses(self):
        self.write_cases(
            {"query": "lease fencing", "source": "notes.md", "line": 1},
            {"query": "lease fencing", "source": "notes.md", "line": 3},
            {"query": "checkpoints", "source": "notes.md", "line": 3},
        )
        report = evaluate(self.index, self.cases, limit=2)
        self.assertAlmostEqual(report["recall_at_k"], 2 / 3)
        self.assertEqual(report["mrr_at_k"], 0.5)
        self.assertEqual([case["rank"] for case in report["cases"]], [1, 2, None])
        self.assertEqual(report["cases"][1]["results"][1], {
            "source": str(self.directory.resolve() / "notes.md"), "start_line": 3, "end_line": 3,
        })
        self.assertEqual(evaluate(self.index, self.cases, limit=1)["mrr_at_k"], 1 / 3)

    def test_accepts_expected_line_within_returned_context(self):
        self.write_cases({"query": "fencing", "source": "notes.md", "line": 2})
        self.assertEqual(evaluate(self.index, self.cases, context_lines=1)["recall_at_k"], 0)
        source = self.directory / "notes.md"
        source.write_text("Lease fencing.\nAdjacent background.\n", encoding="utf-8")
        build_index(self.index, [source])
        self.assertEqual(evaluate(self.index, self.cases, context_lines=1)["recall_at_k"], 1)

    def test_rejects_invalid_case_and_oversize_file(self):
        for fields in ({"line": True}, {"query": "???"}, {"query": "x" * 1001}, {"source": ""}):
            with self.subTest(fields=fields):
                case = {"query": "lease", "source": "notes.md", "line": 1} | fields
                self.write_cases(case)
                with self.assertRaisesRegex(ValueError, "case 1"):
                    evaluate(self.index, self.cases)
        self.write_cases()
        with self.assertRaisesRegex(ValueError, "nonempty"):
            evaluate(self.index, self.cases)
        self.cases.write_bytes(b" " * (MAX_CASE_FILE_BYTES + 1))
        with self.assertRaisesRegex(ValueError, "bytes"):
            evaluate(self.index, self.cases)

    def test_cli_outputs_json_and_reports_input_errors(self):
        command = [sys.executable, "-B", "-m", "agentdock.retrieval_eval",
                   str(self.index), str(self.cases)]
        self.write_cases({"query": "lease", "source": "notes.md", "line": 1})
        result = subprocess.run([*command, "--limit", "1"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)["mrr_at_k"], 1)
        bad_result = subprocess.run([*command, "--limit", "21"], capture_output=True, text=True)
        self.assertEqual(bad_result.returncode, 2, bad_result.stderr)
        self.assertIn("limit", bad_result.stderr)

    def test_cli_quality_gate_preserves_diagnostics_on_failure(self):
        self.write_cases(
            {"query": "lease", "source": "notes.md", "line": 1},
            {"query": "missing", "source": "notes.md", "line": 3},
        )
        command = [sys.executable, "-B", "-m", "agentdock.retrieval_eval",
                   str(self.index), str(self.cases), "--min-recall", "0.5", "--min-mrr"]
        result = subprocess.run([*command, "1"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 1, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual(report["quality_gate"], {
            "passed": False,
            "checks": {
                "recall_at_k": {"minimum": 0.5, "passed": True},
                "mrr_at_k": {"minimum": 1.0, "passed": False},
            },
        })
        self.assertEqual([case["rank"] for case in report["cases"]], [1, None])

        result = subprocess.run([*command, "0.5"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(json.loads(result.stdout)["quality_gate"]["passed"])

    def test_cli_rejects_invalid_quality_thresholds(self):
        self.write_cases({"query": "lease", "source": "notes.md", "line": 1})
        command = [sys.executable, "-B", "-m", "agentdock.retrieval_eval",
                   str(self.index), str(self.cases)]
        for flag, value in (("--min-recall", "nan"), ("--min-mrr", "inf"),
                            ("--min-recall", "-0.1"), ("--min-mrr", "1.1"),
                            ("--min-mrr", "high")):
            with self.subTest(flag=flag, value=value):
                result = subprocess.run([*command, flag, value], capture_output=True, text=True)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn(flag, result.stderr)
                self.assertEqual(result.stdout, "")

    def test_cli_compares_indexed_and_file_retrieval_on_same_cases(self):
        source = self.directory / "notes.md"
        source.write_text("New entry.\nLease fencing.\n", encoding="utf-8")
        self.write_cases(
            {"query": "lease", "source": "notes.md", "line": 1},
            {"query": "lease", "source": "notes.md", "line": 2},
        )
        result = subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.retrieval_eval", str(self.index), str(self.cases),
             "--limit", "1", "--min-mrr", "0.5", "--against-files", str(source)],
            capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual([case["rank"] for case in report["cases"]], [1, None])
        baseline = report["file_baseline"]
        self.assertEqual([case["rank"] for case in baseline["cases"]], [None, 1])
        self.assertEqual(baseline["mrr_at_k"], 0.5)
        self.assertEqual(baseline["limit"], report["limit"])

    def test_cli_reports_rank_changes_and_gates_regressions_against_previous_index(self):
        source = self.directory / "notes.md"
        candidate = self.directory / "candidate.sqlite3"
        source.write_text("Lease fencing.\n\nNew entry.\n", encoding="utf-8")
        build_index(candidate, [source])
        self.write_cases(
            {"query": "fencing", "source": "notes.md", "line": 3},
            {"query": "new entry", "source": "notes.md", "line": 3},
            {"query": "lease", "source": "notes.md", "line": 1},
            {"query": "missing", "source": "notes.md", "line": 1},
        )
        command = [sys.executable, "-B", "-m", "agentdock.retrieval_eval", str(candidate),
                   str(self.cases), "--against-index", str(self.index)]
        result = subprocess.run(command, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        comparison = report["index_comparison"]
        self.assertEqual(comparison["baseline"]["recall_at_k"], 0.5)
        self.assertEqual(comparison["recall_delta"], 0)
        self.assertEqual(comparison["mrr_delta"], 0.125)
        self.assertEqual(comparison["regressions"], [
            {"case": 1, "baseline_rank": 2, "candidate_rank": None},
        ])
        self.assertEqual(comparison["improvements"], [
            {"case": 2, "baseline_rank": None, "candidate_rank": 1},
        ])
        gated = subprocess.run([*command, "--fail-on-regression"], capture_output=True, text=True)
        self.assertEqual(gated.returncode, 1, gated.stderr)
        self.assertFalse(json.loads(gated.stdout)["quality_gate"]["passed"])

    def test_cli_regression_gate_requires_baseline_and_accepts_equal_ranks(self):
        self.write_cases({"query": "lease", "source": "notes.md", "line": 1})
        command = [sys.executable, "-B", "-m", "agentdock.retrieval_eval", str(self.index),
                   str(self.cases), "--fail-on-regression"]
        invalid = subprocess.run(command, capture_output=True, text=True)
        self.assertEqual(invalid.returncode, 2, invalid.stderr)
        self.assertIn("requires --against-index", invalid.stderr)
        same = subprocess.run([*command, "--against-index", str(self.index)],
                              capture_output=True, text=True)
        self.assertEqual(same.returncode, 0, same.stderr)
        self.assertTrue(json.loads(same.stdout)["quality_gate"]["passed"])

    def test_refresh_during_evaluation_does_not_mix_corpus_versions(self):
        import sqlite3
        from contextlib import closing
        from unittest.mock import patch

        from agentdock import retrieval_eval
        from agentdock.corpus import refresh_index

        with closing(sqlite3.connect(self.index)) as connection:
            connection.execute("PRAGMA journal_mode = WAL")
        self.write_cases(
            {"query": "fencing", "source": "notes.md", "line": 1},
            {"query": "fencing", "source": "notes.md", "line": 3},
        )
        search = retrieval_eval.search_snapshot
        calls = 0

        def search_then_refresh(*args, **kwargs):
            nonlocal calls
            results = search(*args, **kwargs)
            calls += 1
            if calls == 1:
                source = self.directory / "notes.md"
                source.write_text("Replacement without the matching term.\n", encoding="utf-8")
                refresh_index(self.index, [source])
            return results

        with patch.object(retrieval_eval, "search_snapshot", search_then_refresh):
            self.assertEqual(evaluate(self.index, self.cases)["recall_at_k"], 1)
        self.assertEqual(evaluate(self.index, self.cases)["recall_at_k"], 0)
