"""Operate AgentDock workflows through the local gateway from the command line."""

import argparse
import json
import sys
from pathlib import Path

from .workflow_client import DEFAULT_URL, MAX_REQUEST_BYTES, WorkflowClient, WorkflowClientError


def _read_object(path: Path) -> dict:
    with path.open("rb") as file:
        raw = file.read(MAX_REQUEST_BYTES + 1)
    if len(raw) > MAX_REQUEST_BYTES:
        raise ValueError(f"{path}: JSON file exceeds {MAX_REQUEST_BYTES} bytes")
    try:
        data = json.loads(raw.decode("utf-8"))
    except (ValueError, RecursionError) as error:
        raise ValueError(f"{path}: invalid UTF-8 JSON") from error
    if not isinstance(data, dict):
        raise ValueError(f"{path}: expected a JSON object")
    return data


def _register(client: WorkflowClient, args: argparse.Namespace) -> dict:
    fixture = _read_object(args.fixture)
    if not {"id", "definition"} <= fixture.keys() <= {"id", "definition", "version"}:
        raise ValueError("registration requires id and definition, with an optional version")
    return client.register_workflow(fixture["id"], fixture["definition"], version=fixture.get("version", 1))


def _submit(client: WorkflowClient, args: argparse.Namespace) -> dict:
    inputs = _read_object(args.inputs) if args.inputs is not None else {}
    return client.submit_run(
        args.workflow_id, version=args.version, inputs=inputs, idempotency_key=args.idempotency_key,
    )


def _inspect(client: WorkflowClient, args: argparse.Namespace) -> dict:
    return client.get_run(args.run_id)


def _wait(client: WorkflowClient, args: argparse.Namespace) -> dict:
    return client.wait_for_run(args.run_id, timeout=args.timeout, poll_interval=args.poll_interval)


def _cancel(client: WorkflowClient, args: argparse.Namespace) -> dict:
    return client.cancel_run(args.run_id)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default=DEFAULT_URL, help="local gateway URL")
    parser.add_argument("--request-timeout", type=float, default=5.0, help="per-request timeout in seconds")
    commands = parser.add_subparsers(dest="command", required=True)

    register = commands.add_parser("register", help="register an immutable workflow from a JSON file")
    register.add_argument("fixture", type=Path)
    register.set_defaults(handler=_register)

    submit = commands.add_parser("submit", help="submit a versioned workflow run")
    submit.add_argument("workflow_id")
    submit.add_argument("--version", required=True, type=int)
    submit.add_argument("--idempotency-key", required=True, help="reuse the same key when retrying")
    submit.add_argument("--inputs", type=Path, help="JSON object file, defaults to an empty object")
    submit.set_defaults(handler=_submit)

    inspect = commands.add_parser("inspect", help="show the current run details")
    inspect.add_argument("run_id")
    inspect.set_defaults(handler=_inspect)

    wait = commands.add_parser("wait", help="wait for any terminal run state")
    wait.add_argument("run_id")
    wait.add_argument("--timeout", type=float, default=60.0, help="overall wait timeout in seconds")
    wait.add_argument("--poll-interval", type=float, default=0.5, help="seconds between inspections")
    wait.set_defaults(handler=_wait)

    cancel = commands.add_parser("cancel", help="request cancellation of an active run")
    cancel.add_argument("run_id")
    cancel.set_defaults(handler=_cancel)

    args = parser.parse_args(argv)
    try:
        client = WorkflowClient(args.url, timeout=args.request_timeout)
        result = args.handler(client, args)
    except WorkflowClientError as error:
        print(f"{parser.prog}: {error}", file=sys.stderr)
        return 1
    except (OSError, ValueError) as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
