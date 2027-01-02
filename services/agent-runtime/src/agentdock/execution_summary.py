"""Summarize observed task activity from an AgentDock event capture."""

import argparse
import json
from collections import Counter
from datetime import datetime
from pathlib import Path
from uuid import UUID

from .execution_timeline import inspect_capture

# These events carry the worker snapshot written by record_worker_event().
_WORKER_SNAPSHOTS = frozenset({
    "task.leased", "task.checkpointed", "task.canceled", "task.renew",
    "task.start", "task.complete", "task.fail", "task.retry", "task.timer",
    "task.lease_expired", "task.woke", "tool.intent_recorded", "tool.result_recorded",
})
_TASK_STATES = frozenset({
    "BLOCKED", "QUEUED", "LEASED", "RUNNING", "RETRY_WAIT", "WAITING_APPROVAL",
    "WAITING_TIMER", "NEEDS_RECONCILIATION", "CANCEL_REQUESTED", "SUCCEEDED", "FAILED", "CANCELED",
})


def _task_id(value: object) -> str | None:
    if not isinstance(value, str):
        return None
    try:
        return str(UUID(value))
    except ValueError:
        return None


def _observed_tasks(events: list[dict]) -> list[dict]:
    tasks = {}
    for event in events:
        kind = event["event_type"]
        if kind != "task.transitioned" and kind not in _WORKER_SNAPSHOTS:
            continue
        payload = event["payload"]
        task_id = _task_id(payload.get("task_id"))
        if task_id is None:
            continue
        state = payload.get("to" if kind == "task.transitioned" else "state")
        attempt = payload.get("attempt") if kind in _WORKER_SNAPSHOTS else None
        valid_state = isinstance(state, str) and state in _TASK_STATES
        valid_attempt = type(attempt) is int and attempt > 0
        if not (valid_state or valid_attempt):
            continue
        task = tasks.setdefault(task_id, {
            "task_id": task_id, "last_observed_state": None, "state_sequence": None,
            "observed_attempts": set(),
        })
        if valid_state:
            task["last_observed_state"] = state
            task["state_sequence"] = event["sequence"]
        if valid_attempt:
            task["observed_attempts"].add(attempt)
    return [
        {**task, "observed_attempts": sorted(task["observed_attempts"])}
        for _, task in sorted(tasks.items())
    ]


def _summarize_run(timeline: dict) -> dict:
    events = timeline["events"]
    timestamps = [datetime.fromisoformat(event["occurred_at"]) for event in events]
    tasks = _observed_tasks(events)
    states = Counter(task["last_observed_state"] for task in tasks if task["last_observed_state"] is not None)
    return {
        "tenant_id": timeline["tenant_id"],
        "run_id": timeline["run_id"],
        "elapsed_capture_seconds": (max(timestamps) - min(timestamps)).total_seconds(),
        "missing_sequences": timeline["missing_sequences"],
        "event_counts": dict(Counter(event["event_type"] for event in events)),
        "task_state_counts": dict(states),
        "failed_task_ids": [task["task_id"] for task in tasks if task["last_observed_state"] == "FAILED"],
        "tasks": tasks,
    }


def summarize_capture(path: Path, *, tenant: str | None = None, run_id: str | None = None) -> dict:
    """Report observed events and task states without inferring a final run outcome."""
    capture = inspect_capture(path, tenant=tenant, run_id=run_id)
    return {
        "event_count": capture["event_count"],
        "duplicate_deliveries": capture["duplicate_deliveries"],
        "runs": [_summarize_run(timeline) for timeline in capture["timelines"]],
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("capture", type=Path, help="UTF-8 JSON Lines event capture")
    parser.add_argument("--tenant", help="limit the report to a tenant ID")
    parser.add_argument("--run-id", help="limit the report to a run UUID")
    args = parser.parse_args()
    try:
        result = summarize_capture(args.capture, tenant=args.tenant, run_id=args.run_id)
    except (OSError, ValueError) as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
