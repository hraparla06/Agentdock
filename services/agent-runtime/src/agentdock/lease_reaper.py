"""Recover expired task leases through the local AgentDock coordinator."""

import argparse
import asyncio
import logging
import os
import re

from .worker_rpc import SERVICE


class StartupError(RuntimeError):
    """The reaper could not start or continue."""


async def run(token: str, port: int, *, limit: int, poll_interval: float | None = None) -> int:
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

    async with grpc.aio.insecure_channel(
        f"127.0.0.1:{port}", options=(("grpc.enable_http_proxy", 0),),
    ) as channel:
        reap = channel.unary_unary(
            SERVICE + "ReapExpired",
            request_serializer=lambda request: request.SerializeToString(),
            response_deserializer=coordinator_pb2.ReapExpiredResponse.FromString,
        )
        request = coordinator_pb2.ReapExpiredRequest(limit=limit)
        metadata = (("authorization", "Bearer " + token),)
        while True:
            try:
                # The gateway allows six seconds for authorization and processing.
                reply = await reap(request, timeout=7, metadata=metadata)
            except grpc.aio.AioRpcError as exc:
                code = exc.code()
                if code in {grpc.StatusCode.UNAUTHENTICATED, grpc.StatusCode.PERMISSION_DENIED}:
                    raise StartupError("the coordinator rejected reaper authorization. Check that "
                                       "AGENTDOCK_REAPER_TOKEN is valid and has reaping permission") from exc
                if poll_interval is None or code not in {
                    grpc.StatusCode.UNAVAILABLE, grpc.StatusCode.DEADLINE_EXCEEDED,
                }:
                    raise StartupError(f"coordinator could not reap expired leases ({code.name})") from exc
                logging.warning("Coordinator temporarily unavailable. Retrying lease reaping.")
            else:
                if poll_interval is None:
                    return reply.reaped
                if reply.reaped:
                    logging.info("Reaped %d expired leases.", reply.reaped)
            await asyncio.sleep(poll_interval)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=9090)
    parser.add_argument("--limit", type=int, default=32,
                        help="maximum leases to reap per request (default: 32)")
    parser.add_argument("--poll-interval", type=float, metavar="SECONDS",
                        help="keep reaping, waiting this long between requests")
    args = parser.parse_args()
    token = os.environ.get("AGENTDOCK_REAPER_TOKEN", "")
    if not re.fullmatch(r"[0-9a-f]{64}", token):
        parser.error("set AGENTDOCK_REAPER_TOKEN to a reaping credential of 64 lowercase hex characters")
    if not 1 <= args.port <= 65535:
        parser.error("port must be between 1 and 65535")
    if not 1 <= args.limit <= 64:
        parser.error("limit must be between 1 and 64")
    if args.poll_interval is not None and not 0.1 <= args.poll_interval <= 60:
        parser.error("poll interval must be between 0.1 and 60 seconds")

    logging.basicConfig(level=logging.INFO, format="%(levelname)s: %(message)s")
    try:
        reaped = asyncio.run(run(token, args.port, limit=args.limit, poll_interval=args.poll_interval))
    except StartupError as exc:
        parser.error(str(exc))
    except KeyboardInterrupt:
        return
    print(f"Reaped {reaped} expired leases.")


if __name__ == "__main__":
    main()
