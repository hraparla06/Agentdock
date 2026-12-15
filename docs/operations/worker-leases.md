# Worker leases

The coordinator binds gRPC to `127.0.0.1:9090` when started with
`agentdock coordinator`. It requires a bearer credential for each RPC.
A database record stores only the SHA-256 digest of a random 32-byte token
(encoded as 64 lowercase hexadecimal characters) and binds it to a tenant,
worker ID, capability set, and expiration. The coordinator derives the tenant
from that record. Reaping requires its own permission. Rotate a token by
replacing its digest and expiry, or revoke it by setting `revoked_at`. These
changes affect subsequent requests. A request already authorized can finish
within its RPC deadline. If capabilities are reduced, an existing worker
registry entry with broader privileges must be updated before the worker can
authenticate again.

The recovery scripts provision short-lived credentials in isolated Compose
projects. Remote deployment still requires an encrypted transport. The protobuf
contract and generated Go bindings are under `packages/protocol/proto`.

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
network and waits for a four-task fixture graph to complete. Fixture
workers exercise the same PostgreSQL claim and recovery operations directly.
They only claim tasks marked with the fixture capability and perform no
external actions. The production worker transport is outside this slice.

WorkerCoordinator v1 claims now include the run ID, pinned workflow version,
task definition, and run inputs. Checkpoint RPCs require a running lease
handle and reuse the transactional checkpoint checks. These RPCs remain
within the local loopback trust boundary. Remote identity and the Python
worker still need their own integration coverage.

The Python fixture worker has an offline recovery test that drops the
connection after saving a model decision. Its next attempt reads the
saved decision and completes without making another model call. The
Python RPC client claims only tasks explicitly marked `model-fixture`.
Provision that capability on an isolated test task with a literal
`input.prompt`. The regular Go fixture worker cannot claim that task.

The client accepts a `grpc.aio` channel and Python protobuf messages
generated from `worker/v1/coordinator.proto` with protoc's `--python_out`.
The Go coordinator must remain on loopback for this fixture. The live
Python client test requires grpcio and protobuf wheels. The offline
worker test uses the standard library.

Run the live Go/Python recovery check with
`sh scripts/test-worker-recovery.sh`. It seeds an isolated PostgreSQL
volume, starts the loopback coordinator, and runs two Python worker
processes. The first exits after a confirmed checkpoint write. The test
expires its lease, and the second must finish attempt two using the
original checkpoint. The test asserts the durable output and checkpoint
count. Docker builds the test image with pinned gRPC dependencies.
