# Workflow triggers

Schedules and triggers target immutable workflow versions in the local
tenant. Run migrations before starting the gateway.

## Schedules

Create a schedule with `PUT /v1/schedules/{id}`. Supply `workflow_id`,
`workflow_version`, `inputs`, `cron`, `timezone`, `misfire`, and `overlap`.
Omit `revision` on creation and send the returned revision when updating.

The gateway polls due schedules every five seconds. It advances the cursor,
records the occurrence, and creates any run in a single transaction. Two
gateway replicas can poll the same cursor concurrently. Only one wins the
update for a given revision and timestamp.

Cron uses five fields and IANA timezone names. A missing local time during
a spring-forward gap is skipped. Both instants of a repeated local time are
eligible in the fall. `catch_up` processes missed occurrences over successive
polls. `skip` skips occurrences at least one minute late and advances to the
next future occurrence. Overlap can be `allow` or `skip`.

## Signed webhooks

Set `AGENTDOCK_WEBHOOK_SECRET` to at least 32 bytes before starting the gateway.
Register a workflow target with `PUT /v1/triggers/webhook/{id}`, then send a JSON
input object to `POST /v1/webhooks/{id}`.

| Header | Value |
| --- | --- |
| `X-AgentDock-Timestamp` | Unix seconds within five minutes of the gateway clock |
| `X-AgentDock-Delivery` | Stable delivery ID, reused on retry |
| `X-AgentDock-Signature` | `sha256=` followed by the lowercase hex HMAC-SHA256 |

Sign the UTF-8 timestamp, canonical route path, delivery ID, and raw body,
separated by newlines. Bodies are limited to 32 KiB. A repeated delivery
returns its original result. The same delivery ID with changed inputs
returns a conflict.

## Conditional observations

Register a target with `PUT /v1/triggers/conditional/{id}`, with optional
`debounce_ms` and `cooldown_ms`. Send `id`, boolean `value`, and `inputs` to
`POST /v1/conditions/{id}/observations`. A fresh true observation must confirm
the condition after the debounce interval. One qualifying observation
fires per rising edge. A false observation rearms the edge. Cooldown
also has to expire before another run can start. Observation IDs and
edge state persist across restarts.
