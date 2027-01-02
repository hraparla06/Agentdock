# Execution events

An insert into the PostgreSQL execution timeline also inserts an outbox
row in the same transaction. A rollback removes both writes. Version 1
envelopes carry a durable ID, tenant, run ID, sequence, timestamp, type,
and JSON payload. The schema lives in
[`packages/protocol/events`](../../packages/protocol/events/).

Start the optional broker and relay with:

```sh
docker compose --profile core --profile events up -d --build event-relay
AGENTDOCK_NATS_URL=nats://nats:4222 docker compose --profile core --profile workers up -d --scale fixture-worker=2 fixture-worker
```

The relay leases outbox rows and marks them published after JetStream
acknowledges storage. A failed publish remains eligible after a bounded
exponential delay. If a relay dies after publication, the next relay reuses
the same event ID. JetStream offers short-term deduplication. The PostgreSQL
consumer inbox provides persistent deduplication beyond that broker window.

Consumers commit the inbox and advance a per-run sequence watermark before
acknowledging a delivery. Older events remain in the authoritative timeline.
Wake-up consumers ignore notifications that would move the watermark
backward. Malformed or unsupported envelopes are recorded by digest before
terminal acknowledgement.

The broker runs on the private Compose network. The adapter targets the
local, single-server JetStream configuration. Worker polls continue during
broker outages and are the recovery path for dropped or delayed notifications.
Stop the stack with `docker compose --profile core --profile events --profile workers down`
to retain database and stream volumes.

`make test-integration` exercises rollback, a persisted retry after an
injected publish failure, relay takeover after publish, consumer redelivery
after a missing acknowledgement, ordering, and poison delivery.

## Inspect an event capture

For a local JSON Lines capture containing one v1 event envelope per line, run:

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.execution_timeline capture.jsonl
```

Add `--tenant ID` and `--run-id UUID` to narrow the report. The inspector
groups events by tenant and run, orders them by sequence, and reports gaps
between observed sequence numbers. Repeated identical deliveries are counted
once. Conflicting deliveries produce an error. A capture can begin or end
anywhere in a run, so the report shows gaps only within the observed range.

### Summarize run health

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.execution_summary capture.jsonl
```

The summary lists the task states, attempts, retry and lease-expiration events,
and sequence gaps visible in the capture. Use `--tenant ID` or `--run-id UUID`
to focus on one workload. For a live run's current state, query the gateway
with `agentdock.workflow_cli inspect RUN_ID`.

### Archive multiple captures

```sh
export PYTHONPATH=services/agent-runtime/src
python3 -m agentdock.execution_archive import captures.sqlite3 capture.jsonl
python3 -m agentdock.execution_archive export captures.sqlite3 --tenant TENANT --run-id RUN_UUID > run.jsonl
python3 -m agentdock.execution_summary run.jsonl
```

Imports are transactional and deduplicate identical deliveries across captures.
Conflicting event IDs or run sequence numbers cause the import to fail.
Use `--after-sequence N` to resume an export after its last processed event.
