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

    def test_verifies_batch_export_with_empty_findings_and_detects_later_stale_evidence(self):
        import json
        import subprocess
        import sys

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Lease recovery.\nDurable checkpoint.\n", encoding="utf-8")
            queries = Path(directory) / "queries.json"
            queries.write_text(json.dumps(["lease", "absent", "checkpoint"]), encoding="utf-8")
            report = Path(directory) / "batch.json"
            command = [sys.executable, "-B", "-m", "agentdock.research"]
            created = subprocess.run(
                [*command, "--batch", str(queries), str(source), "--output", str(report)],
                capture_output=True, text=True,
            )
            self.assertEqual(created.returncode, 0, created.stderr)
            verify = [*command, "--verify-report", str(report), str(source)]
            valid = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(valid.returncode, 0, valid.stderr)
            self.assertEqual(json.loads(valid.stdout), {"verified": 2})

            source.write_text("Lease recovery.\nChanged checkpoint.\n", encoding="utf-8")
            stale = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(stale.returncode, 2, stale.stderr)
            self.assertIn("source text changed", stale.stderr)

    def test_verification_reuses_source_reads_across_batch_and_validates_findings(self):
        import json
        from unittest.mock import patch

        from agentdock import research

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Lease recovery.\n", encoding="utf-8")
            report = Path(directory) / "batch.json"
            entries = research.build_extractive_batch(["lease", "recovery", "absent"], [source])
            report.write_text(json.dumps(entries), encoding="utf-8")
            with patch.object(research, "read_text", wraps=research.read_text) as read:
                self.assertEqual(research.verify_report(report, [source]), {"verified": 2})
            self.assertEqual([call.args[0] for call in read.call_args_list], [report, source.resolve()])

            report.write_text(json.dumps(entries[-1:]), encoding="utf-8")
            self.assertEqual(research.verify_report(report, [source]), {"verified": 0})

            report.write_text(json.dumps(entries[0]["evidence"]), encoding="utf-8")
            self.assertEqual(research.verify_report(report, [source]), {"verified": 1})

            entries[-1]["findings"] = entries[0]["findings"]
            report.write_text(json.dumps(entries), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "findings do not match"):
                research.verify_report(report, [source])

    def test_verification_rejects_oversized_or_malformed_batch_entries(self):
        import json

        from agentdock import research

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Lease recovery.\n", encoding="utf-8")
            report = Path(directory) / "batch.json"
            entry, = research.build_extractive_batch(["lease"], [source])
            cases = (
                ([entry] * (research.MAX_BATCH_QUERIES + 1), "batch report must contain"),
                ([{**entry, "evidence": entry["evidence"] * (research.MAX_EVIDENCE + 1)}],
                 "report must contain"),
                ([{**entry, "query": " "}], "invalid batch report entry"),
                ([entry, entry["evidence"][0]], "invalid batch report entry"),
            )
            for payload, message in cases:
                with self.subTest(message=message):
                    report.write_text(json.dumps(payload), encoding="utf-8")
                    with self.assertRaisesRegex(ValueError, message):
                        research.verify_report(report, [source])


class ResearchBatchTests(unittest.TestCase):
    def test_jsonl_cli_round_trip_matches_default_json(self):
        import json
        import subprocess
        import sys

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Café lease.\nDurable checkpoint.\n", encoding="utf-8")
            queries = Path(directory) / "queries.json"
            queries.write_text(json.dumps(["café", "absent"]), encoding="utf-8")
            report = Path(directory) / "batch.jsonl"
            command = [sys.executable, "-B", "-m", "agentdock.research"]
            batch = [*command, "--batch", str(queries), str(source), "--context-lines", "1"]
            default = subprocess.run(batch, capture_output=True, text=True)
            self.assertEqual(default.returncode, 0, default.stderr)
            exported = subprocess.run(
                [*batch, "--format", "jsonl", "--output", str(report)],
                capture_output=True, text=True,
            )
            self.assertEqual(exported.returncode, 0, exported.stderr)
            raw = report.read_text(encoding="utf-8")
            self.assertTrue(raw.endswith("\n"))
            self.assertIn("Café lease.\\nDurable checkpoint.", raw)
            self.assertEqual([json.loads(line) for line in raw.splitlines()], json.loads(default.stdout))
            verify = [*command, "--verify-report", str(report), str(source), "--format", "jsonl"]
            verified = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(verified.returncode, 0, verified.stderr)
            self.assertEqual(json.loads(verified.stdout), {"verified": 1})
            source.write_text("Edited lease.\nDurable checkpoint.\n", encoding="utf-8")
            stale = subprocess.run(verify, capture_output=True, text=True)
            self.assertEqual(stale.returncode, 2)
            self.assertIn("source text changed", stale.stderr)
            unsupported = subprocess.run(
                [*command, "lease", str(source), "--format", "jsonl"], capture_output=True, text=True,
            )
            self.assertEqual(unsupported.returncode, 2)
            self.assertIn("requires --batch or --verify-report", unsupported.stderr)

    def test_jsonl_verifier_rejects_malformed_or_oversized_reports(self):
        import json

        from agentdock import research

        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Lease recovery.\n", encoding="utf-8")
            report = Path(directory) / "batch.jsonl"
            entry, = research.build_extractive_batch(["lease"], [source])
            record = json.dumps(entry) + "\n"
            cases = (
                ("", "batch report must contain"),
                (record + "\n", "invalid JSONL record on line 2"),
                (record + "{\n", "invalid JSONL record on line 2"),
                (record + "[" * 2000 + "\n", "invalid JSONL record on line 2"),
                (record + json.dumps(entry["evidence"][0]), "invalid batch report entry"),
                (record * (research.MAX_BATCH_QUERIES + 1), "batch report must contain"),
                (" " * (research.MAX_REPORT_BYTES + 1), "report exceeds 16 MiB"),
            )
            for payload, message in cases:
                with self.subTest(message=message):
                    report.write_text(payload, encoding="utf-8")
                    with self.assertRaisesRegex(ValueError, message):
                        research.verify_report(report, [source], report_format="jsonl")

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

    def test_batch_rejects_unpaired_unicode_surrogates(self):
        from agentdock.research import build_extractive_batch

        with self.assertRaisesRegex(ValueError, "searchable queries"):
            build_extractive_batch(["lease\udc80"], [])
