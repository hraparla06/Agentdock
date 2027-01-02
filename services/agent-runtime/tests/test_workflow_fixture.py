import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from agentdock.workflow_fixture import run_fixture


class WorkflowFixtureTests(unittest.TestCase):
    def test_resolves_refs_and_passes_null_from_skipped_tasks(self):
        fixture = {"definition": {
            "input_types": {"enabled": "boolean", "seed": "integer"},
            "tasks": [
                {"id": "join", "depends_on": ["live", "skipped"], "input": {
                    "nested": ["${tasks.skipped.output}", {"value": "${tasks.live.output}"}],
                }},
                {"id": "skipped", "condition": "${inputs.enabled}", "output": "ignored"},
                {"id": "live", "output": "${inputs.seed}", "output_type": "number"},
            ],
        }}
        report = run_fixture(fixture, {"seed": 12, "enabled": False})
        self.assertEqual(report["tasks"], [
            {"id": "live", "skipped": False, "input": {}, "output": 12},
            {"id": "skipped", "skipped": True, "input": None, "output": None},
            {"id": "join", "skipped": False,
             "input": {"nested": [None, {"value": 12}]},
             "output": {"nested": [None, {"value": 12}]}},
        ])

    def test_boolean_dependency_condition_and_explicit_null_output(self):
        graph = {"tasks": [
            {"id": "start", "output": True},
            {"id": "next", "depends_on": ["start"], "condition": "${tasks.start.output}",
             "input": {"present": True}, "output": None, "output_type": "null"},
        ]}
        self.assertEqual(run_fixture(graph)["tasks"][1], {
            "id": "next", "skipped": False, "input": {"present": True}, "output": None,
        })

    def test_rejects_non_fixture_and_invalid_reference_even_when_skipped(self):
        cases = [
            ({"type": "shell"}, "unsupported task type"),
            ({"condition": False, "output": "${tasks.other.output}"}, "direct dependency"),
            ({"output": "prefix ${inputs.foo}"}, "unsupported reference"),
            ({"output": "${inputs.missing}"}, "not declared"),
            ({"condition": "${inputs.count}"}, "boolean"),
            ({"output": True, "output_type": "number"}, "output_type"),
        ]
        for task, error in cases:
            with self.subTest(task=task), self.assertRaisesRegex(ValueError, error):
                run_fixture({"input_types": {"count": "integer"}, "tasks": [
                    {"id": "other"}, {"id": "a", **task},
                ]}, {"count": 1.0})

    def test_declared_inputs_must_be_present_and_match_types(self):
        graph = {"input_types": {"count": "integer", "optional": "null"}, "tasks": [{"id": "a"}]}
        for inputs in ({"count": 3}, {"count": True, "optional": None}, {"count": 3.2, "optional": None}):
            with self.subTest(inputs=inputs), self.assertRaisesRegex(ValueError, "input"):
                run_fixture(graph, inputs)
        self.assertEqual(run_fixture(graph, {"count": 1.0, "optional": None, "extra": "ok"})["tasks"][0]["output"], {})

    def test_cli_rejects_exponentially_expanded_output_without_partial_json(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "expansion.json"
            tasks = [{"id": "task0", "output": "abc"}]
            for number in range(1, 24):
                previous = f"task{number - 1}"
                reference = "${tasks." + previous + ".output}"
                tasks.append({"id": f"task{number}", "depends_on": [previous], "output": [reference, reference]})
            path.write_text(json.dumps({"tasks": tasks}), encoding="utf-8")
            result = subprocess.run(
                [sys.executable, "-B", "-m", "agentdock.workflow_fixture", str(path)],
                capture_output=True, text=True, timeout=5, check=False,
            )
        self.assertEqual(result.returncode, 2)
        self.assertEqual(result.stdout, "")
        self.assertIn("report exceeds", result.stderr)


if __name__ == "__main__":
    unittest.main()
