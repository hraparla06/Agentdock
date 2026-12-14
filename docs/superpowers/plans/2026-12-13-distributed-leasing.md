# Distributed leasing implementation plan

## Claim and registry

- [x] Add `worker_integration_test.go` and exercise simultaneous claims
  with separate PostgreSQL connections and a shared start barrier.
- [x] Add `0003_worker_claims.sql` for the worker registry, capabilities,
  claim selection, lease columns, attempt creation, and active reservations.
- [x] Add the WorkerCoordinator protocol and typed client/store contracts.
- [x] Validate registry bounds, capability selection, worker capacity, and
  tenant-scoped ownership.

## Recovery and worker process

- [x] Add fenced renew, start, finish, and reaping in
  `0004_lease_recovery.sql`. Update state, attempt, and event together.
- [x] Exercise duplicate completion and expiration before and after reclaim.
- [x] Add a fixture worker and run multiple replicas in the Compose smoke
  test. Keep fixture actions deterministic and free of external effects.
- [x] Run build, unit, and race tests.
- [ ] Run the live PostgreSQL smoke test before completion.

## Invariants

The worker row serializes its claims. Mutations lock the run before its
tasks; one run lock also serializes event counters. An active task owner
reserves a worker slot until its lease is closed. A valid token binds
tenant, task, worker, attempt, fence, version, and an unexpired database
deadline. Recovery requeues unstarted work and pauses uncertain running
work for reconciliation.
