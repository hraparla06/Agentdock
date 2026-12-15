# Authorized tool execution

1. Add a PostgreSQL integration test for concurrent claims, altered arguments,
   expired leases, and result replay. Add the schema and transaction functions
   in `migrations/0017_tool_operations.sql`. Lock the run before the task,
   matching checkpoint lock order. Bind operation identity to tenant, task,
   and logical step. Compare JSONB arguments in addition to their hash.
2. Add coordinator methods and worker RPC messages. Only a successful first
   claim grants permission to send the request. After a lost claim response or
   worker crash, subsequent attempts must reconcile. Allow retries only where
   the fixture's provider contract can prevent duplicate effects.
3. Add typed Python fixture tools and a durable fixture provider with lookup
   by operation ID. Exercise crashes before execution, after the provider
   commits, and after the ledger records a result. Measure tool overhead and
   record the verified evidence and remaining limitations.
