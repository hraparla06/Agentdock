# Event infrastructure

- Mirror execution events into a versioned outbox in the same transaction.
- Lease pending envelopes with expiring tokens and bounded backoff.
- Persist delivery IDs and per-run sequence watermarks before acknowledging
  messages. Out-of-order notifications cannot regress the watermark.
- Add the optional JetStream relay and wake-up consumer. Keep worker polling
  as a recovery path while the broker is unavailable.
- Exercise transactional rollback, relay redelivery, broker outages, and
  consumer failure before acknowledgement in the integration suite.
