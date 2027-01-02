import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

RUN = "9b8d4460-94df-4e74-a724-fb507e3dca14"
OTHER_RUN = "e4ef2c05-13da-4b90-b7b3-a7bcddd7382b"


def event(sequence, /, *, tenant="local", run=RUN, event_id=None, **overrides):
    return {
        "schema_version": 1,
        "event_id": event_id or f"00000000-0000-0000-0000-{sequence:012x}",
        "tenant_id": tenant,
        "run_id": run,
        "sequence": sequence,
        "event_type": "TASK_UPDATED",
        "occurred_at": "2027-01-02T12:35:00.123456789Z",
        "payload": {"task": "seed"},
        **overrides,
    }


class ExecutionTimelineTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.capture = Path(temporary.name) / "capture.jsonl"

    def inspect(self, records, *args):
        with self.capture.open("wb") as stream:
            for record in records:
                stream.write(record if isinstance(record, bytes) else json.dumps(record).encode())
                stream.write(b"\n")
        return subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.execution_timeline", str(self.capture), *args],
            capture_output=True, text=True, timeout=5,
        )

    def test_orders_one_run_and_reports_duplicate_deliveries_and_sequence_gaps(self):
        first, later = event(1), event(4)
        result = self.inspect([later, first, first, event(3, tenant="other")], "--tenant", "local", "--run-id", RUN)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {
            "event_count": 2,
            "duplicate_deliveries": 1,
            "timelines": [{
                "tenant_id": "local", "run_id": RUN, "missing_sequences": [{"start": 2, "end": 3}],
                "events": [first, later],
            }],
        })

    def test_groups_events_by_tenant_and_run_without_inventing_capture_prefixes(self):
        result = self.inspect([event(3), event(4, run=OTHER_RUN), event(5, tenant="another")])
        self.assertEqual(result.returncode, 0, result.stderr)
        timelines = json.loads(result.stdout)["timelines"]
        self.assertEqual([(item["tenant_id"], item["run_id"]) for item in timelines], [
            ("another", RUN), ("local", RUN), ("local", OTHER_RUN),
        ])
        self.assertTrue(all(item["missing_sequences"] == [] for item in timelines))

    def test_rejects_invalid_envelopes_with_line_and_no_partial_report(self):
        duplicate_key = json.dumps(event(2)).replace(
            '"task": "seed"', '"task": "seed", "task": "join"',
        ).encode()
        for invalid in (
            event(2, schema_version=True), event(2, sequence=False), event(2, run="invalid"),
            event(2, occurred_at="2027-01-02T00:00:00"), event(2, payload=[]), event(2, unknown=0),
            duplicate_key, b"\xff", b"x" * (256 * 1024 + 1),
        ):
            with self.subTest(case=type(invalid)):
                result = self.inspect([event(1), invalid])
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn("line 2", result.stderr)
                self.assertEqual(result.stdout, "")

    def test_rejects_conflicting_delivery_id_or_run_sequence(self):
        first = event(1)
        for conflicting in (
            event(2, event_id=first["event_id"]),
            event(1, event_id="7dbcd5ce-7c9d-42ee-8c69-4c20bccddbdb"),
        ):
            with self.subTest(conflicting=conflicting):
                result = self.inspect([first, conflicting])
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn("line 2", result.stderr)
                self.assertIn("conflict", result.stderr)
