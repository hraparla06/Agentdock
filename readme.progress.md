# AgentDock

AgentDock is a local-first platform for durable agent workflows. The current
development foundation provides a Go gateway, PostgreSQL migrations, and
database-aware health checks, durable workflow run records, and fenced worker leases, and durable fixture workflow graphs. The [target architecture and execution flows](docs/diagrams/target-architecture.md)
describe the planned workflow engine, scheduler, and agent runtime.

## Current architecture

```mermaid
flowchart LR
    Client["Local client"] -->|"GET /healthz or /readyz"| Gateway["Go gateway"]
    Gateway -->|"Readiness query"| PostgreSQL["PostgreSQL"]
    Migration["Migration job"] -->|"Transactional SQL and checksum ledger"| PostgreSQL
    Workers["Fixture worker replicas"] -->|"Claims and fenced updates"| PostgreSQL
    Coordinator["Local gRPC coordinator"] -->|"Worker lease operations"| PostgreSQL
```

The migration runner serializes concurrent invocations with a PostgreSQL
advisory lock. It applies migrations and records their checksums in a single
transaction. Readiness checks the database with a deadline. Liveness checks
the HTTP process independently.

## Run locally

Docker with Compose v2 and a running daemon is required for the core stack.
Local compilation and unit tests use Go 1.27.4 and Make.

```sh
make up
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
make down
```

Set `AGENTDOCK_HTTP_PORT` in the environment or copy `.env.example` to
`.env` to change the loopback port. Compose retains the database volume
across starts. The core stack uses local development database credentials
and requires no model downloads or service accounts.

```sh
make ci   # Validate Compose, build Go, and run vet and unit tests
make demo # Run a fixture DAG and exercise PostgreSQL loss and recovery
make demo-recovery # Exercise checkpoints, timers, retries, and cancellation
```

See [execution storage](docs/operations/execution-storage.md) for the local run API, migration, and recovery details. See [worker leases](docs/operations/worker-leases.md) for the coordinator and fixture replicas.

See the [development specification](docs/superpowers/specs/development-foundation.md),
[topology decision](docs/adr/0001-local-development-topology.md), and
[implementation plan](docs/superpowers/plans/2026-12-13-development-foundation.md).
See the [benchmark methodology](docs/benchmarks/methodology.md) for the planned broker comparison.

See [execution recovery](docs/operations/execution-recovery.md) for checkpoint replay, retry budgets, timers, and cancellation.
