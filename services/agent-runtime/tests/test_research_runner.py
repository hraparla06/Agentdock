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


class ResearchPollingTests(unittest.IsolatedAsyncioTestCase):
    async def test_only_delays_when_no_task_is_available(self):
        coordinator = object()
        sources = [Path("notes")]
        index = Path("index.sqlite3")
        with (
            patch.object(research_runner, "run_once",
                         AsyncMock(side_effect=[True, False, RuntimeError("stop")])) as run_once,
            patch.object(research_runner.asyncio, "sleep", new_callable=AsyncMock) as sleep,
            self.assertRaisesRegex(RuntimeError, "stop"),
        ):
            await research_runner.poll(coordinator, sources, index=index, interval=2)
        self.assertEqual(run_once.await_count, 3)
        run_once.assert_awaited_with(coordinator, sources, index=index)
        sleep.assert_awaited_once_with(2)

    def test_cli_passes_operator_index_and_poll_interval_to_runner(self):
        from contextlib import redirect_stdout

        with (
            patch.dict("os.environ", {"AGENTDOCK_WORKER_TOKEN": "test-credential"}),
            patch("sys.argv", ["research_runner", "--worker-id", "tester",
                               "--index", "private.sqlite3", "--poll-interval", "2"]),
            patch.object(research_runner, "run", new_callable=AsyncMock) as run,
            redirect_stdout(io.StringIO()),
        ):
            research_runner.main()
        run.assert_awaited_once_with("tester", "test-credential", [], 9090,
                                     index=Path("private.sqlite3"), poll_interval=2)

    async def test_transient_rpc_error_waits_and_retries(self):
        failure = ConnectionError("disconnected")
        with (
            patch.object(research_runner, "run_once",
                         AsyncMock(side_effect=[failure, ValueError("bad task")])) as run_once,
            patch.object(research_runner.asyncio, "sleep", new_callable=AsyncMock) as sleep,
            self.assertRaisesRegex(ValueError, "bad task"),
        ):
            await research_runner.poll(
                object(), [Path("notes")], index=None, interval=2,
                retryable=lambda error: error is failure,
            )
        self.assertEqual(run_once.await_count, 2)
        sleep.assert_awaited_once_with(2)
