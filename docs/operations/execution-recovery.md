# Execution recovery

The fixture worker commits its evaluated result under a stable checkpoint
key. A new attempt reuses the checkpoint after an expired lease. Checkpoint
writes carry the same worker, attempt, version, and fence as completion.
An expired lease or a cancellation request prevents writes. A repeated
step with a different result conflicts.

Worker completion can report a terminal failure, a retryable failure, or
a timer wait. Fixture retries use exponential backoff with bounded jitter
and a four-attempt limit. Timers and retries release their worker slot and
store their wake times in PostgreSQL. Reaping wakes due work and recovering
workers claim it with fresh tokens. Expired running work is replayable only
when the compiled definition identifies the deterministic fixture handler.
Other running work enters reconciliation.

`POST /v1/runs/{id}/cancel` closes work that has yet to execute and marks
active work for cooperative cancellation. Active fixtures stop when they
next renew or report an outcome. If completion won the run lock first,
its committed outcome is preserved. Work with uncertain effects remains
visible for reconciliation.

`make demo-recovery` runs the full PostgreSQL fixture suite, including
checkpoint rollback and replay, retry exhaustion, cancellation racing
completion, and a persisted timer across a database restart.
