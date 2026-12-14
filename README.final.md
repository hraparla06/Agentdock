# AgentDock

**Run durable AI workflows on your own infrastructure.**

AgentDock is a local-first platform for building, scheduling, and operating AI agents. Define a workflow as a graph, run independent steps in parallel, and inspect each run from the React dashboard, Go CLI, or Python SDK. Workflows can use local models, search stored knowledge, run browser or code tasks in isolated workers, and request approval before an external action.

[Quick start](#quick-start) · [Architecture](#architecture) · [Reliability and security](#reliability-and-security) · [Development](#development)

## What you can build

| Use case | How it works |
| --- | --- |
| Scheduled research brief | A schedule starts research and analysis agents, joins their outputs, and stores the finished report as an artifact. |
| Engineering investigation | A workflow runs log analysis and isolated code checks in parallel, then collects their findings for review. |
| Approval-gated automation | An agent prepares an API action and pauses for approval. On resume, the tool gateway revalidates the proposed action before invoking the provider. |

The workflow engine manages dependencies, task state, retries, timers, and cancellation. Workers can resume eligible tasks from committed checkpoints. Models and integrations plug in through gateways, with a deterministic fixture path that runs without API keys or model downloads.

## Quick start

Install Docker with Compose v2 and Make. Start the core stack from the repository root.

```sh
git clone https://github.com/hraparla06/Agentdock.git
cd Agentdock
make up
curl -fsS http://127.0.0.1:8080/readyz
```

Run the fixture workflow to see parallel branches converge and the completed run survive a PostgreSQL restart.

```sh
make demo
```

To submit the same workflow through the API, register the example definition and start the fixture workers.

```sh
curl -fsS -H 'Content-Type: application/json' \
  --data-binary @examples/fixture-diamond.json \
  http://127.0.0.1:8080/v1/workflows

docker compose --profile core --profile workers up -d --scale fixture-worker=2 fixture-worker

curl -fsS -H 'Content-Type: application/json' -H 'Idempotency-Key: diamond-1' \
  --data '{"workflow_version":1,"inputs":{}}' \
  http://127.0.0.1:8080/v1/workflows/smoke/runs
```

Inspect the returned run ID at `GET /v1/runs/{id}`. Reusing the same idempotency key and request returns the same run. To stop the local stack, run `docker compose --profile core --profile workers down`.

## Architecture

The diagrams show logical components. Several Go components can share a process. PostgreSQL holds authoritative execution state, and the event transport carries wake-up notifications.

### Application, API, and workflow control plane

```mermaid
flowchart TB
    subgraph Clients["Client interfaces"]
        UI["React dashboard"]
        CLI["Go CLI"]
        SDK["Python SDK"]
    end
    subgraph Entry["Request entry"]
        API["Go API gateway<br/>REST and SSE"]
        Identity["Identity and tenant scope<br/>Local mode or OIDC"]
        Triggers["Trigger processor<br/>Cron, webhooks, and conditions"]
    end
    subgraph Control["Go control plane"]
        Registry["Agent and workflow registry<br/>Immutable versions"]
        Engine["Workflow engine<br/>DAG compiler, task states, and joins"]
        Scheduler["Scheduler and coordinator<br/>Queues, quotas, leases, and fencing"]
        Recovery["Recovery and timers<br/>Retries, wake times, and cancellation"]
    end
    DB[("PostgreSQL<br/>Versions, runs, tasks, attempts,<br/>checkpoints, events, and outbox")]

    UI --> API
    CLI --> API
    SDK --> API
    API -->|"Resolves user and tenant"| Identity
    API -->|"Registers definitions"| Registry
    API -->|"Submits, inspects, or cancels runs"| Engine
    Triggers -->|"Submits triggered runs"| Engine
    Registry -->|"Supplies pinned definition"| Engine
    Engine -->|"Creates run and task graph atomically"| DB
    Engine -->|"Releases eligible tasks"| Scheduler
    Scheduler -->|"Reserves capacity and grants leases"| DB
    Recovery -->|"Reaps leases and wakes due tasks"| Scheduler
    DB -->|"Supplies persisted progress events"| API
```

### Workers, agent runtime, and integrations

```mermaid
flowchart TB
    DB[("PostgreSQL execution store")]
    Relay["Outbox relay"]
    Transport["Event transport<br/>PostgreSQL, NATS JetStream, or Kafka"]
    Coordinator["Go worker coordinator"]
    Supervisor["Trusted worker supervisor"]
    Agent["Python agent runtime<br/>Plan, act, observe, and checkpoint"]
    Delegation["Delegation and peer messaging"]
    Models["Model gateway"]
    Memory["Memory and retrieval service"]
    Tools["Tool gateway"]
    LocalModels["Ollama or llama.cpp<br/>Fixture model and optional remote adapters"]
    VectorStore[("PostgreSQL and pgvector")]
    Sandboxes["Browser and code sandbox workers"]
    Integrations["Authorized MCP, OAuth, REST, and local tools"]
    Artifacts["Artifact service<br/>Scoped filesystem or object storage"]

    DB -->|"Supplies committed outbox entries"| Relay
    Relay -->|"Publishes wake-up events"| Transport
    Transport -.->|"Notifies workers"| Supervisor
    Supervisor <-->|"gRPC claims, renewals, and fenced commits"| Coordinator
    Coordinator <-->|"Reads and writes execution state"| DB
    Supervisor -->|"Runs task with lease and checkpoint"| Agent
    Agent -->|"Requests structured model decisions"| Models
    Agent -->|"Reads or writes scoped memory"| Memory
    Agent -->|"Proposes a tool action"| Tools
    Agent -->|"Delegates work or sends peer messages"| Delegation
    Delegation -->|"Persists child work and messages"| Coordinator
    Models --> LocalModels
    Memory --> VectorStore
    Tools -->|"Dispatches approved browser or code work"| Sandboxes
    Tools -->|"Calls authorized connectors"| Integrations
    Agent -->|"Stores reports and outputs"| Artifacts
    Sandboxes -->|"Returns scoped artifacts"| Artifacts
```

### Policy, approval, and external call recovery

```mermaid
flowchart TB
    Action["Agent proposes an action"]
    Policy["Policy engine<br/>Checks tenant, lease, capability, and budget"]
    Approval{"Human approval required?"}
    Review["Approval queue<br/>Persist exact action and pause the task"]
    Ledger[("Operation ledger<br/>Reserve stable ID and persist intent")]
    Gateway["Tool gateway calls the provider"]
    Outcome{"Provider outcome known?"}
    Result["Persist outcome and fenced checkpoint"]
    Verify{"Can the gateway verify or retry safely?"}
    Reconcile["Needs reconciliation<br/>Pause for review"]

    Action --> Policy
    Policy -->|"Allowed"| Approval
    Policy -->|"Denied"| Denial["Reject action and record audit event"]
    Approval -->|"Yes"| Review
    Review -->|"Approved and revalidated"| Ledger
    Approval -->|"No"| Ledger
    Ledger --> Gateway
    Gateway --> Outcome
    Outcome -->|"Yes"| Result
    Outcome -->|"Uncertain"| Verify
    Verify -->|"Safe to retry with the same operation ID"| Gateway
    Verify -->|"Provider outcome verified"| Result
    Verify -->|"Outcome still uncertain"| Reconcile
```

## Reliability and security

| Mechanism | Guarantee |
| --- | --- |
| Version-pinned DAGs | Each run uses a fixed definition. A join becomes runnable after its required prerequisites succeed. |
| Leases and fencing | A worker commits with the current attempt, version, and fence. Expired or stale tokens are rejected. |
| Checkpoints and recovery | A replacement worker can resume eligible work from committed progress. Wake times and retry state survive restarts. |
| Transactional outbox | State updates and their events commit together. A relay delivers notifications from the outbox. |
| Operation ledger | Connectors record intent before an external call. Uncertain outcomes require provider verification, a safe retry, or reconciliation. |
| Tenant and capability boundaries | Identity scopes requests. Tool policies, approvals, and sandbox isolation constrain what workers can do. |

Local mode binds to loopback. Server deployments use OIDC and tenant-scoped authorization. The trusted supervisor holds worker credentials. Browser and code payloads run in isolated environments with scoped access.

## Technology stack

| Layer | Technology |
| --- | --- |
| Control plane and worker coordination | Go, REST/OpenAPI, SSE, gRPC/Protobuf |
| Agent runtime and integrations | Python, MCP, OAuth, Playwright |
| Dashboard | TypeScript, React, Vite |
| Durable state and retrieval | PostgreSQL, full-text search, pgvector |
| Models | Ollama, llama.cpp, deterministic fixtures, optional remote adapters |
| Deployment and observability | Docker Compose, Kubernetes, OpenTelemetry, Prometheus, Grafana |

## Development

Local Go builds use the version pinned in [go.work](go.work). The live tests require a running Docker daemon.

```sh
make ci              # Build, vet, unit tests, and Compose validation
make test-race       # Run Go tests with the race detector
make test-e2e        # Run the PostgreSQL and fixture worker suite
make demo-recovery   # Exercise checkpoint, retry, timer, and cancellation paths
```

| Path | Contents |
| --- | --- |
| [`services/gateway/`](services/gateway/) | HTTP API, workflow compilation, PostgreSQL access, and worker coordination |
| [`services/agent-runtime/`](services/agent-runtime/) | Python agent runtime |
| [`packages/protocol/`](packages/protocol/) | OpenAPI and Protobuf contracts |
| [`migrations/`](migrations/) | Versioned PostgreSQL schema and functions |
| [`examples/`](examples/) | Runnable workflow definitions |
| [`docs/`](docs/) | Architecture decisions, operations, and benchmark methodology |

## Benchmarks and operations

The broker benchmark compares PostgreSQL-only delivery, NATS JetStream, and Kafka under equivalent workloads. The [benchmark methodology](docs/benchmarks/methodology.md) defines the measurements, including throughput, queue latency, and resource usage.

- [Target architecture and execution flows](docs/diagrams/target-architecture.md)
- [Workflow graphs](docs/operations/workflow-graphs.md)
- [Worker leases](docs/operations/worker-leases.md)
- [Execution recovery](docs/operations/execution-recovery.md)
- [Security](SECURITY.md)
