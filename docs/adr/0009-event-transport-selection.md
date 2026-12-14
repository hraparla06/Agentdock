# Compare event transports before choosing a default

Status: accepted for the optional local notification relay.

The execution database retains task truth and the transactional outbox
across all transport options. PostgreSQL delivery has the fewest moving
parts. JetStream adds a persistent notification broker with acknowledged
delivery. Redpanda adds a Kafka-compatible log and consumer offsets.

Use JetStream for the optional relay. Keep the core profile broker-free
and retain PostgreSQL polling for recovery. The existing Compose events
profile already uses JetStream, so this decision requires no default
configuration change.

All three delivery contracts and twelve workloads per backend passed.
JetStream led throughput in all four workloads and had the best steady,
burst, and reconnect p99 on these adapters. Redpanda had lower slow-consumer
p99 while acknowledging fewer messages per second. PostgreSQL remains
the simplest brokerless option. These measurements do not establish an
intrinsic broker ranking.

See the [raw evidence and summary](../benchmarks/broker-baseline/README.md).
Redpanda uses an HTTP Proxy single-partition fetch and PostgreSQL cursor;
PostgreSQL transport includes subprocess overhead. Retain both alternatives
for follow-up comparisons.

