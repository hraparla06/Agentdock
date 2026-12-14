# AgentDock

AgentDock runs AI workflows on your own machine. Define which tasks can run in parallel and which need to wait for another task. Workers can pick up eligible work from a saved checkpoint after a crash.

[Run the demo](#run-the-demo) · [How it works](#how-it-works) · [Architecture](#architecture) · [Development](#development) · [Build progress](readme.progress.md)

AgentDock is in active development. The local demo runs a four-task workflow against PostgreSQL. The detailed diagrams show the full design, including the planned dashboard, model adapters, and tool integrations.

## Run the demo

You’ll need Docker with Compose v2 and Make.

```sh
git clone https://github.com/hraparla06/Agentdock.git
cd Agentdock
make demo
```

The demo starts PostgreSQL and two fixture workers. The first task fans out into two branches, and a fourth task waits for both to finish. The demo then restarts PostgreSQL and checks that the completed run is still there. It needs no model downloads or API keys.

To keep the local stack running, use `make up`. See the [workflow guide](docs/operations/workflow-graphs.md) for a runnable API example.

## How it works

1. **Submit a workflow.** The engine pins the definition version and saves the task graph in one PostgreSQL transaction. Replaying the same request with the same idempotency key returns the original run.
2. **Claim and run tasks.** Workers claim eligible tasks under a time-limited lease. Each claim gets a new fencing token, so an old worker can’t commit a result after losing its lease.
3. **Save progress and release dependencies.** Committing a result makes dependent tasks eligible. A replacement worker can resume replay-safe work from the last committed checkpoint.

For workflows that call external tools, the design records intent before contacting a provider. If a call’s outcome is uncertain, the tool gateway checks whether the provider can verify it or whether the action needs review.

## Architecture

PostgreSQL owns run state, checkpoints, and leases. Event notifications wake workers. The Go coordinator grants leases and accepts results. The planned Python runtime handles agent execution, and the planned React dashboard displays runs and approvals.

<details>
<summary>Clients, API, and workflow engine</summary>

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

</details>

<details>
<summary>Workers, models, and tools</summary>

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

</details>

<details>
<summary>Approvals and external actions</summary>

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

</details>

See the [full architecture and execution flows](docs/diagrams/target-architecture.md) for recovery, delegation, and service boundaries.

## Development

| Command | What it runs |
| --- | --- |
| `make ci` | Compose validation, Go build, vet, and unit tests |
| `make test-race` | Go tests with the race detector |
| `make test-e2e` | Live PostgreSQL tests and the fixture workflow |
| `make demo-recovery` | Recovery checks for checkpoints, retries, timers, and cancellation |

Start with [gateway code](services/gateway/), [protocol contracts](packages/protocol/), or [database migrations](migrations/). The operations docs cover [workflow graphs](docs/operations/workflow-graphs.md), [worker leases](docs/operations/worker-leases.md), and [execution recovery](docs/operations/execution-recovery.md). See [security](SECURITY.md) for deployment boundaries.
