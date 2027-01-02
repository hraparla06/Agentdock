import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from agentdock.workflow_plan import plan_workflow


class WorkflowPlanTests(unittest.TestCase):
    def test_parallel_waves_and_stable_critical_path(self):
        tasks = [
            {"id": "join", "depends_on": ["right", "left"]},
            {"id": "right", "depends_on": ["seed"]},
            {"id": "left", "depends_on": ["seed"]},
            {"id": "seed", "depends_on": None},
            {"id": "other"},
        ]
        expected = {
            "task_count": 5,
            "waves": [["other", "seed"], ["left", "right"], ["join"]],
            "critical_path": ["seed", "left", "join"],
        }
        self.assertEqual(plan_workflow({"tasks": tasks}), expected)
        self.assertEqual(plan_workflow({"definition": {"tasks": tasks[::-1]}}), expected)

    def test_invalid_graph_shapes_and_dependencies(self):
        cases = [
            ([], "JSON object"),
            ({"definition": "tasks: []"}, "JSON object"),
            ({"tasks": []}, "between 1 and 128"),
            ({"tasks": [None]}, "task must be a JSON object"),
            ({"tasks": [{"id": "A"}]}, "invalid task ID"),
            ({"tasks": [{"id": "a"}, {"id": "a"}]}, "duplicate task ID"),
            ({"tasks": [{"id": "a", "depends_on": "b"}]}, "depends_on"),
            ({"tasks": [{"id": "a", "depends_on": [3]}]}, "depends_on"),
            ({"tasks": [{"id": "a", "depends_on": ["missing"]}]}, "missing dependency"),
            ({"tasks": [{"id": "a"}, {"id": "b", "depends_on": ["a", "a"]}]}, "repeated dependency"),
            ({"tasks": [{"id": "a", "depends_on": ["a"]}]}, "dependency cycle"),
            ({"tasks": [{"id": "a", "depends_on": ["b"]},
                        {"id": "b", "depends_on": ["a"]}]}, "dependency cycle"),
            ({"tasks": [{"id": f"task{i}"} for i in range(129)]}, "between 1 and 128"),
        ]
        for graph, message in cases:
            with self.subTest(graph=graph), self.assertRaisesRegex(ValueError, message):
                plan_workflow(graph)

    def test_cli_reads_bounded_json_and_reports_errors(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "workflow.json"
            command = [sys.executable, "-B", "-m", "agentdock.workflow_plan", str(source)]
            source.write_text('{"tasks": [{"id": "start"}]}', encoding="utf-8")
            result = subprocess.run(command, capture_output=True, text=True, check=True)
            self.assertEqual(json.loads(result.stdout)["critical_path"], ["start"])
            for contents, message in [(b"[", "invalid workflow JSON"),
                                      (b'{"tasks":[{"id":"first","id":"second"}]}', "duplicate object key"),
                                      (b" " * 32769, "32768 bytes")]:
                with self.subTest(message=message):
                    source.write_bytes(contents)
                    result = subprocess.run(command, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 2)
                    self.assertEqual(result.stdout, "")
                    self.assertIn(message, result.stderr)


if __name__ == "__main__":
    unittest.main()
