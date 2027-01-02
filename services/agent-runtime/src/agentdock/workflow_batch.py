"""Validate a batch manifest and submit its workflows to the local gateway."""

import argparse
import json
import sys
from pathlib import Path

from .workflow_client import (
    DEFAULT_URL,
    WorkflowAPIError,
    WorkflowClient,
    WorkflowClientError,
    _encode_request,
    _matches,
    _REQUEST_KEY,
    _valid_version,
    _WORKFLOW_ID,
)


MAX_MANIFEST_BYTES = 1 << 20
MAX_RUNS = 128
_RUN_FIELDS = {"workflow_id", "workflow_version", "idempotency_key", "inputs"}


def _unique_fields(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON field {key!r}")
        result[key] = value
    return result


def _reject_nonfinite(value):
    raise ValueError(f"non-finite JSON value {value}")


def load_manifest(path: Path) -> list[dict]:
    """Load and validate every submission before contacting the gateway."""
    with path.open("rb") as stream:
        raw = stream.read(MAX_MANIFEST_BYTES + 1)
    if len(raw) > MAX_MANIFEST_BYTES:
        raise ValueError(f"manifest exceeds {MAX_MANIFEST_BYTES} bytes")
    try:
        manifest = json.loads(
            raw.decode("utf-8"), object_pairs_hook=_unique_fields, parse_constant=_reject_nonfinite,
        )
    except (ValueError, RecursionError) as error:
        raise ValueError(f"invalid manifest JSON: {error}") from error
    if not isinstance(manifest, dict) or manifest.keys() != {"schema_version", "runs"}:
        raise ValueError("manifest requires schema_version and runs")
    if type(manifest["schema_version"]) is not int or manifest["schema_version"] != 1:
        raise ValueError("manifest schema_version must be 1")
    runs = manifest["runs"]
    if not isinstance(runs, list) or not 1 <= len(runs) <= MAX_RUNS:
        raise ValueError(f"manifest requires between 1 and {MAX_RUNS} runs")

    key_positions = {}
    for position, run in enumerate(runs, 1):
        if not isinstance(run, dict) or run.keys() != _RUN_FIELDS:
            raise ValueError(f"run {position}: expected workflow_id, workflow_version, "
                             "idempotency_key, and inputs")
        workflow_id, version = run["workflow_id"], run["workflow_version"]
        key, inputs = run["idempotency_key"], run["inputs"]
        if not _matches(_WORKFLOW_ID, workflow_id) or not _valid_version(version):
            raise ValueError(f"run {position}: invalid workflow ID or version")
        if not _matches(_REQUEST_KEY, key) or not isinstance(inputs, dict):
            raise ValueError(f"run {position}: expected a valid idempotency key and JSON inputs object")
        scope = workflow_id, key
        if scope in key_positions:
            raise ValueError(f"run {position}: idempotency key duplicates run {key_positions[scope]}")
        key_positions[scope] = position
        try:
            _encode_request({"workflow_version": version, "inputs": inputs})
        except ValueError as error:
            raise ValueError(f"run {position}: {error}") from error
    return runs


def _submit(client: WorkflowClient, runs: list[dict]) -> dict:
    results = []
    submitted = 0
    for position, request in enumerate(runs, 1):
        workflow_id, version = request["workflow_id"], request["workflow_version"]
        key = request["idempotency_key"]
        row = {
            "position": position,
            "workflow_id": workflow_id,
            "workflow_version": version,
            "idempotency_key": key,
        }
        try:
            run = client.submit_run(workflow_id, version=version, inputs=request["inputs"], idempotency_key=key)
        except WorkflowAPIError as error:
            row.update(error=str(error), http_status=error.status, error_code=error.code)
        except WorkflowClientError as error:
            row["error"] = str(error)
        else:
            row.update(run_id=run["id"], state=run["state"])
            submitted += 1
        results.append(row)
    return {"submitted": submitted, "failed": len(results) - submitted, "results": results}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path, help="JSON file containing version 1 batch requests")
    parser.add_argument("--url", default=DEFAULT_URL, help="local gateway URL")
    parser.add_argument("--request-timeout", type=float, default=5.0, help="per-request timeout in seconds")
    parser.add_argument("--validate-only", action="store_true", help="check the manifest without submitting runs")
    args = parser.parse_args(argv)
    try:
        runs = load_manifest(args.manifest)
        if not args.validate_only:
            client = WorkflowClient(args.url, timeout=args.request_timeout)
    except (OSError, ValueError) as error:
        print(f"{parser.prog}: {error}", file=sys.stderr)
        return 2
    if args.validate_only:
        print(json.dumps({"run_count": len(runs)}, indent=2))
        return 0
    report = _submit(client, runs)
    print(json.dumps(report, indent=2))
    return int(report["failed"] != 0)


if __name__ == "__main__":
    raise SystemExit(main())
