import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from agentdock.workflow_diff import compare_workflows


class WorkflowDiffTests(unittest.TestCase):
    def test_reports_direct_edits_edges_and_transitive_downstream_impact(self):
        baseline = {"tasks": [
            {"id": "seed", "output": True},
            {"id": "retired", "depends_on": ["seed"]},
            {"id": "join", "depends_on": ["retired"]},
            {"id": "publish", "depends_on": ["join"]},
            {"id": "independent"},
        ]}
        candidate = {"definition": {"tasks": [
            {"id": "seed", "output": 1},
            {"id": "replacement", "depends_on": ["seed"]},
            {"id": "join", "depends_on": ["replacement"]},
            {"id": "publish", "depends_on": ["join"]},
            {"id": "independent"},
        ]}}
        result = compare_workflows(baseline, candidate)
        self.assertEqual(result["added_tasks"], ["replacement"])
        self.assertEqual(result["removed_tasks"], ["retired"])
        self.assertEqual(result["changed_tasks"], [
            {"id": "join", "fields": ["depends_on"]},
            {"id": "seed", "fields": ["output"]},
        ])
        self.assertEqual(result["added_edges"], [
            {"task": "join", "dependency": "replacement"},
            {"task": "replacement", "dependency": "seed"},
        ])
        self.assertEqual(result["removed_edges"], [
            {"task": "join", "dependency": "retired"},
            {"task": "retired", "dependency": "seed"},
        ])
        self.assertEqual(result["downstream_tasks"], ["publish"])
        self.assertEqual(result["baseline_plan"]["critical_path"], ["seed", "retired", "join", "publish"])
        self.assertEqual(result["candidate_plan"]["critical_path"], ["seed", "replacement", "join", "publish"])

    def test_normalizes_task_order_dependencies_and_gateway_defaults(self):
        graph = {"tasks": [
            {"id": "a"}, {"id": "b"}, {"id": "c", "depends_on": ["a", "b"]},
        ]}
        revision = {"id": "flow", "version": 2, "definition": {"tasks": [
            {"id": "c", "depends_on": ["b", "a"]},
            {"id": "b", "depends_on": None, "input": None, "type": ""},
            {"id": "a", "depends_on": [], "input": {}, "type": "fixture"},
        ]}}
        result = compare_workflows(graph, revision)
        self.assertFalse(result["has_changes"])
        self.assertEqual(result["changed_tasks"], [])
        self.assertEqual(result["baseline_plan"], result["candidate_plan"])

    def test_rejects_invalid_revision_and_does_not_disclose_values(self):
        baseline = {"input_types": {"name": "string"}, "tasks": [{"id": "task"}]}
        invalid = {"tasks": [{"id": "task", "depends_on": ["missing"]}]}
        with self.assertRaisesRegex(ValueError, "candidate:.*missing dependency"):
            compare_workflows(baseline, invalid)
        candidate = {"input_types": {"name": "number"}, "tasks": [{"id": "task", "output": "private"}]}
        result = compare_workflows(baseline, candidate)
        self.assertTrue(result["has_changes"])
        self.assertEqual(result["changed_workflow_fields"], ["input_types"])
        self.assertNotIn("private", json.dumps(result))

    def test_cli_change_gate_and_duplicate_json_validation(self):
        with tempfile.TemporaryDirectory() as directory:
            baseline = Path(directory) / "baseline.json"
            candidate = Path(directory) / "candidate.json"
            baseline.write_text('{"tasks":[{"id":"same"}]}', encoding="utf-8")
            candidate.write_text('{"tasks":[{"id":"new"}]}', encoding="utf-8")
            command = [sys.executable, "-B", "-m", "agentdock.workflow_diff", str(baseline), str(candidate)]
            report = subprocess.run(command, capture_output=True, text=True, check=True)
            self.assertTrue(json.loads(report.stdout)["has_changes"])
            gated = subprocess.run([*command, "--fail-on-change"], capture_output=True, text=True)
            self.assertEqual(gated.returncode, 1)
            self.assertEqual(gated.stdout, report.stdout)
            candidate.write_text('{"tasks":[{"id":"a","id":"b"}]}', encoding="utf-8")
            invalid = subprocess.run(command, capture_output=True, text=True)
            self.assertEqual(invalid.returncode, 2)
            self.assertIn("candidate:", invalid.stderr)
            self.assertIn("duplicate object key", invalid.stderr)
