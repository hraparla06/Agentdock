import http.client
import io
import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch

from agentdock.workflow_client import (
    WorkflowAPIError,
    WorkflowClient,
    WorkflowProtocolError,
    WorkflowTimeout,
    WorkflowTransportError,
)

RUN_ID = "8e445385-cd37-4aac-8047-6dfb289002d1"
RUN = {
    "id": RUN_ID,
    "workflow_id": "diamond",
    "workflow_version": 2,
    "state": "QUEUED",
    "inputs": {"name": "Dock"},
    "created_at": "2027-01-02T00:00:00Z",
    "tasks": [{"id": "seed", "state": "QUEUED"}],
}


class Response(io.BytesIO):
    def __init__(self, status, payload, content_type="application/json"):
        super().__init__(payload if isinstance(payload, bytes) else json.dumps(payload).encode())
        self.status = status
        self.content_type = content_type

    def getheader(self, name, default=None):
        if name.lower() == "content-type":
            return self.content_type
        return default


class WorkflowClientTest(unittest.TestCase):
    def setUp(self):
        patcher = patch("agentdock.workflow_client.http.client.HTTPConnection")
        self.connect = patcher.start()
        self.addCleanup(patcher.stop)
        self.connection = self.connect.return_value
        self.client = WorkflowClient("http://127.0.0.1:8890")

    def responds(self, status, payload, content_type="application/json"):
        self.connection.getresponse.return_value = Response(status, payload, content_type)

    def assert_request(self, method, target, body=None, key=None):
        request = self.connection.request.call_args
        self.assertEqual(request.args, (method, target))
        self.assertEqual(request.kwargs["headers"]["Accept"], "application/json")
        self.assertEqual(request.kwargs["headers"].get("Idempotency-Key"), key)
        if body is None:
            self.assertIsNone(request.kwargs["body"])
        else:
            self.assertEqual(json.loads(request.kwargs["body"]), body)
            self.assertEqual(request.kwargs["headers"]["Content-Type"], "application/json")
        self.connection.close.assert_called()

    def test_register_immutable_definition(self):
        registration = {"id": "diamond", "version": 2, "definition_hash": "a" * 64}
        self.responds(201, registration)
        definition = "tasks:\n  - id: seed"
        self.assertEqual(self.client.register_workflow("diamond", definition, version=2), registration)
        self.assert_request("POST", "/v1/workflows", {"id": "diamond", "version": 2, "definition": definition})
        self.connect.assert_called_once_with("127.0.0.1", 8890, timeout=5.0)

    def test_runs_use_caller_key_and_preserve_task_detail(self):
        self.responds(200, RUN)
        self.assertEqual(self.client.submit_run("diamond", version=2, inputs=RUN["inputs"], idempotency_key="key-1"), RUN)
        self.assert_request("POST", "/v1/workflows/diamond/runs", {
            "workflow_version": 2, "inputs": RUN["inputs"],
        }, key="key-1")
        self.responds(200, RUN)
        self.assertEqual(self.client.get_run(RUN_ID), RUN)
        self.assert_request("GET", f"/v1/runs/{RUN_ID}")
        self.responds(202, {"status": "cancel_requested"})
        self.assertEqual(self.client.cancel_run(RUN_ID), {"status": "cancel_requested"})
        self.assert_request("POST", f"/v1/runs/{RUN_ID}/cancel")

    def test_status_error_exposes_gateway_code(self):
        self.responds(409, {"error": {"code": "IDEMPOTENCY_CONFLICT"}})
        with self.assertRaises(WorkflowAPIError) as raised:
            self.client.submit_run("diamond", version=2, inputs={}, idempotency_key="key-1")
        self.assertEqual(raised.exception.status, 409)
        self.assertEqual(raised.exception.code, "IDEMPOTENCY_CONFLICT")
        self.connection.close.assert_called_once()

    def test_redirect_is_never_followed(self):
        self.responds(302, b"", "text/html")
        with self.assertRaises(WorkflowAPIError) as raised:
            self.client.get_run(RUN_ID)
        self.assertEqual(raised.exception.status, 302)
        self.assertIsNone(raised.exception.code)
        self.connect.assert_called_once()

    def test_oversized_or_invalid_success_is_rejected(self):
        for payload, content_type in (
            (b"x" * (2**20 + 1), "application/json"),
            (b"invalid json", "application/json"),
            (b"[]", "application/json"),
            (b'{"id":"unrelated"}', "application/json"),
            (RUN, "text/html"),
        ):
            with self.subTest(content_type=content_type), self.assertRaises(WorkflowProtocolError):
                self.responds(200, payload, content_type)
                self.client.get_run(RUN_ID)

    def test_transport_failure_wraps_exception_and_closes(self):
        self.connection.getresponse.side_effect = http.client.RemoteDisconnected()
        with self.assertRaises(WorkflowTransportError) as raised:
            self.client.get_run(RUN_ID)
        self.assertIsInstance(raised.exception.__cause__, http.client.RemoteDisconnected)
        self.connection.close.assert_called_once()
        self.connection.request.assert_called_once()

    def test_rejects_unsafe_url_or_invalid_input_before_connecting(self):
        for url in ("http://example.com:8080", "http://127.0.0.1@evil.invalid", "http://localhost/path",
                    "http://localhost?query=1", "http://localhost/#fragment", "http://localhost:0"):
            with self.subTest(url=url), self.assertRaises(ValueError):
                WorkflowClient(url)
        for submit in (
            lambda: self.client.get_run("../runs"),
            lambda: self.client.register_workflow("diamond", {"x": "y" * 32768}),
            lambda: self.client.submit_run("diamond", version=True, inputs={}, idempotency_key="key"),
            lambda: self.client.submit_run("diamond", version=2, inputs={}, idempotency_key="bad key"),
        ):
            with self.assertRaises(ValueError):
                submit()
        self.connect.assert_not_called()

    def test_polling_returns_any_terminal_state(self):
        for state in ("SUCCEEDED", "FAILED", "CANCELED"):
            with self.subTest(state=state), patch("agentdock.workflow_client.time.sleep") as sleep:
                terminal_run = {**RUN, "state": state}
                self.connection.getresponse.side_effect = [
                    Response(200, RUN), Response(200, terminal_run),
                ]
                self.assertEqual(self.client.wait_for_run(RUN_ID, timeout=10, poll_interval=0.1), terminal_run)
                sleep.assert_called_once_with(0.1)

    def test_polling_deadline_is_distinct_from_terminal_states(self):
        self.responds(200, RUN)
        with patch("agentdock.workflow_client.time.monotonic", side_effect=[0, 0, 1]):
            with self.assertRaises(WorkflowTimeout) as raised:
                self.client.wait_for_run(RUN_ID, timeout=1)
        self.assertEqual(raised.exception.run_id, RUN_ID)
        self.connect.assert_called_once_with("127.0.0.1", 8890, timeout=1)


class WorkflowClientHTTPTest(unittest.TestCase):
    def test_submit_and_inspect_through_real_http(self):
        requests = []

        class GatewayFixture(BaseHTTPRequestHandler):
            def do_POST(self):
                size = int(self.headers["Content-Length"])
                requests.append((self.path, self.headers["Idempotency-Key"], json.loads(self.rfile.read(size))))
                self.respond(RUN)

            def do_GET(self):
                requests.append(self.path)
                self.respond({**RUN, "state": "SUCCEEDED"})

            def respond(self, payload):
                encoded = json.dumps(payload).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(encoded)))
                self.end_headers()
                self.wfile.write(encoded)

            def log_message(self, format, *args):
                pass

        try:
            server = ThreadingHTTPServer(("127.0.0.1", 0), GatewayFixture)
        except PermissionError:
            self.skipTest("environment does not permit listening on loopback")
        with server:
            thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01})
            thread.start()
            try:
                client = WorkflowClient(f"http://127.0.0.1:{server.server_port}")
                run = client.submit_run("diamond", version=2, inputs=RUN["inputs"], idempotency_key="key")
                self.assertEqual(client.wait_for_run(run["id"])["state"], "SUCCEEDED")
            finally:
                server.shutdown()
                thread.join()
        self.assertEqual(requests, [
            ("/v1/workflows/diamond/runs", "key", {"workflow_version": 2, "inputs": RUN["inputs"]}),
            f"/v1/runs/{RUN_ID}",
        ])


if __name__ == "__main__":
    unittest.main()
