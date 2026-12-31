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
external actions.

## Local document research

Register a research workflow through the same API. For example, send this
body to `POST /v1/workflows`:

```json
{
  "id": "lease-research",
  "version": 1,
  "definition": {
    "tasks": [
      {"id": "brief", "type": "research", "input": {"query": "worker checkpoints", "limit": 3}}
    ]
  }
}
```

Submit a run with `POST /v1/workflows/lease-research/runs` and inspect
its output with `GET /v1/runs/{id}`. The task accepts a literal query,
an optional result limit from 1 to 20, and optional `context_lines`
from 0 to 3. A research task runs as the only task in its workflow.
The worker reads files selected by its operator and returns their excerpts
with source paths and line ranges.

Provision the worker with a tenant-bound workload identity that grants
`local-research`. Give the worker only sources that submitters in its
tenant may read. Run this workflow on a trusted local gateway. Anyone
who can submit local workflows can request excerpts from those sources. It reads its credential from `AGENTDOCK_WORKER_TOKEN`
and connects to the loopback coordinator. Run
`python3 -m agentdock.research_runner --worker-id WORKER_ID /path/to/notes.md`
with the agent runtime and generated Python coordinator messages on
`PYTHONPATH`. See the [worker guide](worker-leases.md) for the coordinator
and credential setup.

Run `sh scripts/test-research-worker.sh` with Docker Compose to exercise
registration, submission, and checkpoint completion in an isolated stack.
