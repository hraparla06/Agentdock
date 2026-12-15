import unittest
from datetime import datetime, timedelta, timezone
from types import SimpleNamespace

from agentdock.models import ModelGateway
from agentdock.worker import run_once


class WorkerTests(unittest.IsolatedAsyncioTestCase):
    async def test_resume_reuses_committed_model_decision(self):
        class Provider:
            calls = 0

            async def generate(self, request):
                self.calls += 1
                return {"summary": "verified"}

        class Coordinator:
            checkpoint = None
            completed = False
            fail_after_save = True

            async def claim(self):
                return SimpleNamespace(
                    handle="claimed",
                    expires_at=datetime.now(timezone.utc) + timedelta(seconds=20),
                    definition={"type": "fixture", "input": {"prompt": "Summarize."}},
                )

            async def start(self, handle):
                return SimpleNamespace(handle="running", expires_at=datetime.now(timezone.utc) + timedelta(seconds=20))

            async def read(self, handle):
                return self.checkpoint

            async def save(self, handle, step, result):
                self.checkpoint = step, result
                if self.fail_after_save:
                    raise ConnectionError("worker disconnected after durable write")

            async def complete(self, handle):
                self.completed = True

        coordinator, provider = Coordinator(), Provider()
        gateway = ModelGateway(provider, concurrency=1)
        with self.assertRaises(ConnectionError):
            await run_once(coordinator, gateway)
        self.assertFalse(coordinator.completed)
        coordinator.fail_after_save = False
        await run_once(coordinator, gateway)
        self.assertTrue(coordinator.completed)
        self.assertEqual(provider.calls, 1)
        self.assertEqual(coordinator.checkpoint[1]["output"], {"summary": "verified"})
