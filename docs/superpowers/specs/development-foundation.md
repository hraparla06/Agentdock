# Development foundation

The core Compose profile runs PostgreSQL, a one-shot migration job, and a Go
HTTP process that serves the initial gateway and control-plane health surface.
The gateway publishes on IPv4 loopback. The database stays inside Compose.
The migration job must succeed before the gateway starts.

Liveness reflects HTTP process availability. Readiness runs a bounded SQL
round trip and returns 503 if PostgreSQL is unavailable. This stage carries
no workflows, model calls, or user-controlled tool execution.

See the [target architecture](../../diagrams/target-architecture.md) for the
approved service topology and execution flows.
