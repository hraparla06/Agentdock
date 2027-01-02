"""Compare two AgentDock workflow JSON revisions without contacting the gateway."""

import argparse
import json
from collections import defaultdict
from pathlib import Path

from .workflow_plan import _read_workflow, plan_workflow


def _canonical_fields(document: dict) -> dict[str, str]:
    return {
        field: json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)
        for field, value in document.items()
    }


def _revision(document: object, label: str) -> tuple[dict, dict, set, dict]:
    try:
        plan = plan_workflow(document)
        graph = document.get("definition", document)
        tasks = {}
        edges = set()
        for task in graph["tasks"]:
            task_id = task["id"]
            parents = sorted(task.get("depends_on") or [])
            normalized = {
                **task,
                "type": task.get("type") or "fixture",
                "input": {} if task.get("input") is None else task["input"],
                "depends_on": parents,
            }
            tasks[task_id] = _canonical_fields(normalized)
            edges.update((task_id, parent) for parent in parents)
        metadata = _canonical_fields({field: value for field, value in graph.items() if field != "tasks"})
    except (ValueError, RecursionError) as error:
        raise ValueError(f"{label}: {error}") from error
    return tasks, metadata, edges, plan


def _changed_fields(baseline: dict[str, str], candidate: dict[str, str]) -> list[str]:
    return sorted(
        field for field in baseline.keys() | candidate.keys()
        if baseline.get(field) != candidate.get(field)
    )


def _descendants(edges: set[tuple[str, str]], roots: set[str]) -> set[str]:
    children = defaultdict(set)
    for child, parent in edges:
        children[parent].add(child)
    visited = set(roots)
    remaining = list(roots)
    while remaining:
        new_children = children[remaining.pop()] - visited
        visited.update(new_children)
        remaining.extend(new_children)
    return visited - roots


def _edge_records(edges: set[tuple[str, str]]) -> list[dict[str, str]]:
    return [{"task": child, "dependency": parent} for child, parent in sorted(edges)]


def compare_workflows(baseline: object, candidate: object) -> dict:
    """Report definition edits and resulting execution topology for two JSON graphs.

    Compare graph content and ignore registration envelope metadata. Downstream
    impact follows dependencies within each revision independently.
    """
    old_tasks, old_metadata, old_edges, old_plan = _revision(baseline, "baseline")
    new_tasks, new_metadata, new_edges, new_plan = _revision(candidate, "candidate")

    added = new_tasks.keys() - old_tasks.keys()
    removed = old_tasks.keys() - new_tasks.keys()
    changed = {}
    for task_id in sorted(old_tasks.keys() & new_tasks.keys()):
        fields = _changed_fields(old_tasks[task_id], new_tasks[task_id])
        if fields:
            changed[task_id] = fields
    affected = added | removed | changed.keys()
    downstream = _descendants(old_edges, affected) | _descendants(new_edges, affected)
    workflow_fields = _changed_fields(old_metadata, new_metadata)
    return {
        "has_changes": bool(affected or workflow_fields),
        "added_tasks": sorted(added),
        "removed_tasks": sorted(removed),
        "changed_tasks": [{"id": task_id, "fields": fields} for task_id, fields in changed.items()],
        "changed_workflow_fields": workflow_fields,
        "added_edges": _edge_records(new_edges - old_edges),
        "removed_edges": _edge_records(old_edges - new_edges),
        "downstream_tasks": sorted(downstream),
        "baseline_plan": old_plan,
        "candidate_plan": new_plan,
    }


def _load_revision(path: Path, label: str) -> object:
    try:
        return _read_workflow(path)
    except (OSError, ValueError) as error:
        raise ValueError(f"{label}: {error}") from error


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path, help="prior JSON graph or workflow registration document")
    parser.add_argument("candidate", type=Path, help="proposed JSON graph or workflow registration document")
    parser.add_argument("--fail-on-change", action="store_true", help="exit 1 when differences are found")
    args = parser.parse_args()
    try:
        result = compare_workflows(
            _load_revision(args.baseline, "baseline"), _load_revision(args.candidate, "candidate"),
        )
    except ValueError as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2))
    return int(args.fail_on_change and result["has_changes"])


if __name__ == "__main__":
    raise SystemExit(main())
