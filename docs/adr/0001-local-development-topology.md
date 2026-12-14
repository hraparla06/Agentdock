# Local development topology

Status: accepted for development.

PostgreSQL owns durable state. One Go process serves the gateway and
control-plane health API while the control-plane contracts are established.
A separate invocation of the same image applies SQL before HTTP startup.
Compose publishes the gateway on loopback and keeps PostgreSQL private.

The health and migration commands use PostgreSQL's bundled `psql` client
with explicit settings and deadlines. This keeps the foundation free of
third-party Go dependencies. Each probe opens a connection and launches a
process. Introduce a pooled driver with the transactional workflow store.
