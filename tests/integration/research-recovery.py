"""Disconnect a research worker immediately after its checkpoint is committed."""

import asyncio
import os
from pathlib import Path

import grpc
from worker.v1 import coordinator_pb2

from agentdock.research_worker import CAPABILITY, run_once
from agentdock.worker_rpc import WorkerRPC


class Disconnected(Exception):
    pass


class InterruptAfterSave(WorkerRPC):
    async def save(self, handle, step, result):
        await super().save(handle, step, result)
        raise Disconnected


async def main():
    async with grpc.aio.insecure_channel("127.0.0.1:9090") as channel:
        await asyncio.wait_for(channel.channel_ready(), timeout=15)
        worker = InterruptAfterSave(
            channel, coordinator_pb2, "smoke-research", capability=CAPABILITY,
            token=os.environ["AGENTDOCK_WORKER_TOKEN"],
        )
        await worker.register()
        try:
            await run_once(worker, [], index=Path("/tmp/research.sqlite3"))
        except Disconnected:
            return
        raise AssertionError("worker did not save a checkpoint before disconnect")


if __name__ == "__main__":
    asyncio.run(main())
