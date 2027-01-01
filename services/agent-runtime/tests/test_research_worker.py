import json
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace

from agentdock.corpus import build_index
from agentdock.research_worker import STEP, run_once


class Coordinator:
    def __init__(self, **input_options):
        self.definition = {"type": "research", "input": {"query": "recovery", **input_options}}
        self.checkpoint = None
        self.lease_available = True
        self.fail_after_save = False
        self.calls = []

    async def claim(self):
        self.calls.append("claim")
        if self.lease_available:
            return SimpleNamespace(handle="claimed", definition=self.definition)

    async def start(self, handle):
        self.calls.append(("start", handle))
        return SimpleNamespace(handle="running", expires_at=datetime.now(timezone.utc) + timedelta(seconds=60))

    async def read(self, handle):
        self.calls.append(("read", handle))
        return self.checkpoint

    async def save(self, handle, step, result):
        self.calls.append(("save", handle))
        self.checkpoint = step, result
        if self.fail_after_save:
            raise ConnectionError("disconnected after saving")

    async def complete(self, handle):
        self.calls.append(("complete", handle))


class ResearchWorkerTests(unittest.IsolatedAsyncioTestCase):
    async def test_saves_cited_excerpts_and_resumes_without_rereading_sources(self):
        coordinator = Coordinator(context_lines=1)
        coordinator.fail_after_save = True
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("Workflow notes\nRecovery reuses a checkpoint.\n", encoding="utf-8")
            with self.assertRaises(ConnectionError):
                await run_once(coordinator, [source])
            self.assertNotIn(("complete", "running"), coordinator.calls)

            step, checkpoint = coordinator.checkpoint
            self.assertEqual(step, STEP)
            excerpt = "Workflow notes\nRecovery reuses a checkpoint."
            self.assertEqual(checkpoint, {
                "input": {"query": "recovery", "context_lines": 1},
                "output": {
                    "findings": [{"text": excerpt, "citation": 1}],
                    "evidence": [{"source": str(source.resolve()), "start_line": 1,
                                  "end_line": 2, "text": excerpt}],
                },
                "skipped": False,
            })
            source.unlink()
            coordinator.fail_after_save = False
            self.assertTrue(await run_once(coordinator, [source]))
            self.assertEqual(coordinator.calls.count(("save", "running")), 1)
            self.assertEqual(coordinator.calls[-1], ("complete", "running"))

    async def test_rejects_job_selected_sources_and_invalid_input_before_start(self):
        for options in ({"sources": ["/tmp/job-source"]}, {"limit": True}, {"query": "..."},
                        {"query": "recovery\x00"}):
            with self.subTest(options=options):
                coordinator = Coordinator(**options)
                with self.assertRaises(ValueError):
                    await run_once(coordinator, [Path("/missing/source")])
                self.assertEqual(coordinator.calls, ["claim"])

    async def test_reads_index_after_source_removal_and_replays_checkpoint_after_index_removal(self):
        coordinator = Coordinator(limit=1, context_lines=1)
        coordinator.fail_after_save = True
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            index = Path(directory) / "corpus.sqlite3"
            excerpt = "Workflow notes\nrecovery recovery\nrecovery again"
            source.write_text(excerpt + "\n", encoding="utf-8")
            build_index(index, [source])
            source_path = str(source.resolve())
            source.unlink()

            with self.assertRaises(ConnectionError):
                await run_once(coordinator, [], index=index)
            self.assertEqual(coordinator.checkpoint, (STEP, {
                "input": {"query": "recovery", "limit": 1, "context_lines": 1},
                "output": {
                    "findings": [{"text": excerpt, "citation": 1}],
                    "evidence": [{"source": source_path, "start_line": 1,
                                  "end_line": 3, "text": excerpt}],
                },
                "skipped": False,
            }))
            index.unlink()
            coordinator.fail_after_save = False
            self.assertTrue(await run_once(coordinator, [], index=index))
            self.assertEqual(coordinator.calls.count(("save", "running")), 1)
            self.assertEqual(coordinator.calls[-1], ("complete", "running"))

    async def test_rejects_job_selected_index_and_invalid_context_before_start(self):
        for options in ({"index": "/tmp/job-index"}, {"sources": ["/tmp/job-source"]},
                        {"context_lines": 4}):
            with self.subTest(options=options):
                coordinator = Coordinator(**options)
                with self.assertRaises(ValueError):
                    await run_once(coordinator, [], index=Path("/missing/index"))
                self.assertEqual(coordinator.calls, ["claim"])

    async def test_requires_exactly_one_operator_source_mode(self):
        coordinator = Coordinator()
        with self.assertRaises(ValueError):
            await run_once(coordinator, [])
        with self.assertRaises(ValueError):
            await run_once(coordinator, [Path("/missing/source")], index=Path("/missing/index"))
        self.assertEqual(coordinator.calls, [])

    async def test_no_claim_does_not_read_sources(self):
        coordinator = Coordinator()
        coordinator.lease_available = False
        self.assertFalse(await run_once(coordinator, [Path("/missing/source")]))
        self.assertEqual(coordinator.calls, ["claim"])

    async def test_declines_unexpected_checkpoint(self):
        coordinator = Coordinator()
        coordinator.checkpoint = "fixture.evaluate.v1", {}
        with self.assertRaises(ValueError):
            await run_once(coordinator, [Path("/missing/source")])
        self.assertNotIn(("complete", "running"), coordinator.calls)

    async def test_declines_malformed_saved_briefs(self):
        passage = {"source": "/notes.txt", "start_line": 1, "end_line": 1, "text": "recovery"}
        for output in (
            {},
            {"evidence": [None], "findings": []},
            {"evidence": [passage], "findings": []},
            {"evidence": [passage], "findings": [{"citation": True, "text": "recovery"}]},
            {"evidence": [dict(passage, end_line=0)], "findings": [{"citation": 1, "text": "recovery"}]},
        ):
            with self.subTest(output=output):
                coordinator = Coordinator()
                coordinator.checkpoint = STEP, {
                    "input": {"query": "recovery"}, "output": output, "skipped": False,
                }
                with self.assertRaises(ValueError):
                    await run_once(coordinator, [Path("/missing/source")])
                self.assertNotIn(("complete", "running"), coordinator.calls)

    async def test_rejects_nul_in_excerpts_before_saving(self):
        coordinator = Coordinator()
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            source.write_text("recovery\x00\n", encoding="utf-8")
            with self.assertRaises(ValueError):
                await run_once(coordinator, [source])
        self.assertNotIn(("save", "running"), coordinator.calls)
        self.assertNotIn(("complete", "running"), coordinator.calls)

    async def test_fits_checkpoint_budget_with_multibyte_passages(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "notes.txt"
            index = Path(directory) / "corpus.sqlite3"
            line = "recovery " + "🌲" * 780
            source.write_text("\n".join([line] * 20), encoding="utf-8")
            build_index(index, [source])
            for sources, configured_index in (([source], None), ([], index)):
                with self.subTest(index=configured_index):
                    coordinator = Coordinator(limit=20)
                    self.assertTrue(await run_once(coordinator, sources, index=configured_index))
                    saved = coordinator.checkpoint[1]
                    self.assertLessEqual(len(json.dumps(saved).encode()), 64 * 1024)
                    findings = saved["output"]["findings"]
                    evidence = saved["output"]["evidence"]
                    self.assertGreater(len(findings), 0)
                    self.assertEqual(len(findings), len(evidence))
                    for number, entry in enumerate(evidence, 1):
                        self.assertEqual(entry["start_line"], number)
                        self.assertEqual(findings[number - 1], {"text": line, "citation": number})
