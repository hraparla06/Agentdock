# Scheduling and admission

PostgreSQL owns task selection and lease creation. Each claim checks the
worker's capabilities, pool, available slots, and declared resource units.
It checks tenant and global budgets before choosing a task and commits the
lease and attempt together. Ending or parking a lease frees its reservation.
Expired leases retain their capacity until the reaper resolves them.

Operators can configure `agentdock.scheduler_tenants` and
`agentdock.scheduler_global` through the database. Tenant-scoped claims use
FIFO, priority, priority with aging, or earliest deadline first. FIFO and
ties use queue availability time followed by task ID. Aging adds one
priority point per 30 seconds of waiting. Deadlines rank work without
discarding expired items. Worker pools match exactly.

A trusted shared-worker dispatcher can use `agentdock.claim_shared_task`
for weighted virtual finish or deficit round robin. It considers only
tenants explicitly configured for scheduling where the worker is registered.
Costs debit resource units. The tenant-scoped gRPC coordinator continues to
claim through a single tenant and does not expose shared dispatch.

Concurrent claims briefly serialize on a PostgreSQL advisory lock while
checking inventory and creating a lease. This is a correctness baseline.
The lock is released before executing work. The pending-task guard uses a
separate per-tenant lock and rolls back an insertion when the backlog is full.

Run `make benchmark-scheduler` for a deterministic mixed-cost simulation
and Go microbenchmark. The simulation compares service shares across
rankings. It excludes database and network latency. The PostgreSQL
integration tests separately exercise quota enforcement, pool isolation,
slot reuse, and shared-worker ranking.

In the fixed mixed-cost simulation, the tenant with weight 3 received
75.1% of service under weighted virtual finish and 75.0% under deficit
round robin. These are simulation results for an offered weight ratio of
3:1.

## Preview a schedule offline

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.schedule_preview \
  '30 1 * * *' America/New_York --after 2026-11-01T05:00:00Z --count 3
```

The preview evaluates five-field cron in the supplied time zone. Use the
`--tick` and `--due` options with the schedule's misfire and overlap settings
to see whether the scheduler would consider an occurrence eligible.
