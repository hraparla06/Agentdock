# Durable execution recovery

- [x] Add fenced checkpoints and replay by immutable step key. Store the
  result and timeline event in the same transaction.
- [x] Add integration coverage for rollback before commit and lease loss after commit.
- [x] Add a bounded retry budget, persistent waits, and cooperative
  cancellation. Reuse the run lock for the completion/cancellation race.
- [x] Release the active worker slot when an attempt parks, expires, or ends.
  Requeue only work whose fixture executor declares it safe to replay.
- [ ] Verify retry exhaustion, timer restart, and cancellation in live
  PostgreSQL, then create both commits.

The database owns wake times and fence comparisons. A replay may read a
previous attempt checkpoint and must preserve the result byte-for-byte
after JSON normalization. A cancelled run cannot start additional work.
