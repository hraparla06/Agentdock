"""Exercise the real Python worker against the Go coordinator."""

import asyncio
import hashlib
import os
import sys

import grpc
from worker.v1 import coordinator_pb2 as messages

from agentdock.models import ModelGateway
from agentdock.worker import run_once
from agentdock.worker_rpc import WorkerRPC


class Model:
    def __init__(self, phase):
        self.phase = phase
        self.calls = 0

    async def generate(self, request):
        if self.phase == "resume":
            raise AssertionError("recovery called the model again")
        self.calls += 1
        return {"summary": "recovered fixture"}


class SimulatedDisconnect(Exception):
    pass


class InterruptAfterSave(WorkerRPC):
    async def save(self, handle, step, result):
        await super().save(handle, step, result)
        raise SimulatedDisconnect


def fixture_token(worker_id):
    seed = os.environ["AGENTDOCK_FIXTURE_TOKEN"]
    return hashlib.sha256(f"{seed}:{worker_id}".encode()).hexdigest()


async def main(phase):
    model = Model(phase)
    async with grpc.aio.insecure_channel("127.0.0.1:9090") as channel:
        await asyncio.wait_for(channel.channel_ready(), timeout=15)
        client_type = InterruptAfterSave if phase == "interrupt" else WorkerRPC
        worker = client_type(channel, messages, "smoke-" + phase,
                             token=fixture_token("smoke-" + phase))
        await worker.register()
        if phase == "resume":
            await channel.unary_unary(
                "/agentdock.worker.v1.WorkerCoordinator/ReapExpired",
                request_serializer=messages.ReapExpiredRequest.SerializeToString,
                response_deserializer=messages.ReapExpiredResponse.FromString,
            )(messages.ReapExpiredRequest(limit=1), timeout=3,
              metadata=(("authorization", "Bearer " + os.environ["AGENTDOCK_REAPER_TOKEN"]),))
        try:
            ran = await run_once(worker, ModelGateway(model, concurrency=1))
        except SimulatedDisconnect:
            if phase != "interrupt" or model.calls != 1:
                raise
            return
        if phase != "resume" or not ran or model.calls:
            raise AssertionError("expected recovery without a model call")


if __name__ == "__main__":
    asyncio.run(main(sys.argv[1]))
