"""Preview dependency waves for an AgentDock workflow JSON file."""

import argparse
import json
import re
from graphlib import CycleError, TopologicalSorter
from pathlib import Path

from .workflow_client import MAX_REQUEST_BYTES

_MAX_TASKS = 128
_TASK_ID = re.compile(r"[a-z][a-z0-9_-]{0,63}")


def _dependencies(document: object) -> dict[str, list[str]]:
    if isinstance(document, dict) and "definition" in document:
        document = document["definition"]
    if not isinstance(document, dict):
        raise ValueError("workflow definition must be a JSON object")
    tasks = document.get("tasks")
    if not isinstance(tasks, list) or not 1 <= len(tasks) <= _MAX_TASKS:
        raise ValueError(f"workflow requires between 1 and {_MAX_TASKS} tasks")

    dependencies = {}
    for task in tasks:
        if not isinstance(task, dict):
            raise ValueError("each task must be a JSON object")
        task_id = task.get("id")
        if not isinstance(task_id, str) or not _TASK_ID.fullmatch(task_id):
            raise ValueError(f"invalid task ID {task_id!r}")
        if task_id in dependencies:
            raise ValueError(f"duplicate task ID {task_id!r}")

        parents = task.get("depends_on")
        if parents is None:
            parents = []
        if not isinstance(parents, list) or not all(isinstance(parent, str) for parent in parents):
            raise ValueError(f"task {task_id!r} depends_on must be an array of task IDs")
        if len(parents) != len(set(parents)):
            raise ValueError(f"task {task_id!r} has a repeated dependency")
        dependencies[task_id] = parents

    for task_id, parents in dependencies.items():
        for parent in parents:
            if parent not in dependencies:
                raise ValueError(f"task {task_id!r} has missing dependency {parent!r}")
    return dependencies


def _path_order(path: tuple[str, ...]) -> tuple[int, tuple[str, ...]]:
    return -len(path), path


def plan_workflow(document: object) -> dict:
    """Return the earliest dependency waves and a longest chain, by task count.

    Validate the graph structure. The gateway also validates conditions,
    input references, and task payloads when registering the workflow.
    """
    dependencies = _dependencies(document)
    sorter = TopologicalSorter(dependencies)
    try:
        sorter.prepare()
    except CycleError as error:
        cycle = " -> ".join(error.args[1])
        raise ValueError(f"workflow has a dependency cycle: {cycle}") from error

    waves = []
    longest_paths = {}
    while sorter.is_active():
        wave = sorted(sorter.get_ready())
        waves.append(wave)
        for task_id in wave:
            parent_path = min(
                (longest_paths[parent] for parent in dependencies[task_id]),
                key=_path_order,
                default=(),
            )
            longest_paths[task_id] = (*parent_path, task_id)
        sorter.done(*wave)

    return {
        "task_count": len(dependencies),
        "waves": waves,
        "critical_path": list(min(longest_paths.values(), key=_path_order)),
    }


def _unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate object key {key!r}")
        result[key] = value
    return result


def _read_workflow(source: Path) -> object:
    with source.open("rb") as stream:
        contents = stream.read(MAX_REQUEST_BYTES + 1)
    if len(contents) > MAX_REQUEST_BYTES:
        raise ValueError(f"workflow JSON must be at most {MAX_REQUEST_BYTES} bytes")
    try:
        return json.loads(contents.decode("utf-8"), object_pairs_hook=_unique_object)
    except (ValueError, RecursionError) as error:
        raise ValueError(f"invalid workflow JSON: {error}") from error


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("workflow", type=Path, help="JSON graph or workflow registration document")
    args = parser.parse_args()
    try:
        result = plan_workflow(_read_workflow(args.workflow))
    except (OSError, ValueError) as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
