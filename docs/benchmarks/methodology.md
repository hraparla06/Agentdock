# Benchmark methodology

Run benchmarks locally with pinned component versions. Record the Git
revision, CPU architecture and core count, RAM, operating system, Docker
resource limits, dataset, workload parameters, and exact commands.

For PostgreSQL-only delivery, NATS JetStream, and Apache Kafka, use the same
payloads, producer and consumer counts, delivery guarantees, and database
work. Warm up each stack, repeat runs, and retain raw measurements. Report
throughput, latency percentiles, CPU and memory usage, and behavior after
worker or broker interruption.

The foundation smoke test checks correctness. It produces no benchmark
measurements.
