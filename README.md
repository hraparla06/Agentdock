# AgentDock

AgentDock automates recurring work with AI workflows that run on your own machine. Define the steps once, run them on demand or on a schedule, and inspect each run through the API. Independent tasks run in parallel, and workers can resume from saved checkpoints after a crash.

Use AgentDock to structure recurring jobs such as a weekly document brief. A workflow can fan out into one task per document, then start a summary task when all branches finish. Actions that require approval use a one-time grant tied to the exact tool call.

[![Play the 54-second AgentDock walkthrough](docs/gallery/agentdock-walkthrough-poster.webp)](https://cdn.jsdelivr.net/gh/hraparla06/Agentdock@88e7571d2befcea334bd80f70a7a56f56de26472/docs/gallery/agentdock-walkthrough.mp4)

[**▶ Play the product walkthrough (0:54)**](https://cdn.jsdelivr.net/gh/hraparla06/Agentdock@88e7571d2befcea334bd80f70a7a56f56de26472/docs/gallery/agentdock-walkthrough.mp4)

*The console walkthrough and screenshots illustrate a research workflow with sample data.*

[Quickstart](#quickstart) · [Console gallery](#console-gallery) · [How it works](#how-it-works) · [System architecture](#system-architecture) · [Development](#development)

## Quickstart

You’ll need Docker with Compose v2 and Make.

```sh
git clone https://github.com/hraparla06/Agentdock.git
cd Agentdock
make demo
```

The quickstart runs a four-task workflow across two workers using built-in test tasks. The first task releases two parallel branches, and the final task waits for both. The run restarts PostgreSQL to verify that workflow state and timers survive, then consumes a saved approval and checks that replay is rejected. No model downloads or API keys are required.

To keep the local stack running, use `make up`. The workflow guide walks through submitting and inspecting a run over the API. [Workflow guide](docs/operations/workflow-graphs.md)

## Console gallery

### Task execution

![Task execution screenshot](docs/gallery/agentdock-app-task.webp)

Follow a research request through progress updates to its report artifact.

### Workflow builder

![Workflow builder screenshot](docs/gallery/agentdock-app-workflow.webp)

See how the research pipeline branches into parallel tasks and joins for synthesis.

[View all eight console screenshots](docs/gallery/README.md)

## How it works

```mermaid
flowchart LR
    Trigger["API or schedule"] --> Gateway["Go gateway and coordinator"]
    Gateway <-->|"Task claims and checkpoints"| Worker["Workers"]
    Gateway <-->|"Runs, leases, and approvals"| Store[("PostgreSQL")]
```

- **Durable workflows.** Submitting a workflow pins its definition and saves its dependency graph in one transaction. Retrying submission with the same idempotency key returns the original run. [Workflow graphs](docs/operations/workflow-graphs.md)
- **Crash recovery.** A worker claims a task under a time-limited lease. Every claim receives a new fencing token, so a worker that loses its lease cannot commit a stale result. A replacement worker can resume replay-safe work from the last saved checkpoint. [Worker leases](docs/operations/worker-leases.md) · [Recovery smoke test](scripts/test-worker-recovery.sh)
- **Local inference.** The Python model gateway validates structured responses and bounds concurrency and request deadlines. It provides adapters for Ollama and llama.cpp. [Local model adapters](docs/operations/local-models.md)
- **Tool execution.** The operation ledger records intent before execution and gives retries a stable operation ID. Recovery can reconcile a tool result using that ID. An approval-required tool step consumes its grant and records intent in the same transaction. [Tool recovery smoke test](scripts/test-tool-recovery.sh) · [Tool operation ledger](services/gateway/tool_operation.go)

## System architecture

These diagrams show how client interfaces, workers, and external actions fit together.

### Clients, API, and workflow engine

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

### Workers, models, and tools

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

### Approvals and external actions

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

## Development

| Command | What it runs |
| --- | --- |
| `make ci` | Compose validation, Go build, vet, and unit tests |
| `make test-race` | Go tests with the race detector |
| `make test-e2e` | Live PostgreSQL tests and the fixture workflow |
| `make demo-recovery` | Recovery checks for checkpoints, retries, timers, and cancellation |

Start with [gateway code](services/gateway/), [protocol contracts](packages/protocol/), or [database migrations](migrations/). The operations docs cover [workflow graphs](docs/operations/workflow-graphs.md), [worker leases](docs/operations/worker-leases.md), and [execution recovery](docs/operations/execution-recovery.md). See [security](SECURITY.md) for deployment boundaries.
