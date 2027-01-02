import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from agentdock.execution_summary import summarize_capture

RUN = "b76425d7-ce13-406e-906b-a852557db718"
FAILED_TASK = "6cdbeaf0-c429-463e-a681-c5c73c5987c2"
RECOVERED_TASK = "fa0fa59f-e909-44a3-803d-dc9c179485c3"


def event(sequence, event_type, *, tenant="local", payload=None):
    return {
        "schema_version": 1,
        "event_id": f"00000000-0000-0000-0000-{sequence:012x}",
        "tenant_id": tenant,
        "run_id": RUN,
        "sequence": sequence,
        "event_type": event_type,
        "occurred_at": f"2027-01-02T12:00:{sequence:02d}Z",
        "payload": payload or {},
    }


class ExecutionSummaryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.capture = Path(temporary.name) / "capture.jsonl"

    def write(self, *events):
        self.capture.write_text("".join(json.dumps(item) + "\n" for item in events), encoding="utf-8")

    def test_reports_authoritative_task_state_attempts_and_capture_gaps(self):
        leased = event(2, "task.leased", payload={"task_id": RECOVERED_TASK, "state": "LEASED", "attempt": 2})
        self.write(
            event(9, "task.transitioned", payload={"task_id": FAILED_TASK, "from": "BLOCKED", "to": "FAILED"}),
            event(7, "task.complete", payload={"task_id": RECOVERED_TASK, "state": "SUCCEEDED", "attempt": 4}),
            leased,
            leased,
            event(3, "task.lease_expired", payload={"task_id": RECOVERED_TASK, "state": "QUEUED", "attempt": 2}),
            event(4, "task.retry", payload={"task_id": RECOVERED_TASK, "state": "RETRY_WAIT", "attempt": 3}),
        )
        summary = summarize_capture(self.capture)
        self.assertEqual(summary["event_count"], 5)
        self.assertEqual(summary["duplicate_deliveries"], 1)
        run, = summary["runs"]
        self.assertEqual(run["elapsed_capture_seconds"], 7)
        self.assertEqual(run["missing_sequences"], [{"start": 5, "end": 6}, {"start": 8, "end": 8}])
        self.assertEqual(run["event_counts"]["task.lease_expired"], 1)
        self.assertEqual(run["event_counts"]["task.retry"], 1)
        self.assertEqual(run["failed_task_ids"], [FAILED_TASK])
        self.assertEqual(run["task_state_counts"], {"FAILED": 1, "SUCCEEDED": 1})
        self.assertEqual(run["tasks"], [
            {"task_id": FAILED_TASK, "last_observed_state": "FAILED", "state_sequence": 9, "observed_attempts": []},
            {"task_id": RECOVERED_TASK, "last_observed_state": "SUCCEEDED", "state_sequence": 7,
             "observed_attempts": [2, 3, 4]},
        ])

    def test_cli_preserves_unknown_event_counts_and_filters_runs(self):
        self.write(
            event(4, "future.type", payload={"task_id": FAILED_TASK, "state": "FAILED", "attempt": 1}),
            event(5, "task.start", tenant="other", payload={"task_id": RECOVERED_TASK, "state": "RUNNING"}),
        )
        result = subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.execution_summary", str(self.capture),
             "--tenant", "local", "--run-id", RUN],
            capture_output=True, text=True, timeout=5,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        summary = json.loads(result.stdout)
        run, = summary["runs"]
        self.assertEqual(run["event_counts"], {"future.type": 1})
        self.assertEqual(run["tasks"], [])
        self.assertEqual(run["elapsed_capture_seconds"], 0)
        self.assertEqual(run["failed_task_ids"], [])

    def test_does_not_report_partial_output_for_invalid_capture(self):
        self.write(event(1, "task.start"), {"schema_version": 1})
        result = subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.execution_summary", str(self.capture)],
            capture_output=True, text=True, timeout=5,
        )
        self.assertEqual(result.returncode, 2)
        self.assertEqual(result.stdout, "")
        self.assertIn("line 2:", result.stderr)
