"""Evaluate a JSON fixture workflow offline without gateway or worker side effects."""

import argparse
import io
import json
import math
import re
from pathlib import Path

from .workflow_plan import _read_workflow, plan_workflow

_ID = re.compile(r"[a-z][a-z0-9_-]{0,63}")
_REFERENCE = re.compile(
    r"\$\{(?:inputs\.([a-z][a-z0-9_-]{0,63})|tasks\.([a-z][a-z0-9_-]{0,63})\.output)\}"
)
_TYPES = {"array", "boolean", "integer", "null", "number", "object", "string"}
_TASK_FIELDS = {"id", "type", "depends_on", "input", "output", "output_type", "condition"}
_MAX_REPORT_BYTES = 1 << 20


def _value_type(value):
    if value is None:
        return "null"
    if type(value) is bool:
        return "boolean"
    if isinstance(value, str):
        return "string"
    if isinstance(value, dict):
        return "object"
    if isinstance(value, list):
        return "array"
    if type(value) is int:
        return "integer"
    if type(value) is float and math.isfinite(value):
        return "integer" if value.is_integer() else "number"
    raise ValueError("expected a finite JSON value")


def _type_matches(expected, actual):
    return expected == actual or expected == "number" and actual == "integer"


def _output_type(task):
    if task.get("output_type"):
        return task["output_type"]
    if "output" not in task:
        return "object"
    output = task["output"]
    if isinstance(output, str) and "${" in output:
        return None
    return _value_type(output)


def _reference_type(value, task, declarations, tasks):
    match = _REFERENCE.fullmatch(value)
    if match is None:
        raise ValueError(f"unsupported reference {value!r}")
    parameter, dependency = match.groups()
    if parameter is not None:
        if parameter not in declarations:
            raise ValueError(f"input {parameter!r} is not declared")
        return declarations[parameter]
    if dependency not in (task.get("depends_on") or []):
        raise ValueError(f"task {dependency!r} is not a direct dependency")
    return _output_type(tasks[dependency])


def _check_value(value, task, declarations, tasks):
    kind = _value_type(value)
    if kind == "string" and "${" in value:
        return _reference_type(value, task, declarations, tasks)
    if kind in {"array", "object"}:
        children = value if kind == "array" else value.values()
        for child in children:
            _check_value(child, task, declarations, tasks)
    return kind


def _task_input(task):
    inputs = task.get("input")
    if inputs is None:
        return {}
    if not isinstance(inputs, dict):
        raise ValueError("fixture input must be a JSON object")
    return inputs


def _check_task(task, declarations, tasks):
    if task.keys() - _TASK_FIELDS:
        raise ValueError("unknown fixture task field")
    if task.get("type") not in (None, "", "fixture"):
        raise ValueError("unsupported task type")
    _check_value(_task_input(task), task, declarations, tasks)
    output_type = _check_value(task.get("output", {}), task, declarations, tasks)
    declared_output = task.get("output_type")
    if declared_output not in (None, "") and (
        not isinstance(declared_output, str) or declared_output not in _TYPES
        or not _type_matches(declared_output, output_type)
    ):
        raise ValueError("fixture output does not match output_type")
    if "condition" not in task:
        return
    condition = task["condition"]
    if type(condition) is bool:
        return
    if isinstance(condition, str) and _reference_type(condition, task, declarations, tasks) == "boolean":
        return
    raise ValueError("condition must be a boolean or a whole boolean reference")


def _resolve(value, inputs, outputs):
    if isinstance(value, str) and (match := _REFERENCE.fullmatch(value)):
        parameter, dependency = match.groups()
        return inputs[parameter] if parameter is not None else outputs[dependency]
    if isinstance(value, dict):
        return {key: _resolve(child, inputs, outputs) for key, child in value.items()}
    if isinstance(value, list):
        return [_resolve(child, inputs, outputs) for child in value]
    return value


def run_fixture(document: object, inputs: dict | None = None) -> dict:
    """Resolve fixture inputs, conditions, and outputs in deterministic dependency order."""
    plan = plan_workflow(document)
    graph = document.get("definition", document)
    declarations = graph.get("input_types")
    if declarations is None:
        declarations = {}
    if not isinstance(declarations, dict):
        raise ValueError("input_types must be a JSON object")
    if inputs is None:
        inputs = {}
    if not isinstance(inputs, dict):
        raise ValueError("workflow inputs must be a JSON object")
    for name, kind in declarations.items():
        if (not isinstance(name, str) or not _ID.fullmatch(name)
                or not isinstance(kind, str) or kind not in _TYPES):
            raise ValueError(f"invalid type declaration for input {name!r}")
        if name not in inputs or not _type_matches(kind, _value_type(inputs[name])):
            raise ValueError(f"expected workflow input {name!r} of type {kind}")

    tasks = {task["id"]: task for task in graph["tasks"]}
    for task_id, task in tasks.items():
        try:
            _check_task(task, declarations, tasks)
        except ValueError as error:
            raise ValueError(f"task {task_id!r}: {error}") from error

    outputs = {}
    report = []
    for wave in plan["waves"]:
        for task_id in wave:
            task = tasks[task_id]
            skipped = _resolve(task.get("condition", True), inputs, outputs) is not True
            resolved_input = output = None
            if not skipped:
                resolved_input = _resolve(_task_input(task), inputs, outputs)
                output = _resolve(task["output"], inputs, outputs) if "output" in task else resolved_input
            outputs[task_id] = output
            report.append({"id": task_id, "input": resolved_input, "output": output, "skipped": skipped})
    return {"tasks": report}


def _encode_report(report):
    # Resolved references share objects. Encode incrementally to stop repeated
    # references from expanding into an unbounded output payload.
    target = io.StringIO()
    size = 0
    for chunk in json.JSONEncoder(ensure_ascii=True, allow_nan=False, separators=(",", ":")).iterencode(report):
        size += len(chunk)
        if size > _MAX_REPORT_BYTES:
            raise ValueError(f"fixture report exceeds {_MAX_REPORT_BYTES} bytes")
        target.write(chunk)
    return target.getvalue()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("workflow", type=Path, help="JSON fixture graph or workflow registration document")
    parser.add_argument("--inputs", type=Path, help="JSON object containing workflow inputs")
    args = parser.parse_args()
    try:
        inputs = _read_workflow(args.inputs) if args.inputs is not None else {}
        if not isinstance(inputs, dict):
            raise ValueError("workflow inputs must be a JSON object")
        report = _encode_report(run_fixture(_read_workflow(args.workflow), inputs))
    except (OSError, ValueError, RecursionError) as error:
        parser.error(str(error))
    print(report)


if __name__ == "__main__":
    main()
