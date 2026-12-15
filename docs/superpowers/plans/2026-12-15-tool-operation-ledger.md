# Authorized tool execution

1. Add a PostgreSQL integration test for concurrent claims, altered arguments,
   expired leases, and result replay. Add the schema and transaction functions
   in `migrations/0017_tool_operations.sql`. Lock the run before the task,
   matching checkpoint lock order. Bind operation identity to tenant, task,
   and logical step. Compare JSONB arguments in addition to their hash.
2. Add coordinator methods and worker RPC messages. Only a successful first
   claim grants permission to send the request. After a lost claim response or
   worker crash, subsequent attempts must reconcile. Allow retries only where
   the fixture's provider contract can prevent duplicate effects.
3. Add typed Python fixture tools and a durable fixture provider with lookup
   by operation ID. Exercise crashes before execution, after the provider
   commits, and after the ledger records a result. Measure tool overhead and
   record the verified evidence and remaining limitations.

## Verification

The PostgreSQL ledger integration test passed in 0.27 s in `make demo`.
The Go unit suites and all 10 Python unit tests passed. A local Docker run of
`sh scripts/test-tool-recovery.sh` verified the real Python worker, Go gRPC
coordinator, PostgreSQL ledger, and SQLite fixture provider. Each scenario
completed on the second attempt with one durable fixture effect.

| Interrupted after | Recovered attempt wall time |
| --- | ---: |
| Intent committed, before provider execution | 121.0 ms |
| Provider effect committed, before ledger result | 110.5 ms |
| Ledger result committed, before task completion | 100.2 ms |

These are single-run recovery timings covering the worker's claim, execution
or reconciliation, checkpoint, and completion calls. They exclude container
startup and lease expiry. The fixture can replay an operation ID because the
SQLite provider atomically deduplicates it. Live connector execution and
reconciliation of uncertain, non-idempotent effects remain outside this fixture.
