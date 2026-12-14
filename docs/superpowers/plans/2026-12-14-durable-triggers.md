# Durable triggers

- Parse five-field cron expressions against IANA timezones.
- Store the next UTC tick with a configuration revision and advance it
  transactionally with an occurrence and any submitted workflow run.
- Cover scheduler contention, cursor recovery, overlap, and misfire rules.
- Authenticate webhooks using a timestamped HMAC over the path, delivery ID,
  and exact body. Bound request size and deduplicate accepted deliveries.
- Persist conditional observations, rising edges, cooldowns, and debounce
  state. Confirm a stable true value on a fresh observation.
- Run unit and race tests and exercise both trigger families in PostgreSQL
  before creating the two commits.
