# AgentDock

AgentDock automates recurring work with AI workflows that run on your own machine. Define the steps once, run them on demand or on a schedule, and inspect each run through the API. Independent tasks run in parallel, and workers can resume from saved checkpoints after a crash.

Use AgentDock to structure recurring jobs such as a weekly document brief. A workflow can fan out into one task per document, then start a summary task when all branches finish. Actions that require approval use a one-time grant tied to the exact tool call.

[Run the demo](#run-the-demo) · [How it works](#how-it-works) · [Development](#development)

## Run the demo

You’ll need Docker with Compose v2 and Make.

```sh
git clone https://github.com/hraparla06/Agentdock.git
cd Agentdock
make demo
```

Two fixture workers execute a four-task workflow. The first task releases two parallel branches, and the final task waits for both. The demo restarts PostgreSQL, verifies that the workflow run and timer survive, then consumes a saved approval and checks that replay is rejected. The demo runs without model downloads or API keys.

To keep the local stack running, use `make up`. The workflow guide walks through submitting and inspecting a run over the API. [Workflow guide](docs/operations/workflow-graphs.md)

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

## Development


| Command | What it runs |
| --- | --- |
| `make ci` | Compose validation, Go build, vet, and unit tests |
| `make test-race` | Go tests with the race detector |
| `make test-e2e` | Live PostgreSQL tests and the fixture workflow |
| `make demo-recovery` | Recovery checks for checkpoints, retries, timers, and cancellation |

Start with [gateway code](services/gateway/), [protocol contracts](packages/protocol/), or [database migrations](migrations/). The operations docs cover [workflow graphs](docs/operations/workflow-graphs.md), [worker leases](docs/operations/worker-leases.md), and [execution recovery](docs/operations/execution-recovery.md). See [security](SECURITY.md) for deployment boundaries.
