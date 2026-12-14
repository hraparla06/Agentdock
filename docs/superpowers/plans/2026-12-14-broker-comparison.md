# Broker comparison

- Define the common publish and explicit-settlement contract.
- Implement the PostgreSQL log and persisted consumer cursor. Reuse
  JetStream and add a Kafka-compatible transport via Redpanda HTTP Proxy.
- Run the same delivery, acknowledgement, duplicate, and restart checks
  through all three transports.
- Add isolated, repeatable steady, burst, slow-consumer, and recovery
  workloads. Persist raw measurements and container resource samples.
- Use live measurements to select a default and record its tradeoffs.

The remaining benchmark task is to replace the shared workload budget
with bounded scenario deadlines and a separate bounded suite deadline.
Flush each sample before starting the next scenario so an interrupted
run retains completed measurements. Rerun the Redpanda workloads,
record the transport decision, and close both implementation commits
before starting the model gateway.
