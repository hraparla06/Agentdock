# Comparing event transports

Run the full comparison with Docker running:

```sh
make benchmark-brokers
```

The script starts an isolated Compose project. It runs PostgreSQL, JetStream,
and a Kafka-compatible Redpanda broker in separate passes. Each backend
runs the same contract check and three rounds of four 64-message workloads
with 512-byte payloads. The contract check covers a consumer restart
before acknowledgement and repeat publication of the same event ID.

| Workload | Setup |
| --- | --- |
| Steady | Producer waits 10 ms between publishes |
| Burst | Producer publishes without pacing |
| Slow consumer | Consumer adds 20 ms before each acknowledgement |
| Recovery | Producer queues the batch, then the transport session reconnects before draining it |

To rerun only the Kafka-compatible path, use `BROKER_BACKENDS=kafka make benchmark-brokers`.

The command prints the path to the raw test logs, JSON Lines samples,
periodic Docker resource snapshots, and host metadata under
`build/broker-bench/`. Latency runs from the start of publish to consumer
acknowledgement. Throughput is the rate of acknowledged unique messages.
The backlog metric is the maximum difference between sends initiated and
unique messages received.

The results compare the implemented application paths. PostgreSQL calls
include the existing `psql` boundary, and Kafka calls include Redpanda's HTTP
Proxy and the PostgreSQL acknowledgement cursor. Kafka delivery uses an
explicit single-partition fetch position persisted on acknowledgement. Resource snapshots describe the selected service container. The
recovery workload measures session reconnect and backlog drain. The
separate JetStream integration suite covers redelivery after a missed ACK.

Set `AGENTDOCK_EVENT_TRANSPORT` to `postgres`, `nats`, or `kafka` when launching
a relay or worker. NATS uses `AGENTDOCK_NATS_URL`; Kafka uses
`AGENTDOCK_KAFKA_PROXY_URL` and requires a topic named `agentdock-events-v1`.
The PostgreSQL database configuration is shared with the execution store.

The delivery contract has a 90-second deadline, each workload round has a
60-second deadline, and each backend suite has a 15-minute deadline. If a
backend fails, the script retains its raw log and extracts all completed
samples to JSON Lines before propagating the failure.
