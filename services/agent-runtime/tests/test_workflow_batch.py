import json
import tempfile
import threading
import unittest
from contextlib import redirect_stderr, redirect_stdout
from http.server import BaseHTTPRequestHandler, HTTPServer
from io import StringIO
from pathlib import Path
from unittest.mock import Mock, patch

from agentdock.workflow_batch import load_manifest, main
from agentdock.workflow_client import WorkflowAPIError, WorkflowTransportError


def run(key, workflow="smoke", version=1):
    return {
        "workflow_id": workflow,
        "workflow_version": version,
        "idempotency_key": key,
        "inputs": {"key": key},
    }


class WorkflowBatchTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = Path(directory.name) / "manifest.json"

    def write_runs(self, runs, version=1):
        self.path.write_text(json.dumps({"schema_version": version, "runs": runs}), encoding="utf-8")

    def cli(self, *options):
        output, diagnostics = StringIO(), StringIO()
        with (
            patch("agentdock.workflow_batch.WorkflowClient") as client,
            redirect_stdout(output),
            redirect_stderr(diagnostics),
        ):
            result = main([str(self.path), *options])
        return result, output.getvalue(), diagnostics.getvalue(), client

    def test_invalid_last_request_fails_preflight_without_opening_client(self):
        self.write_runs([run("valid"), {**run("invalid"), "inputs": {"payload": "x" * 32768}}])
        result, output, diagnostics, client = self.cli()
        self.assertEqual(result, 2)
        self.assertEqual(output, "")
        self.assertIn("run 2", diagnostics)
        self.assertIn("32768 bytes", diagnostics)
        client.assert_not_called()

    def test_manifest_rejects_key_reuse_in_same_workflow_even_across_versions(self):
        self.write_runs([run("reuse"), run("reuse", version=2)])
        with self.assertRaisesRegex(ValueError, "run 2.*duplicates run 1"):
            load_manifest(self.path)
        self.write_runs([run("reuse"), run("reuse", workflow="another")])
        self.assertEqual(len(load_manifest(self.path)), 2)

    def test_manifest_rejects_duplicate_fields_nonfinite_and_wrong_version(self):
        for document, reason in [
            ('{"schema_version":1,"schema_version":1,"runs":[]}', "duplicate JSON field"),
            ('{"schema_version":1,"runs":[NaN]}', "non-finite"),
            ('{"schema_version":true,"runs":[]}', "schema_version"),
        ]:
            with self.subTest(document=document):
                self.path.write_text(document, encoding="utf-8")
                with self.assertRaisesRegex(ValueError, reason):
                    load_manifest(self.path)

    def test_validate_only_reports_count_without_contacting_gateway(self):
        self.write_runs([run("first"), run("second")])
        result, output, diagnostics, client = self.cli("--validate-only")
        self.assertEqual((result, diagnostics), (0, ""))
        self.assertEqual(json.loads(output), {"run_count": 2})
        client.assert_not_called()

    def test_mixed_results_keep_order_and_identify_outcomes(self):
        self.write_runs([run("first"), run("missing"), run("uncertain"), run("last")])
        client = Mock()
        client.submit_run.side_effect = [
            {"id": "run-1", "state": "QUEUED", "inputs": {"internal": "value"}},
            WorkflowAPIError(404, "WORKFLOW_NOT_FOUND"),
            WorkflowTransportError("connection lost"),
            {"id": "run-4", "state": "RUNNING"},
        ]
        output, diagnostics = StringIO(), StringIO()
        with (
            patch("agentdock.workflow_batch.WorkflowClient", return_value=client),
            redirect_stdout(output),
            redirect_stderr(diagnostics),
        ):
            self.assertEqual(main([str(self.path)]), 1)
        self.assertEqual(diagnostics.getvalue(), "")
        report = json.loads(output.getvalue())
        self.assertEqual(report["submitted"], 2)
        self.assertEqual(report["failed"], 2)
        self.assertEqual([row["idempotency_key"] for row in report["results"]],
                         ["first", "missing", "uncertain", "last"])
        self.assertEqual(report["results"][0]["run_id"], "run-1")
        self.assertNotIn("inputs", report["results"][0])
        self.assertEqual(report["results"][1]["http_status"], 404)
        self.assertEqual(report["results"][1]["error_code"], "WORKFLOW_NOT_FOUND")
        self.assertEqual(report["results"][2]["error"], "connection lost")
        self.assertEqual(report["results"][3]["state"], "RUNNING")
        self.assertEqual(client.submit_run.call_args_list[0].kwargs, {
            "version": 1, "inputs": {"key": "first"}, "idempotency_key": "first",
        })


    def test_repeat_manifest_preserves_gateway_idempotency_scope(self):
        self.write_runs([run("same"), run("same", workflow="different")])
        requests = []
        stored = {}

        class GatewayFixture(BaseHTTPRequestHandler):
            def do_POST(self):
                body = self.rfile.read(int(self.headers["Content-Length"]))
                data = json.loads(body)
                key = self.headers["Idempotency-Key"]
                requests.append((self.path, key, data))
                scope = self.path, key
                if scope not in stored:
                    stored[scope] = {
                        "id": f"00000000-0000-0000-0000-{len(stored) + 1:012d}",
                        "workflow_id": self.path.split("/")[3],
                        "workflow_version": data["workflow_version"],
                        "inputs": data["inputs"],
                        "state": "QUEUED",
                        "created_at": "2027-01-02T00:00:00Z",
                    }
                response = json.dumps(stored[scope]).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(response)))
                self.end_headers()
                self.wfile.write(response)

            def log_message(self, *args):
                pass

        try:
            server = HTTPServer(("127.0.0.1", 0), GatewayFixture)
        except PermissionError as error:
            self.skipTest(f"loopback unavailable: {error}")
        self.addCleanup(server.server_close)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01})
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        args = [str(self.path), "--url", f"http://127.0.0.1:{server.server_port}"]
        reports = []
        for _ in range(2):
            output = StringIO()
            with redirect_stdout(output):
                self.assertEqual(main(args), 0)
            reports.append(json.loads(output.getvalue()))
        self.assertEqual(reports[0], reports[1])
        self.assertEqual(reports[0]["submitted"], 2)
        self.assertEqual(requests[:2], requests[2:])
        self.assertEqual(len(stored), 2)
