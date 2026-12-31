"""Run one local research task through the AgentDock coordinator."""

import argparse
import asyncio
import os
from pathlib import Path

from .research_worker import CAPABILITY, run_once
from .worker_rpc import WorkerRPC


class StartupError(RuntimeError):
    """The local research runner could not start."""


async def run(worker_id: str, token: str, sources: list[Path], port: int) -> bool:
    try:
        import grpc
        import worker.v1.coordinator_pb2 as coordinator_pb2
    except ModuleNotFoundError as exc:
        if exc.name == "grpc":
            raise StartupError("install grpcio to connect to the coordinator") from exc
        if exc.name in {"google", "google.protobuf"}:
            raise StartupError("install protobuf to load the generated coordinator messages") from exc
        if exc.name in {"worker", "worker.v1", "worker.v1.coordinator_pb2"}:
            raise StartupError("generate worker/v1/coordinator_pb2.py from coordinator.proto "
                               "and add its output directory to PYTHONPATH") from exc
        raise

    async with grpc.aio.insecure_channel(f"127.0.0.1:{port}") as channel:
        await asyncio.wait_for(channel.channel_ready(), timeout=10)
        coordinator = WorkerRPC(
            channel, coordinator_pb2, worker_id, capability=CAPABILITY, token=token,
        )
        try:
            await coordinator.register()
            return await run_once(coordinator, sources)
        except grpc.aio.AioRpcError as exc:
            if exc.code() in {grpc.StatusCode.UNAUTHENTICATED, grpc.StatusCode.PERMISSION_DENIED}:
                raise StartupError("the coordinator rejected worker authorization. Check that "
                                   "AGENTDOCK_WORKER_TOKEN is valid for this worker ID and capability") from exc
            raise


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--worker-id", required=True)
    parser.add_argument("--port", type=int, default=9090)
    parser.add_argument("sources", nargs="+", type=Path, help="operator-approved source files")
    args = parser.parse_args()
    token = os.environ.get("AGENTDOCK_WORKER_TOKEN")
    if not token:
        parser.error("set AGENTDOCK_WORKER_TOKEN to the worker's bearer credential")
    if not all("!" <= character <= "~" for character in token):
        parser.error("AGENTDOCK_WORKER_TOKEN must contain only visible ASCII characters without spaces")
    if not 1 <= args.port <= 65535:
        parser.error("port must be between 1 and 65535")
    try:
        ran = asyncio.run(run(args.worker_id, token, args.sources, args.port))
    except StartupError as exc:
        parser.error(str(exc))
    except TimeoutError:
        parser.error("timed out waiting for the coordinator or research task")
    print("Research task completed." if ran else "No research task available.")


if __name__ == "__main__":
    main()
