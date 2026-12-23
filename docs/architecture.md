# System Architecture and Failure Model

## Request and event path

    Client -> TLS ALB -> Go HTTP API -> PostgreSQL transaction (outbox + idempotency key)
                                             |
                                             v
                                  Outbox dispatcher -> RabbitMQ quorum queue
                                                            |
                                          retry queue <-----+----> dead-letter queue
                                                            |
                                                            v
                                      Worker -> PostgreSQL jobs + job_events partitions

HTTP server spans and W3C trace context are propagated through the outbox payload and AMQP headers to the worker. OTLP HTTP exports traces to the Collector and Tempo. Prometheus exposes bounded-cardinality HTTP metrics; the Terraform ALB blocks public `/metrics` access.

## Consistency and idempotency

`POST /v1/jobs` requires an `Idempotency-Key` between 8 and 128 characters. The API fingerprints the request and commits the outbox event and key in one PostgreSQL transaction before returning HTTP 202. Repeating the same key and same request is safe; reusing the key with a different request returns HTTP 409.

The outbox dispatcher selects pending rows with `FOR UPDATE SKIP LOCKED`, publishes persistent messages and waits for publisher confirms. Failed publications remain in the outbox with capped exponential retry scheduling. A crash after broker confirmation but before the database marks the row published can republish the event. The worker's unique idempotency constraint prevents duplicate job rows.

The worker commits the job row and partitioned event record in one database transaction, then acknowledges RabbitMQ. A crash after commit but before acknowledgement can cause redelivery; the idempotency constraint makes that redelivery harmless.

## Queue failure model

- Main queue: durable RabbitMQ quorum queue.
- Retry queue: durable quorum queue with a five-second TTL and dead-letter routing back to the main queue.
- Database processing failures are republished to the retry queue with an incremented `x-retry-count` header. The original message is acknowledged only after the retry publish is confirmed.
- After five retries, the message is negatively acknowledged without requeue and the main queue dead-letters it to `<queue>.dlq`.
- Malformed messages are rejected directly to the dead-letter queue.
- Monitor queue depth, oldest message age, retry volume and DLQ growth. DLQ replay is an operator-controlled action, not automatic.

The queue topology uses the versioned default name `jobs-v2` to avoid mutating arguments on the earlier `jobs` queue. Existing deployments must drain or migrate old queues deliberately.

## Capacity and database scale

- The HTTP process has a bounded in-flight semaphore and a process-local token bucket initially set to 1,000 requests/second with a burst of 2,000. Limits multiply across replicas; this is not a global quota.
- RabbitMQ consumers prefetch at most 32 unacknowledged messages per worker.
- Redis cache-aside is used for aggregate job counts with a 15-second TTL, explicit worker invalidation, 150 ms operation deadlines, database fallback and a five-failure open/half-open circuit breaker.
- `READ_DATABASE_URL` optionally routes aggregate statistics reads to a PostgreSQL replica. Replication lag means this endpoint is eventually consistent when a replica is configured.
- `job_events` is range-partitioned by `created_at` and has a default partition. Create monthly partitions before the month begins, monitor the default partition, archive/detach old partitions and apply retention. Partition maintenance is not automated.
- The BRIN index on `jobs.created_at` is useful for large append-oriented tables, but must be benchmarked against the actual data distribution.

## Observability

OpenTelemetry instruments HTTP requests and creates spans for outbox publication and worker processing. W3C `traceparent` and `tracestate` context is carried from the inbound request to the queue consumer. Set `OTEL_EXPORTER_OTLP_ENDPOINT` to an OTLP HTTP collector endpoint; if unset, tracing is disabled.

Prometheus exports request count, latency histograms and in-flight gauge. Grafana provisions a traffic/latency dashboard and Tempo datasource. Add alerts for p95/p99 SLOs, outbox lag, queue age/depth, DLQ count, DB pool saturation and worker failures before production.

## AWS deployment boundary

Terraform creates a public ALB with HTTPS and HTTP-to-HTTPS redirect, blocks `/metrics` at the ALB, and forwards to ECS Fargate tasks in supplied private subnets. It creates an ALB security group and a narrow ingress rule from the ALB to the first supplied task security group. It expects the VPC, public/private subnets, ACM certificate, task security group and Secrets Manager values to exist already.

Provision NAT or VPC endpoints for ECR, CloudWatch Logs and Secrets Manager, plus managed PostgreSQL, Redis and RabbitMQ-compatible endpoints. Configure task egress and endpoint security groups. Terraform does not create those data services, the VPC, DNS, secret values or remote state.

Production mode requires a random API token of at least 32 characters. This is a single shared API key, not user authentication or tenant authorization. Do not treat the reference implementation as multi-tenant production-ready.

## Validation and benchmark discipline

CI runs `go mod tidy`, `go mod verify`, gofmt, go vet, race-enabled unit tests, Docker Compose validation, container build and Terraform validation. A manual workflow can run k6 against an explicitly supplied deployed URL and store the summary artifact.

The k6 profile ramps to 500 virtual users. No capacity number is claimed until the test is run against a documented environment. Record commit/image digest, region, instance sizes, replica count, data volume, warm-up, duration, p50/p95/p99, error rate, queue age/depth, outbox lag and database saturation. Do not test an endpoint without permission.
