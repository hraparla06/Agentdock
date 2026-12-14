# Development foundation implementation plan

## Infrastructure commit

- [x] Add `go.work` and `services/gateway/go.mod`; build with Go 1.27.4.
- [x] Add `services/agent-runtime/pyproject.toml` and `uv.lock` for Python
  3.14.7 with an empty dependency set. Introduce TypeScript with its first
  consumer.
- [x] In `services/gateway/database_test.go`, exercise invalid URLs,
  migration ordering and input validation, and process cancellation with
  a deterministic client fixture. Run the focused tests before implementation.
- [x] In `services/gateway/database.go`, implement
  `newDatabase(rawURL string) (database, error)`,
  `database.PingContext(ctx)`, and `database.Migrate(ctx)`. Use a
  transactional advisory lock and record checksums in the same transaction
  as SQL execution. Use `migrations/0001_initial_schema.sql` as the first
  migration. A failing or changed migration must abort startup.
- [x] Add `compose.yaml`, `services/gateway/Dockerfile`, `.dockerignore`,
  `.env.example`, `.gitignore`, and `Makefile`. Validate the Compose
  model and document dependencies in `README.md`.

## Health and verification commit

- [x] Write `services/gateway/config_test.go` and `health_test.go` first.
  Validate missing database configuration, non-loopback binds, liveness,
  readiness on failure and recovery, and a bounded database check.
- [x] Implement `loadConfig(getenv)` in `config.go`,
  `newHealthHandler(ping, timeout)` in `health.go`, and cancellable startup
  and shutdown in `main.go`.
- [x] Add `scripts/smoke.sh` for Compose startup, migration re-run,
  database loss, and recovery. Give the smoke stack its own Compose project,
  ephemeral host port, and disposable volume.
- [x] Verify Compose configuration, build, vet, unit tests, race tests,
  and whitespace.
- [ ] Run the live smoke test against a fresh Compose volume. This session
  was denied access to the Docker daemon socket.
- [ ] Create both commits after live verification. This session was denied
  permission to write the Git index.

## Invariants and failure cases

- Only the gateway publishes a host port and it defaults to loopback.
- PostgreSQL credentials never appear in CLI arguments or HTTP responses.
- Concurrent migrations serialize and record a version only if its SQL
  succeeds. Modifying applied migration bytes fails the transaction.
- Stopping PostgreSQL makes readiness fail while liveness stays available.
- Invalid configuration fails before the server starts.
