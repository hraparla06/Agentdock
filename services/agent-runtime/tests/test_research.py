from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from agentdock.research import MAX_SOURCE_BYTES, find_passages


class ResearchTests(unittest.TestCase):
    def test_ranks_term_coverage_and_preserves_source_lines(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            source.write_text("Lease lease lease.\n\nLease fencing.\n", encoding="utf-8")
            result = find_passages("LEASE fencing", [source, source], limit=2)
            self.assertEqual([match["start_line"] for match in result], [3, 1])
            self.assertEqual(result[0], {
                "source": str(source.resolve()),
                "start_line": 3,
                "end_line": 3,
                "text": "Lease fencing.",
            })
            self.assertEqual(find_passages("missing", [source]), [])

    def test_rejects_oversized_sources(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_bytes(b"x" * (MAX_SOURCE_BYTES + 1))
            with self.assertRaisesRegex(ValueError, "exceeds 1 MiB"):
                find_passages("x", [source])


class ResearchBriefTests(unittest.IsolatedAsyncioTestCase):
    async def test_brief_resolves_citations_to_supplied_passages(self):
        from agentdock.models import FixtureProvider, ModelGateway
        from agentdock.research import build_brief

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            source.write_text("Workers resume from checkpoints.\n", encoding="utf-8")
            provider = FixtureProvider({"summary": "Workers can resume.", "citations": [1]})
            brief = await build_brief("checkpoints", [source], ModelGateway(provider, concurrency=1))
            self.assertEqual(brief["summary"], "Workers can resume.")
            self.assertEqual(brief["evidence"][0]["source"], str(source.resolve()))
            self.assertEqual(brief["evidence"][0]["start_line"], 1)

    async def test_brief_rejects_unknown_citations(self):
        from agentdock.models import FixtureProvider, ModelGateway
        from agentdock.research import build_brief

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            source.write_text("Workers resume from checkpoints.\n", encoding="utf-8")
            provider = FixtureProvider({"summary": "Workers can resume.", "citations": [2]})
            with self.assertRaisesRegex(ValueError, "invalid citations"):
                await build_brief("checkpoints", [source], ModelGateway(provider, concurrency=1))


class PassageContextTests(unittest.TestCase):
    def test_cites_query_terms_across_adjacent_lines(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            source.write_text("Lease expiry.\nFencing rejects stale writes.\n\nOther topic.\n",
                              encoding="utf-8")
            matches = find_passages("lease fencing", [source], context_lines=1)
            self.assertEqual(matches, [{
                "source": str(source.resolve()),
                "start_line": 1,
                "end_line": 2,
                "text": "Lease expiry.\nFencing rejects stale writes.",
            }])


class ResearchExportTests(unittest.TestCase):
    def test_cli_saves_json_without_overwriting_reports_or_sources(self):
        import json
        import subprocess
        import sys

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Workers resume from checkpoints.\n", encoding="utf-8")
            output = Path(directory) / "report.json"
            command = [sys.executable, "-B", "-m", "agentdock.research",
                       "checkpoints", str(source), "--output"]
            report = subprocess.run([*command, str(output)], capture_output=True, text=True)
            self.assertEqual(report.returncode, 0, report.stderr)
            self.assertEqual(json.loads(output.read_text())[0]["start_line"], 1)
            for existing in (source, output):
                original = existing.read_bytes()
                duplicate = subprocess.run([*command, str(existing)], capture_output=True, text=True)
                self.assertEqual(duplicate.returncode, 2, duplicate.stderr)
                self.assertEqual(existing.read_bytes(), original)


class EvidenceRankingTests(unittest.TestCase):
    def test_question_words_and_overlapping_windows_do_not_crowd_out_evidence(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            source.write_text(
                "How do the workers respond?\n\n"
                "Fencing prevents stale writes.\nFencing checks the lease epoch.\n\n"
                "Stale writes are rejected.\n", encoding="utf-8",
            )
            matches = find_passages("how do the workers prevent stale writes", [source],
                                    context_lines=1, limit=2)
            self.assertEqual([match["start_line"] for match in matches], [3, 6])


class ExtractiveBriefTests(unittest.TestCase):
    def test_cli_preserves_source_qualifiers_in_structured_brief(self):
        import json
        import subprocess
        import sys

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.md"
            excerpt = "The coordinator rejects writes only when the fencing token is obsolete."
            source.write_text(excerpt + "\n", encoding="utf-8")
            command = [sys.executable, "-B", "-m", "agentdock.research",
                       "fencing token", str(source), "--extractive"]
            response = subprocess.run(command, capture_output=True, text=True)
            self.assertEqual(response.returncode, 0, response.stderr)
            brief = json.loads(response.stdout)
            self.assertEqual(brief["findings"], [{"text": excerpt, "citation": 1}])
            self.assertEqual(brief["evidence"][0]["start_line"], 1)
            conflicting = subprocess.run(
                [*command, "--backend", "ollama", "--model", "unused"],
                capture_output=True, text=True,
            )
            self.assertEqual(conflicting.returncode, 2)


class ReportVerificationTests(unittest.TestCase):
    def test_verifies_saved_citations_and_detects_source_changes(self):
        import json
        import subprocess
        import sys

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Workers resume from checkpoints.\n", encoding="utf-8")
            report = Path(directory) / "brief.json"
            command = [sys.executable, "-B", "-m", "agentdock.research"]
            created = subprocess.run(
                [*command, "checkpoints", str(source), "--extractive", "--output", str(report)],
                capture_output=True, text=True,
            )
            self.assertEqual(created.returncode, 0, created.stderr)
            verify = [*command, "--verify-report", str(report), str(source)]
            valid = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(valid.returncode, 0, valid.stderr)
            self.assertEqual(json.loads(valid.stdout), {"verified": 1})
            source.write_text("The original evidence was edited.\n", encoding="utf-8")
            stale = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(stale.returncode, 2)
            self.assertIn("source text changed", stale.stderr)
            unapproved = subprocess.run([*verify[:-1], str(report)], capture_output=True, text=True)
            self.assertEqual(unapproved.returncode, 2)
            self.assertIn("source was not supplied", unapproved.stderr)


class ResearchBatchTests(unittest.TestCase):
    def test_batch_reads_each_source_once_and_preserves_query_order(self):
        from unittest.mock import patch

        from agentdock import research

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Lease recovery.\n\nDurable checkpoint.\n", encoding="utf-8")
            with patch.object(research, "read_text", wraps=research.read_text) as read:
                results = research.build_extractive_batch(
                    ["checkpoint", "lease", "absent"], [source],
                )
            self.assertEqual(read.call_count, 1)
            self.assertEqual([item["query"] for item in results],
                             ["checkpoint", "lease", "absent"])
            self.assertEqual([item["evidence"][0]["start_line"] for item in results[:2]], [3, 1])
            self.assertEqual(results[2]["findings"], [])
