import json
import subprocess
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


RUN_ID = "b76425d7-ce13-406e-906b-a852557db718"
PENDING_ID = "68f7d775-e90a-4b8e-a548-4cef80222ef7"


class WorkflowCLITests(unittest.TestCase):
    def run_cli(self, *args):
        return subprocess.run(
            [sys.executable, "-B", "-m", "agentdock.workflow_cli", *args],
            capture_output=True, text=True, timeout=5, check=False,
        )

    def write_json(self, name, obj):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        path = Path(directory.name) / name
        path.write_text(json.dumps(obj), encoding="utf-8")
        return str(path)

    def test_lifecycle_commands_use_gateway_routes_and_emit_json(self):
        definition = {"tasks": [{"id": "seed", "type": "fixture"}]}
        run = {
            "id": RUN_ID, "workflow_id": "collect", "workflow_version": 2,
            "inputs": {"region": "local"}, "created_at": "2027-01-02T00:00:00Z",
            "state": "QUEUED",
        }
        registration = {"id": "collect", "version": 2, "definition_hash": "a" * 64}
        requests = []
        run_path = f"/v1/runs/{RUN_ID}"

        class GatewayFixture(BaseHTTPRequestHandler):
            def do_POST(self):
                body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
                requests.append((
                    self.command, self.path, json.loads(body) if body else None,
                    self.headers.get("Idempotency-Key"),
                ))
                if self.path == "/v1/workflows":
                    self.reply(201, registration)
                elif self.path == "/v1/workflows/collect/runs":
                    self.reply(200, run)
                else:
                    self.reply(202, {"status": "cancel_requested"})

            def do_GET(self):
                if self.path == f"/v1/runs/{PENDING_ID}":
                    self.reply(200, {**run, "id": PENDING_ID, "state": "RUNNING"})
                    return
                requests.append((self.command, self.path, None, None))
                state = "RUNNING" if len(requests) < 5 else "SUCCEEDED"
                self.reply(200, {**run, "state": state})

            def reply(self, status, obj):
                body = json.dumps(obj).encode("utf-8")
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args):
                pass

        try:
            server = ThreadingHTTPServer(("127.0.0.1", 0), GatewayFixture)
        except PermissionError as error:
            self.skipTest(f"loopback unavailable: {error}")
        self.addCleanup(server.server_close)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01})
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        fixture = {"id": "collect", "version": 2, "definition": definition}
        fixture_path = self.write_json("fixture.json", fixture)
        inputs_path = self.write_json("inputs.json", {"region": "local"})
        options = ["--url", f"http://127.0.0.1:{server.server_port}", "--request-timeout", "2"]
        commands = [
            (["register", fixture_path], registration),
            (["submit", "collect", "--version", "2", "--idempotency-key", "unchanged-key",
              "--inputs", inputs_path], run),
            (["inspect", RUN_ID], {**run, "state": "RUNNING"}),
            (["wait", RUN_ID, "--timeout", "1", "--poll-interval", "0.01"],
             {**run, "state": "SUCCEEDED"}),
            (["cancel", RUN_ID], {"status": "cancel_requested"}),
        ]
        for command, expected in commands:
            with self.subTest(command=command[0]):
                result = self.run_cli(*options, *command)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(json.loads(result.stdout), expected)
                self.assertEqual(result.stderr, "")
        self.assertEqual(requests, [
            ("POST", "/v1/workflows", fixture, None),
            ("POST", "/v1/workflows/collect/runs",
             {"workflow_version": 2, "inputs": {"region": "local"}}, "unchanged-key"),
            ("GET", run_path, None, None),
            ("GET", run_path, None, None),
            ("GET", run_path, None, None),
            ("POST", f"{run_path}/cancel", None, None),
        ])

        timeout = self.run_cli(*options, "wait", PENDING_ID, "--timeout", "0.1")
        self.assertEqual(timeout.returncode, 1, timeout.stderr)
        self.assertEqual(timeout.stdout, "")
        self.assertIn("wait deadline", timeout.stderr)
        self.assertNotIn("Traceback", timeout.stderr)

    def test_invalid_inputs_are_reported_as_usage_errors_before_request(self):
        inputs_path = self.write_json("inputs.json", ["not", "an", "object"])
        result = self.run_cli("submit", "collect", "--version", "1", "--idempotency-key", "key",
                              "--inputs", inputs_path)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertEqual(result.stdout, "")
        self.assertIn("JSON object", result.stderr)
        self.assertNotIn("Traceback", result.stderr)

    def test_oversized_fixture_is_rejected_before_decoding(self):
        path = self.write_json("fixture.json", {"definition": "a" * 32768})
        result = self.run_cli("register", path)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertEqual(result.stdout, "")
        self.assertIn("32768 bytes", result.stderr)

    def test_missing_idempotency_key_is_a_usage_error(self):
        result = self.run_cli("submit", "collect", "--version", "1")
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertEqual(result.stdout, "")
        self.assertIn("--idempotency-key", result.stderr)
