"""Inspect captured AgentDock execution-event envelopes in a JSON Lines file."""

import argparse
from collections import defaultdict
from datetime import datetime
import json
from pathlib import Path
import re

MAX_EVENT_BYTES = 256 << 10
MAX_CAPTURE_BYTES = 16 << 20
MAX_CAPTURE_LINES = 10_000

_EVENT_FIELDS = {
    "schema_version", "event_id", "tenant_id", "run_id", "sequence",
    "event_type", "occurred_at", "payload",
}
_UUID = re.compile(r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}")
_TIMESTAMP = re.compile(
    r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}"
    r"(?:\.[0-9]+)?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])"
)


def _uuid(value):
    return isinstance(value, str) and _UUID.fullmatch(value) is not None


def _label(value):
    return isinstance(value, str) and 1 <= len(value) <= 128


def _strict_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON object field")
        result[key] = value
    return result


def _decode_event(raw):
    event = json.loads(raw.decode("utf-8"), object_pairs_hook=_strict_object)
    if not isinstance(event, dict) or event.keys() != _EVENT_FIELDS:
        raise ValueError("expected a version 1 execution-event envelope")
    version, sequence = event["schema_version"], event["sequence"]
    if type(version) is not int or version != 1:
        raise ValueError("unsupported schema_version")
    if not _uuid(event["event_id"]) or not _uuid(event["run_id"]):
        raise ValueError("invalid event_id or run_id")
    if not _label(event["tenant_id"]) or not _label(event["event_type"]):
        raise ValueError("invalid tenant_id or event_type")
    if type(sequence) is not int or not 1 <= sequence <= (1 << 63) - 1:
        raise ValueError("sequence must be a positive signed 64-bit integer")
    timestamp = event["occurred_at"]
    if not isinstance(timestamp, str) or not _TIMESTAMP.fullmatch(timestamp):
        raise ValueError("occurred_at must be an RFC 3339 timestamp")
    datetime.fromisoformat(timestamp)
    if not isinstance(event["payload"], dict):
        raise ValueError("payload must be a JSON object")
    serialized = json.dumps(event, sort_keys=True, allow_nan=False, separators=(",", ":"))
    return event, serialized


def inspect_capture(path: Path, *, tenant: str | None = None, run_id: str | None = None) -> dict:
    """Validate the capture, group matching events, and report internal sequence gaps."""
    if tenant is not None and not _label(tenant):
        raise ValueError("tenant must be between 1 and 128 characters")
    if run_id is not None and not _uuid(run_id):
        raise ValueError("invalid run ID")
    run_id = run_id.lower() if run_id is not None else None
    groups = defaultdict(list)
    event_ids = {}
    event_positions = set()
    duplicate_deliveries = 0
    total_bytes = 0
    with path.open("rb") as stream:
        for number, raw in enumerate(iter(lambda: stream.readline(MAX_EVENT_BYTES + 3), b""), 1):
            total_bytes += len(raw)
            if total_bytes > MAX_CAPTURE_BYTES or number > MAX_CAPTURE_LINES:
                raise ValueError(f"line {number}: capture exceeds its size or event count limit")
            raw = raw.removesuffix(b"\n").removesuffix(b"\r")
            if len(raw) > MAX_EVENT_BYTES:
                raise ValueError(f"line {number}: event exceeds {MAX_EVENT_BYTES} bytes")
            try:
                event, serialized = _decode_event(raw)
            except (ValueError, RecursionError) as error:
                raise ValueError(f"line {number}: {error}") from error

            event_id = event["event_id"].lower()
            event_tenant = event["tenant_id"]
            event_run = event["run_id"].lower()
            position = event_tenant, event_run, event["sequence"]
            matches = (tenant is None or event_tenant == tenant) and (run_id is None or event_run == run_id)
            if event_id in event_ids:
                if event_ids[event_id] != serialized:
                    raise ValueError(f"line {number}: conflicting event ID")
                duplicate_deliveries += int(matches)
                continue
            if position in event_positions:
                raise ValueError(f"line {number}: conflicting sequence for tenant and run")
            event_ids[event_id] = serialized
            event_positions.add(position)
            if matches:
                groups[event_tenant, event_run].append(event)

    timelines = []
    for (event_tenant, event_run), events in sorted(groups.items()):
        events.sort(key=lambda event: event["sequence"])
        missing = [
            {"start": previous["sequence"] + 1, "end": current["sequence"] - 1}
            for previous, current in zip(events, events[1:])
            if current["sequence"] - previous["sequence"] > 1
        ]
        timelines.append({
            "tenant_id": event_tenant,
            "run_id": event_run,
            "missing_sequences": missing,
            "events": events,
        })
    return {
        "event_count": sum(len(events) for events in groups.values()),
        "duplicate_deliveries": duplicate_deliveries,
        "timelines": timelines,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("capture", type=Path, help="UTF-8 JSON Lines event capture")
    parser.add_argument("--tenant", help="limit the report to a tenant ID")
    parser.add_argument("--run-id", help="limit the report to a run UUID")
    args = parser.parse_args()
    try:
        report = inspect_capture(args.capture, tenant=args.tenant, run_id=args.run_id)
    except (OSError, ValueError) as error:
        parser.error(str(error))
    print(json.dumps(report, ensure_ascii=True, indent=2))


if __name__ == "__main__":
    main()
