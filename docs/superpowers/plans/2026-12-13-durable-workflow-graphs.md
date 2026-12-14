# Durable workflow graphs

- [ ] Write compiler tests for cycles, unknown edges, reference types, and
  equivalent JSON/YAML digests. Integrate the compiler with version registration.
- [ ] Add a version digest, graph metadata, and tenant/run-scoped edges in
  `0005_workflow_definitions.sql`. Keep prior opaque definitions readable.
- [ ] Test the worker graph path with a live PostgreSQL diamond DAG, durable
  outputs, failed branches, version pinning, and duplicate completions.
- [ ] Add transactional submission and progression in
  `0006_workflow_execution.sql`. Reuse the run lock held by worker mutations.
- [ ] Exercise API submission and the fixture worker replicas in Compose.
  Verify unit, race, and integration checks before creating both commits.

Each run pins an immutable version. The unique submission key ensures
replays cannot create a second task graph. Edges are scoped to one tenant
and run. A terminal task releases each edge once. A failed branch leaves
unrelated work runnable. The run becomes terminal when all branches settle.
