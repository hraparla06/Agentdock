"""Interrupt an actual fixture worker at each tool operation boundary."""

import asyncio
import hashlib
import os
import sqlite3
import sys
from contextlib import closing
from time import perf_counter

import grpc
from worker.v1 import coordinator_pb2 as messages

from agentdock.tools import FixtureCounter, run_tool_once
from agentdock.worker_rpc import SERVICE, WorkerRPC


class Interrupted(Exception):
    pass


class InterruptingWorker(WorkerRPC):
    def __init__(self, channel, phase):
        super().__init__(channel, messages, phase, capability="tool-fixture",
                         token=fixture_token(phase))
        self.phase = phase

    async def claim_tool(self, *args):
        operation = await super().claim_tool(*args)
        if self.phase == "before-effect":
            assert operation.disposition == "execute"
            raise Interrupted
        return operation

    async def finish_tool(self, *args):
        if self.phase == "after-effect":
            raise Interrupted
        operation = await super().finish_tool(*args)
        if self.phase == "after-result":
            assert operation.disposition == "complete"
            raise Interrupted
        return operation


def fixture_token(worker_id):
    seed = os.environ["AGENTDOCK_FIXTURE_TOKEN"]
    return hashlib.sha256(f"{seed}:{worker_id}".encode()).hexdigest()


async def main(phase):
    path = "/effects/fixture.sqlite"
    provider = FixtureCounter(path)
    async with grpc.aio.insecure_channel("127.0.0.1:9090") as channel:
        await asyncio.wait_for(channel.channel_ready(), timeout=15)
        worker = InterruptingWorker(channel, phase)
        await worker.register()
        if phase == "resume":
            await channel.unary_unary(
                SERVICE + "ReapExpired",
                request_serializer=messages.ReapExpiredRequest.SerializeToString,
                response_deserializer=messages.ReapExpiredResponse.FromString,
            )(messages.ReapExpiredRequest(limit=1), timeout=3,
              metadata=(("authorization", "Bearer " + os.environ["AGENTDOCK_REAPER_TOKEN"]),))
        started = perf_counter()
        try:
            ran = await run_tool_once(worker, provider)
        except Interrupted:
            assert phase != "resume"
            return
        assert phase == "resume" and ran
        print(f"Recovered worker attempt wall time: {(perf_counter() - started) * 1000:.1f} ms")
    with closing(sqlite3.connect(path)) as db:
        assert db.execute("SELECT count FROM effects").fetchall() == [(7,)]


if __name__ == "__main__":
    asyncio.run(main(sys.argv[1]))
