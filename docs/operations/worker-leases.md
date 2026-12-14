# Worker leases

The local coordinator binds gRPC to `127.0.0.1:9090` when started with
`agentdock coordinator`. It uses the local tenant and trusts processes with
local access. The protobuf contract and generated Go bindings are under
`packages/protocol/proto`. A separately authenticated worker transport is
needed before deploying the coordinator beyond loopback.

PostgreSQL serializes claims per worker for capacity accounting. A claim
locks a run with `SKIP LOCKED`, then assigns the eligible task, creates its
attempt, and records its event. Capability requirements must be a subset
of the worker's advertised capabilities. A leased task reserves a slot
until completion or reaping. Selection within a busy run waits for a
subsequent claim, while other runs remain available.

Renewal, start, and completion check the current worker, attempt, fence,
version, and database deadline. Starting and finishing increment the task
version. Reaping an expired, unstarted lease returns the task to the queue.
Reaping an expired running lease records the attempt as expired and moves
the task to reconciliation.

`make demo` starts two deterministic worker replicas on the isolated Compose
network and waits for eight explicit fixture tasks to complete. Fixture
workers exercise the same PostgreSQL claim and recovery operations directly.
They only claim tasks marked with the fixture capability and perform no
external actions. The workflow compiler and production worker transport are
outside this slice.
