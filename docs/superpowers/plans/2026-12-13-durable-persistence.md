# Durable execution persistence

## Storage

- [x] Add `migrations/0002_execution_storage.sql`. Use tenant-qualified keys
  for all private references, a versioned workflow definition, and run-scoped
  event sequence numbers.
- [ ] Exercise valid inserts, existing data preservation, and cross-tenant
  FK failures in `tests/integration/execution_constraints.sql`.
- [x] In `database.go`, capture one JSON result per query through the
  existing PostgreSQL client. Encode external text as hex before sending
  SQL over stdin. Keep credentials and input out of process arguments.

## Lifecycle

- [x] In `lifecycle_test.go`, enumerate the allowed and rejected transitions.
  In `lifecycle.go`, implement the transition table and a transactional
  version/state compare-and-swap with an event in the same transaction.
- [x] In `runs_test.go`, test local scope, invalid bodies, and replay
  conflicts. Wire submission, retrieval, and fixture registration into
  `runs.go` and `main.go`.
- [ ] Exercise concurrent CAS, event rollback, replay, and restart persistence
  through the Compose smoke stack. Run build, unit, race, and integration
  checks. Document rollout and recovery.

## Invariants

- Every operation uses the server-selected tenant and every private
  foreign key includes the tenant.
- Terminal states reject further changes. Exactly one compare-and-swap
  can win for a given task version.
- An event and its task mutation commit together.
- Idempotency replays return the same run. A changed request conflicts.
