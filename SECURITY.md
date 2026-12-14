# Development security model

The core profile is for local development. Only the gateway publishes a host
port, on IPv4 loopback. PostgreSQL is confined to the Compose network and its
bundled credentials are public development defaults. Direct gateway startup
requires explicit opt-in for a non-loopback listener.

Migration files are trusted repository SQL. Keep them append-only and omit
transaction control and psql meta-commands. Database credentials are supplied
to the client through its process environment. Readiness returns a generic
failure response to callers.
