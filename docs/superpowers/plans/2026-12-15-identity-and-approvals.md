# Tenant identity and exact-action approvals

- Add expiring, revocable workload credentials in the database. Bind each gRPC
  call to its authenticated tenant and worker. Check requested capabilities and
  require a separate permission to reap expired tasks. Keep the listener on
  loopback and run the fixture recovery scripts with scoped credentials.
- Verify missing credentials, worker impersonation, capability escalation,
  tenant derivation, revocation, and expiry. Run the existing recovery
  scenarios to check that the fenced worker protocol still works.
- Add the user identity and membership boundary, database row policies, and
  exact-action approvals. Bind approvals to tenant, actor, operation,
  canonical arguments, policy revision and expiry before allowing an effect.
  Verify restart persistence and reject replay and altered grants. Keep
  live connector credentials gated pending isolation verification.

## Workload verification

The Go unit suites and all 10 Python tests passed. In a local Docker run,
`make demo` passed, including `TestWorkloadIdentityIntegration` (0.14 s).
`sh scripts/test-worker-recovery.sh` recovered without repeating the model
call. `sh scripts/test-tool-recovery.sh` recovered with one effect in each
scenario. Recovered attempt wall times were 212.7 ms before the effect,
227.1 ms after the effect, and 176.9 ms after the result. These single-run
smoke timings include authorization lookups and are not a benchmark of
authentication overhead.
