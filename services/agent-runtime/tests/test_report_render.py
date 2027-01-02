import json
import subprocess
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from agentdock.research import build_extractive_batch


class ReportRenderTests(unittest.TestCase):
    def test_jsonl_export_uses_literal_blocks_and_rejects_stale_citations(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "notes.md"
            source.write_text("Lease fences old workers.\n````\n", encoding="utf-8")
            batch = build_extractive_batch(["lease", "missing"], [source], context_lines=1)
            report = root / "batch.jsonl"
            report.write_text("".join(json.dumps(entry) + "\n" for entry in batch), encoding="utf-8")
            output = root / "brief.md"
            command = [sys.executable, "-B", "-m", "agentdock.report_render",
                       str(report), str(source), "--format", "jsonl", "--output"]
            written = subprocess.run([*command, str(output)], capture_output=True, text=True)
            self.assertEqual(written.returncode, 0, written.stderr)
            markdown = output.read_text(encoding="utf-8")
            self.assertIn("## Query 1", markdown)
            self.assertIn("`````text\nLease fences old workers.", markdown)
            self.assertIn("No matching evidence.", markdown)
            source.write_text("Changed text.\n", encoding="utf-8")
            stale = root / "stale.md"
            rejected = subprocess.run([*command, str(stale)], capture_output=True, text=True)
            self.assertEqual(rejected.returncode, 2)
            self.assertIn("source text changed", rejected.stderr)
            self.assertFalse(stale.exists())

    def test_renders_empty_single_reports(self):
        from agentdock.report_render import render_report

        with TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "notes.md"
            source.write_text("Leases expire.", encoding="utf-8")
            report = root / "report.json"
            for payload in ([], {"summary": "", "evidence": []}, {"findings": [], "evidence": []}):
                with self.subTest(payload=payload):
                    report.write_text(json.dumps(payload), encoding="utf-8")
                    self.assertIn("No matching evidence.", render_report(report, [source]))
            report.write_text('{"summary":"Unsupported claim","evidence":[]}', encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "summary requires evidence"):
                render_report(report, [source])
