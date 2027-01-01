import io
import unittest
from contextlib import redirect_stderr, redirect_stdout
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock, patch

from agentdock import lease_reaper
from agentdock.worker_rpc import SERVICE

TOKEN = "a" * 64


class FakeRpcError(Exception):
    def __init__(self, status):
        self.status = status

    def code(self):
        return self.status


class LeaseReaperTests(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        self.request = Mock(return_value=object())
        self.response_decoder = Mock()
        self.reap = AsyncMock(return_value=SimpleNamespace(reaped=2))
        self.channel = AsyncMock()
        self.channel.unary_unary = Mock(return_value=self.reap)
        self.channel.__aenter__.return_value = self.channel
        self.open_channel = Mock(return_value=self.channel)
        messages = SimpleNamespace(
            ReapExpiredRequest=self.request,
            ReapExpiredResponse=SimpleNamespace(FromString=self.response_decoder),
        )
        grpc = SimpleNamespace(
            aio=SimpleNamespace(insecure_channel=self.open_channel, AioRpcError=FakeRpcError),
            StatusCode=SimpleNamespace(
                UNAVAILABLE="unavailable", DEADLINE_EXCEEDED="deadline",
                UNAUTHENTICATED="unauthenticated", PERMISSION_DENIED="denied",
            ),
        )
        worker_v1 = SimpleNamespace(coordinator_pb2=messages)
        modules = patch.dict("sys.modules", {
            "grpc": grpc,
            "worker": SimpleNamespace(v1=worker_v1),
            "worker.v1": worker_v1,
            "worker.v1.coordinator_pb2": messages,
        })
        modules.start()
        self.addCleanup(modules.stop)

    async def test_one_shot_calls_only_reap_with_a_bearer_token(self):
        self.assertEqual(await lease_reaper.run(TOKEN, 9099, limit=4), 2)
        self.open_channel.assert_called_once_with(
            "127.0.0.1:9099", options=(("grpc.enable_http_proxy", 0),),
        )
        self.channel.unary_unary.assert_called_once()
        method, = self.channel.unary_unary.call_args.args
        self.assertEqual(method, SERVICE + "ReapExpired")
        kwargs = self.channel.unary_unary.call_args.kwargs
        self.assertIs(kwargs["response_deserializer"], self.response_decoder)
        request = SimpleNamespace(SerializeToString=lambda: b"request")
        self.assertEqual(kwargs["request_serializer"](request), b"request")
        self.request.assert_called_once_with(limit=4)
        self.reap.assert_awaited_once_with(
            self.request.return_value, timeout=7, metadata=(("authorization", "Bearer " + TOKEN),),
        )
        self.channel.__aexit__.assert_awaited_once()

    async def test_poll_delays_after_a_full_batch_and_a_transient_error(self):
        self.reap.side_effect = [
            SimpleNamespace(reaped=4), FakeRpcError("unavailable"), FakeRpcError("denied"),
        ]
        with (
            patch.object(lease_reaper.asyncio, "sleep", new_callable=AsyncMock) as sleep,
            self.assertLogs(level="WARNING"),
            self.assertRaisesRegex(lease_reaper.StartupError, "AGENTDOCK_REAPER_TOKEN"),
        ):
            await lease_reaper.run(TOKEN, 9099, limit=4, poll_interval=2)
        self.assertEqual(self.reap.await_count, 3)
        self.assertEqual([call.args for call in sleep.await_args_list], [(2,), (2,)])
        self.channel.__aexit__.assert_awaited_once()


class LeaseReaperCLITests(unittest.TestCase):
    def test_defaults_to_one_batch(self):
        with (
            patch.dict("os.environ", {"AGENTDOCK_REAPER_TOKEN": TOKEN}, clear=True),
            patch("sys.argv", ["lease_reaper"]),
            patch.object(lease_reaper, "run", AsyncMock(return_value=2)) as run,
            redirect_stdout(io.StringIO()) as stdout,
        ):
            lease_reaper.main()
        run.assert_awaited_once_with(TOKEN, 9090, limit=32, poll_interval=None)
        self.assertIn("2", stdout.getvalue())

    def test_invalid_arguments_do_not_connect(self):
        for args, environment in (
            ([], {"AGENTDOCK_WORKER_TOKEN": TOKEN}),
            ([], {"AGENTDOCK_REAPER_TOKEN": "A" * 64}),
            (["--limit", "0"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--limit", "65"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--port", "0"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--port", "65536"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--poll-interval", "0"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--poll-interval", "61"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
            (["--poll-interval", "nan"], {"AGENTDOCK_REAPER_TOKEN": TOKEN}),
        ):
            with (
                self.subTest(args=args),
                patch.dict("os.environ", environment, clear=True),
                patch("sys.argv", ["lease_reaper", *args]),
                patch.object(lease_reaper, "run", new_callable=AsyncMock) as run,
                redirect_stderr(io.StringIO()),
                self.assertRaises(SystemExit) as error,
            ):
                lease_reaper.main()
            self.assertEqual(error.exception.code, 2)
            run.assert_not_called()
