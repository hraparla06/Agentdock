import io
import unittest
from contextlib import redirect_stderr
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock, patch

from agentdock import research_runner
from agentdock.worker_rpc import SERVICE


class ResearchRunnerTests(unittest.IsolatedAsyncioTestCase):
    async def test_waits_for_loopback_then_registers_and_claims_with_bearer_token(self):
        calls = []
        response_type = SimpleNamespace(FromString=Mock())
        messages = SimpleNamespace(
            RegisterWorkerRequest=SimpleNamespace,
            ClaimTaskRequest=SimpleNamespace,
            RegisterWorkerResponse=response_type,
            ClaimTaskResponse=response_type,
            StartTaskResponse=response_type,
            CheckpointResponse=response_type,
            CompleteTaskResponse=response_type,
            ToolOperationResponse=response_type,
        )

        async def ready():
            calls.append("ready")

        def make_unary_call(method, **kwargs):
            async def call(request, *, timeout, metadata):
                calls.append((method, vars(request), timeout, metadata))
                return SimpleNamespace(HasField=lambda field: False)

            return call

        class Channel:
            channel_ready = staticmethod(ready)
            unary_unary = staticmethod(make_unary_call)

            async def __aenter__(self):
                return self

            async def __aexit__(self, *args):
                calls.append("closed")

        open_channel = Mock(return_value=Channel())
        grpc = SimpleNamespace(aio=SimpleNamespace(insecure_channel=open_channel))
        worker_v1 = SimpleNamespace(coordinator_pb2=messages)
        with patch.dict("sys.modules", {
            "grpc": grpc,
            "worker": SimpleNamespace(v1=worker_v1),
            "worker.v1": worker_v1,
            "worker.v1.coordinator_pb2": messages,
        }):
            self.assertFalse(await research_runner.run("tester", "test-credential", [Path("notes")], 9099))

        open_channel.assert_called_once_with("127.0.0.1:9099")
        auth = (("authorization", "Bearer test-credential"),)
        self.assertEqual(calls, [
            "ready",
            (SERVICE + "RegisterWorker", {
                "worker_id": "tester", "capacity": 1, "capabilities": ["local-research"],
            }, 3, auth),
            (SERVICE + "ClaimTask", {
                "worker_id": "tester", "lease_duration_ms": 60000, "required_capability": "local-research",
            }, 3, auth),
            "closed",
        ])

    async def test_reports_missing_startup_dependencies(self):
        for modules, expected in (
            ({"grpc": None}, "install grpcio"),
            ({"grpc": SimpleNamespace(), "worker": None}, "generate worker/v1/coordinator_pb2.py"),
        ):
            with self.subTest(expected=expected), patch.dict("sys.modules", modules):
                with self.assertRaisesRegex(research_runner.StartupError, expected):
                    await research_runner.run("tester", "test-credential", [], 9090)


class ResearchRunnerCLITests(unittest.TestCase):
    def test_requires_valid_token_before_connecting(self):
        for environment, expected in (
            ({}, "set AGENTDOCK_WORKER_TOKEN"),
            ({"AGENTDOCK_WORKER_TOKEN": "token with spaces"}, "only visible ASCII"),
        ):
            stderr = io.StringIO()
            with (
                self.subTest(environment=environment),
                patch.dict("os.environ", environment, clear=True),
                patch("sys.argv", ["research_runner", "--worker-id", "tester", "notes"]),
                patch.object(research_runner, "run", new_callable=AsyncMock) as run,
                redirect_stderr(stderr),
                self.assertRaises(SystemExit) as error,
            ):
                research_runner.main()
            self.assertEqual(error.exception.code, 2)
            self.assertIn(expected, stderr.getvalue())
            run.assert_not_called()
