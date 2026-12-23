# System Architecture and Failure Model

## Request path

```mermaid
flowchart LR
  C[Client] --> API[Go HTTP API]
  API --> RL[Token bucket + concurrency gate]
  RL -->|202 Accepted| MQ[(RabbitMQ quorum queue)]
  MQ --> W[Background worker]
  W --> DB[(PostgreSQL JSONB)]
  API --> R[(Redis readiness dependency)]
  API --> P[Prometheus metrics]
```

The API acknowledges a job only after RabbitMQ confirms durable publication. A worker consumes with manual acknowledgements and acknowledges only after the PostgreSQL insert succeeds. Database errors cause a requeue. Invalid messages are rejected without requeue.

## Capacity controls

- The HTTP process has a bounded in-flight request semaphore.
- A token bucket caps each process at an initial 1,000 requests/second with a burst of 2,000. This is per replica, not a cluster-wide quota.
- RabbitMQ consumers prefetch at most 32 unacknowledged deliveries per worker.
- HTTP read, write, idle and header timeouts bound connection occupancy.
- Kubernetes HPA uses CPU and memory targets; it requires metrics-server and meaningful resource requests.

These are guardrails, not measured capacity claims. Tune them with load tests against the actual database, broker, node sizes and network.

## Delivery and duplicate processing

RabbitMQ publisher confirms reduce the chance of acknowledging a job that was not durably accepted by the broker. They do not provide end-to-end exactly-once delivery. A worker can commit to PostgreSQL and crash before acknowledging RabbitMQ, causing redelivery and a duplicate row.

Before production, add a client idempotency key with a unique database constraint, and preferably a transactional inbox/outbox pattern. Add a dead-letter exchange and bounded retry policy for poison messages.

## Dependency and failure behavior

The Redis cache breaker opens after five consecutive cache-operation failures, waits ten seconds before a single half-open probe, and closes after a successful probe. Cache operations have a 150 ms timeout so an unavailable cache does not consume the statistics request's full database deadline or stall the worker. While open, statistics reads go directly to PostgreSQL. Cache invalidation is best-effort; the 15-second TTL bounds stale statistics if invalidation cannot run.

| Dependency | Current behavior | Production improvement |
|---|---|---|
| PostgreSQL | Required at startup; readiness probe pings it; failed job insert is requeued | Managed HA, backups, migration job, connection budget, replicas |
| Redis | Required at startup and readiness; no cache policy is claimed yet | Add cache-aside only for identified read paths, TTL and invalidation tests |
| RabbitMQ | Required at startup; durable quorum queue; confirms and manual acks | Multi-node broker, DLX/retry topology, queue-depth alerts, recovery tests |
| Prometheus | Request count and latency histogram | Add broker/DB saturation, queue age/depth, worker outcomes and SLO alerts |

A process-local rate limiter multiplies with replica count. For a strict global tenant/user quota, use a shared limiter (for example Redis Lua or an API gateway) and authenticated identity keys.

## Security boundaries

- The API currently has no user authentication or authorization. Do not expose it publicly as-is.
- Compose credentials are local demonstration values only.
- Kubernetes Secrets must be supplied out-of-band; do not commit secret manifests with values.
- Terraform expects existing private subnets and security groups. The baseline does not yet create VPC, ingress/load balancer, TLS certificates, managed data services or secret stores.
- Container runs as non-root with a read-only root filesystem in Kubernetes and drops Linux capabilities.
- Pin action versions to reviewed commit SHAs and scan dependencies/images/IaC before production.

## Operational validation

Run unit/static checks and a local dependency stack before load tests:

```sh
docker compose up --build
go test -race ./...
go vet ./...
k6 run load/k6.js
```

Record the deployment shape and dataset with every benchmark: commit/image digest, instance type, region, replica count, database/broker configuration, warm-up period, test duration, p50/p95/p99, request error rate, queue age/depth and database saturation. Never present the k6 scenario's target VU count as achieved throughput.
