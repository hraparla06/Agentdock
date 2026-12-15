import asyncio
import unittest

from agentdock.models import FixtureProvider, ModelBusy, ModelGateway, ModelRequest


class ModelGatewayTests(unittest.IsolatedAsyncioTestCase):
    async def test_validated_fixture_result(self):
        gateway = ModelGateway(FixtureProvider({"summary": "ok"}), concurrency=1)
        result = await gateway.generate(ModelRequest("summarize", {"summary": str}), timeout=1)
        self.assertEqual(result, {"summary": "ok"})
        with self.assertRaises(ValueError):
            await gateway.generate(ModelRequest("summarize", {"summary": int}), timeout=1)

    async def test_timeout_releases_capacity_and_saturation_rejects(self):
        entered = asyncio.Event()

        class WaitingProvider:
            async def generate(self, request):
                entered.set()
                await asyncio.Event().wait()

        gateway = ModelGateway(WaitingProvider(), concurrency=1)
        request = ModelRequest("summarize", {"summary": str})
        active = asyncio.create_task(gateway.generate(request, timeout=0.1))
        await entered.wait()
        with self.assertRaises(ModelBusy):
            await gateway.generate(request, timeout=1)
        with self.assertRaises(TimeoutError):
            await active
        with self.assertRaises(TimeoutError):
            await gateway.generate(request, timeout=0.01)


class LocalProviderTests(unittest.IsolatedAsyncioTestCase):
    async def test_ollama_contract(self):
        from agentdock.local_models import LocalProvider

        async def post(url, body):
            self.assertTrue(url.endswith("/api/generate"))
            self.assertEqual(body["format"]["required"], ["summary"])
            self.assertFalse(body["stream"])
            return {"response": '{"summary":"ok"}'}

        gateway = ModelGateway(LocalProvider("ollama", "fixture", post=post), concurrency=1)
        self.assertEqual(await gateway.generate(ModelRequest("test", {"summary": str}), timeout=1),
                         {"summary": "ok"})

    async def test_llama_contract_and_malformed_output(self):
        from agentdock.local_models import LocalProvider, ProviderFailure

        async def post(url, body):
            self.assertTrue(url.endswith("/v1/chat/completions"))
            self.assertEqual(body["response_format"]["type"], "json_object")
            return {"choices": [{"message": {"content": "invalid"}}]}

        gateway = ModelGateway(LocalProvider("llama.cpp", "fixture", post=post), concurrency=1)
        with self.assertRaises(ProviderFailure):
            await gateway.generate(ModelRequest("test", {"summary": str}), timeout=1)

    def test_rejects_nonlocal_endpoint(self):
        from agentdock.local_models import LocalProvider

        with self.assertRaises(ValueError):
            LocalProvider("ollama", "fixture", endpoint="http://example.com")


class QueueTests(unittest.IsolatedAsyncioTestCase):
    async def test_queue_is_bounded_and_accounts_for_timeout(self):
        entered = asyncio.Event()
        release = asyncio.Event()

        class Provider:
            async def generate(self, request):
                entered.set()
                await release.wait()
                return {"summary": "ok"}

        gateway = ModelGateway(Provider(), concurrency=1, queue_limit=1)
        request = ModelRequest("test", {"summary": str})
        active = asyncio.create_task(gateway.generate(request, timeout=2))
        await entered.wait()
        queued = asyncio.create_task(gateway.generate(request, timeout=0.1))
        await asyncio.sleep(0)
        with self.assertRaises(ModelBusy):
            await gateway.generate(request, timeout=1)
        with self.assertRaises(TimeoutError):
            await queued
        release.set()
        await active
        self.assertEqual(gateway.usage.succeeded, 1)
        self.assertEqual(gateway.usage.timed_out, 1)
        self.assertEqual(gateway.usage.rejected, 1)
        self.assertEqual(gateway.usage.in_flight, 0)
        self.assertEqual(gateway.usage.queued, 0)
