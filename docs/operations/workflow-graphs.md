# Workflow graphs

Register an immutable definition with `POST /v1/workflows`. Use an embedded
JSON object or a string containing the supported YAML block syntax. The
response includes its version and SHA-256 definition hash. Register another
version under the same workflow ID and submit runs with an explicit version.
A run always references the version with which it was created.

```sh
make up
curl -fsS -H 'Content-Type: application/json' \
  --data-binary @examples/fixture-diamond.json http://127.0.0.1:8080/v1/workflows
curl -fsS -H 'Content-Type: application/json' -H 'Idempotency-Key: diamond' \
  --data '{"workflow_version":1,"inputs":{}}' \
  http://127.0.0.1:8080/v1/workflows/smoke/runs
docker compose --profile core --profile workers up -d --scale fixture-worker=2 fixture-worker
```

Inspect the returned run ID with `GET /v1/runs/{id}`. The example fans out
into two branches and converges at a join. Work progresses only after its
dependencies succeed. Failure blocks descendants while unrelated branches
finish. A successful branch releases each outgoing edge exactly once under
the same run lock used to fence worker completions.

Fixture tasks can resolve whole values from local inputs or direct
dependency outputs. Conditions accept boolean literals or typed boolean
references. A false or missing condition value marks the fixture as skipped
and supplies JSON null to downstream references. Fixtures perform no
external actions. The definition language accepts only fixture tasks in
this slice.

## Run workflows from Python

Start the gateway and fixture workers as shown above. The Python client uses
the local HTTP API and requires no third-party packages.

```sh
PYTHONPATH=services/agent-runtime/src python3 - <<'PY'
import json
from pathlib import Path
from uuid import uuid4

from agentdock.workflow_client import WorkflowClient

fixture = json.loads(Path("examples/fixture-diamond.json").read_text())
client = WorkflowClient()
client.register_workflow("python-diamond", fixture["definition"])
run = client.submit_run(
    "python-diamond", version=1, inputs={}, idempotency_key=uuid4().hex,
)
result = client.wait_for_run(run["id"], timeout=30)
print(result["state"])
PY
```

Keep the idempotency key when retrying the same submission. Save the run ID
to inspect it later with `get_run` or request cancellation with `cancel_run`.
If polling times out, the run ID is available on the `WorkflowTimeout` exception
and the run can still be inspected.

### Use the command line

The Python CLI wraps the same local API. Register a fixture, supply a stable
idempotency key for the submission, then use the returned run ID to wait for
completion.

```sh
export PYTHONPATH=services/agent-runtime/src
python3 -m agentdock.workflow_cli register examples/fixture-diamond.json
python3 -m agentdock.workflow_cli submit smoke --version 1 --idempotency-key diamond-cli
python3 -m agentdock.workflow_cli wait RUN_ID --timeout 30
```

Use `inspect RUN_ID` to retrieve the current state without waiting or
`cancel RUN_ID` to request cancellation. The CLI prints JSON on standard output.

### Preview dependency waves offline

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.workflow_plan examples/fixture-diamond.json
```

The planner accepts a JSON registration file or a bare workflow graph. It
reports which tasks can become eligible together and shows one longest
dependency chain by task count. The gateway validates conditions and task
payloads when the workflow is registered.

### Submit a batch from a manifest

Save a JSON manifest such as `runs.json`. Register each referenced workflow
version before submitting its runs.

```json
{
  "schema_version": 1,
  "runs": [
    {
      "workflow_id": "smoke",
      "workflow_version": 1,
      "idempotency_key": "diamond-batch-1",
      "inputs": {}
    }
  ]
}
```

```sh
export PYTHONPATH=services/agent-runtime/src
python3 -m agentdock.workflow_batch --validate-only runs.json
python3 -m agentdock.workflow_batch runs.json
```

The batch validates every entry before submitting any run. The report includes
the result of each submission and the command exits with status 1 if any
submission fails. Re-run the same manifest to reuse its idempotency keys.

### Compare workflow revisions before registering

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.workflow_diff baseline.json candidate.json
```

The comparison reports task and dependency changes, downstream tasks that
could be affected, and the execution waves for both revisions. It compares
graph contents and ignores registration metadata such as the version number.
Use `--fail-on-change` to return status 1 when the graphs differ.

### Run fixture graphs locally

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.workflow_fixture examples/fixture-diamond.json
```

The fixture runner evaluates dependency outputs and conditions in a JSON
workflow without starting the gateway. Supply workflow inputs in a JSON
object file with `--inputs INPUTS.json`.
