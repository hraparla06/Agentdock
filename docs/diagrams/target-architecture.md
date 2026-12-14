# Target architecture

## System architecture

```mermaid
flowchart TB
  U[React dashboard / CLI / Python SDK] --> API[Go API gateway / identity]
  TR[Manual / cron / webhook / conditional triggers] --> CP
  API --> CP
  subgraph CP[Go control plane]
    A[Agent and workflow versions]
    W[Workflow engine / state machine]
    S[Scheduler / quotas / leases]
    P[Policy / approval / delegation]
    A --> W --> S
    W --> P
  end
  CP --> DB[(PostgreSQL: state / checkpoints / outbox)]
  DB --> O[Outbox relay]
  O --> B[NATS / Kafka / PostgreSQL event transport]
  B -. wakeup notifications .-> WK
  subgraph WK[Execution plane]
    SUP[Worker supervisor]
    R[Python agent workers]
    BW[Browser workers]
    CW[Code sandbox workers]
    SUP --> R & BW & CW
  end
  SUP <-->|Authenticated gRPC claims and fenced commits| S
  R --> M[Model gateway]
  R --> MEM[Memory service]
  R --> T[Tool gateway]
  T -->|Approved browser/code work| BW & CW
  T --> X[Authorized MCP / OAuth / REST / local tools]
  M --> L[Local models / optional remote adapters]
  MEM --> V[(PostgreSQL + pgvector)]
  T --> LED[(Operation ledger)]
  P --> LED
  WK --> ART[Artifact service / scoped storage]
  OBS[OpenTelemetry / metrics / traces / audit]
  CP -.-> OBS
  WK -.-> OBS
  T -.-> OBS
```

Logical boxes may share a process initially. The supervisor is trusted; untrusted sandbox payloads never receive database, host or broker credentials. External access is mediated by the tool gateway or restricted execution proxies. Use authenticated workload identities and least privilege for every service.

### Normal execution flow

```mermaid
sequenceDiagram
  actor User
  participant API
  participant Engine
  participant DB as PostgreSQL
  participant Worker
  participant Model
  participant Tool as Policy / tool gateway
  User->>API: Submit workflow + idempotency key
  API->>Engine: Authenticated validated request
  Engine->>DB: Atomic run + tasks + outbox
  Worker->>Engine: Claim eligible task
  Engine->>DB: Reserve capacity, lease, increment fence
  Engine-->>Worker: Task + token + checkpoint
  Worker->>Model: Structured next action
  Worker->>Engine: Persist validated decision
  Worker->>Tool: Logical operation ID + action + lease
  Tool->>DB: Check permission, approval, reserve intent
  Tool-->>Worker: Result or approval/reconciliation required
  Worker->>Engine: Fenced checkpoint/result
  Engine->>DB: Atomic state + dependencies + outbox
  API-->>User: SSE progress and final artifact
```

### Recovery and external effects

```mermaid
sequenceDiagram
  participant A as Worker A
  participant C as Coordinator
  participant D as PostgreSQL
  participant B as Worker B
  A->>C: Claim task
  C->>D: Lease token 41
  A->>C: Save checkpoint
  Note over A: Worker crashes
  C->>D: Detect expiry and classify interrupted operation
  C->>D: Requeue only if safe; otherwise reconcile
  B->>C: Claim eligible task
  C->>D: Lease token 42
  B->>C: Resume from recorded checkpoint
  A->>C: Late commit with token 41
  C-->>A: Reject stale ownership
  B->>C: Commit result with token 42
```

```mermaid
flowchart TD
  A[Proposed action] --> V[Validate schema, identity, lease, scope, budget]
  V --> P{Allowed?}
  P -->|No| D[Deny and audit]
  P -->|Yes| H{Approval required?}
  H -->|Yes| Q[Persist exact-action approval; release worker]
  Q --> R[Recheck approval, policy and credentials on resume]
  H -->|No| I[Reserve stable operation ID]
  R --> I
  I --> E[Persist intent before external call]
  E --> X{Outcome known?}
  X -->|Yes| S[Persist result and checkpoint]
  X -->|No| F{Safe retry or provider verification?}
  F -->|Yes| G[Reuse operation ID or query provider]
  F -->|No| N[Needs reconciliation; do not blindly resend]
  G --> X
```

A database fence prevents stale authoritative writes, not arbitrary external effects. A gateway must serialize or atomically reserve logical operations, and ambiguous operations remain unresolved unless provider semantics permit safe recovery. No universal exactly-once external execution claim.

### Workflow and collaboration

```mermaid
flowchart LR
  A[Trigger] --> B[Coordinator]
  B --> C[Research agent]
  B --> D[Code agent]
  B --> E[Analysis agent]
  C & D & E --> F[Durable join / aggregate]
  C -. durable scoped peer message .-> E
  F --> G[Report artifact]
  G --> H[Approval if required]
  H --> I[Authorized delivery]
```


