"""Run local research tasks through the AgentDock coordinator."""

import argparse
import asyncio
import logging
import os
from collections.abc import Callable
from pathlib import Path

from .research_worker import CAPABILITY, run_once
from .worker_rpc import WorkerRPC


class StartupError(RuntimeError):
    """The local research runner could not start."""


async def poll(coordinator, sources: list[Path], *, index: Path | None, interval: float,
               retryable: Callable[[Exception], bool] | None = None) -> None:
    """Process available work serially and back off when the queue is empty."""
    while True:
        try:
            if await run_once(coordinator, sources, index=index):
                continue
        except Exception as error:
            if retryable is None or not retryable(error):
                raise
            logging.warning("Coordinator temporarily unavailable. Retrying research claims.")
        await asyncio.sleep(interval)


async def run(worker_id: str, token: str, sources: list[Path], port: int, *,
              index: Path | None = None, poll_interval: float | None = None) -> bool:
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
            if poll_interval is not None:
                def retryable(error):
                    return isinstance(error, grpc.aio.AioRpcError) and error.code() in {
                        grpc.StatusCode.UNAVAILABLE, grpc.StatusCode.DEADLINE_EXCEEDED,
                    }

                await poll(coordinator, sources, index=index, interval=poll_interval,
                           retryable=retryable)
            return await run_once(coordinator, sources, index=index)
        except grpc.aio.AioRpcError as exc:
            if exc.code() in {grpc.StatusCode.UNAUTHENTICATED, grpc.StatusCode.PERMISSION_DENIED}:
                raise StartupError("the coordinator rejected worker authorization. Check that "
                                   "AGENTDOCK_WORKER_TOKEN is valid for this worker ID and capability") from exc
            raise


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--worker-id", required=True)
    parser.add_argument("--port", type=int, default=9090)
    parser.add_argument("--index", type=Path, help="operator-approved local corpus index")
    parser.add_argument("--poll-interval", type=float, metavar="SECONDS",
                        help="keep claiming tasks, waiting this long when the queue is empty")
    parser.add_argument("sources", nargs="*", type=Path, help="operator-approved source files")
    args = parser.parse_args()
    token = os.environ.get("AGENTDOCK_WORKER_TOKEN")
    if not token:
        parser.error("set AGENTDOCK_WORKER_TOKEN to the worker's bearer credential")
    if not all("!" <= character <= "~" for character in token):
        parser.error("AGENTDOCK_WORKER_TOKEN must contain only visible ASCII characters without spaces")
    if not 1 <= args.port <= 65535:
        parser.error("port must be between 1 and 65535")
    if bool(args.sources) == bool(args.index):
        parser.error("supply source files or --index")
    if args.poll_interval is not None and not 0.1 <= args.poll_interval <= 60:
        parser.error("poll interval must be between 0.1 and 60 seconds")
    try:
        ran = asyncio.run(run(args.worker_id, token, args.sources, args.port,
                              index=args.index, poll_interval=args.poll_interval))
    except StartupError as exc:
        parser.error(str(exc))
    except TimeoutError:
        parser.error("timed out waiting for the coordinator or research task")
    except KeyboardInterrupt:
        return
    print("Research task completed." if ran else "No research task available.")


if __name__ == "__main__":
    main()
