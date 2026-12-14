# Execution storage

Migration 0002 adds tenant-scoped workflow versions, runs, tasks, attempts,
and events. Existing volumes retain the migration ledger and advance on
startup. Fresh volumes run the same migration history.

Back up PostgreSQL before upgrading a populated instance. Stop writes and
take a logical dump with `pg_dump -Fc`. Keep the dump and previous
application version together. An error during migration rolls back its SQL
and ledger entry. Correct the underlying issue and retry. After a successful
migration, restoring a pre-upgrade backup into a separate database provides
a rollback path. Confirm the restored data before switching the application
back. Keep applied SQL files immutable.

The run API uses the server's local tenant. Register a workflow definition
with `POST /v1/workflows`, submit an object of inputs with
`POST /v1/workflows/{id}/runs`, and read the resulting run with
`GET /v1/runs/{id}`. Submission requires an `Idempotency-Key` scoped to the
tenant and workflow. A repeated request returns the same run. Reusing the key
with changed inputs returns a conflict. New versions compile and store a SHA-256 definition hash. Run submission
pins the requested version and creates the DAG in the same transaction.
Existing opaque versions from older databases retain their original
record-only behavior. See [workflow graphs](workflow-graphs.md) for the
fixture execution model.

The internal transition operation validates the transition and compares the
stored task state and version. It locks the parent run before allocating an
event sequence. An event insert failure rolls back the task mutation. The
operation uses a short-lived PostgreSQL client process. Worker leases and
fencing will extend the same transactional write path.
