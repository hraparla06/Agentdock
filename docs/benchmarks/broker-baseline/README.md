# Local broker baseline

Three rounds per scenario, 64 messages per round, 512-byte payloads.
PostgreSQL and NATS source run: `20261214T170433Z-3495`.
Redpanda source run: `20261214T230726Z-33684`. Each contract passed.
The recorded duplicate counts were 0 for PostgreSQL and NATS and 1 for Redpanda.

| Backend | Scenario | Median messages/sec | Median p95 ms | Median p99 ms |
| --- | --- | ---: | ---: | ---: |
| postgres | steady | 27.53 | 453.69 | 472.18 |
| postgres | burst | 28.25 | 1086.99 | 1147.50 |
| postgres | slow-consumer | 15.76 | 2273.77 | 2594.06 |
| postgres | recovery | 16.40 | 2491.36 | 2544.71 |
| nats | steady | 92.16 | 6.33 | 12.84 |
| nats | burst | 2283.12 | 13.06 | 13.33 |
| nats | slow-consumer | 43.37 | 1399.36 | 1467.39 |
| nats | recovery | 2235.10 | 18.58 | 18.67 |
| kafka | steady | 2.92 | 416.97 | 670.46 |
| kafka | burst | 2.89 | 411.83 | 444.10 |
| kafka | slow-consumer | 2.70 | 457.80 | 468.73 |
| kafka | recovery | 8.31 | 6416.92 | 6677.54 |

Results are for these application adapters. PostgreSQL includes subprocess
queries. Redpanda includes HTTP Proxy and PostgreSQL acknowledgement
writes. JetStream uses a persistent socket. Recovery means reconnecting
and draining a backlog. Container resource samples cover the selected
service, not the whole stack. See the [method](../../operations/broker-comparison.md).
