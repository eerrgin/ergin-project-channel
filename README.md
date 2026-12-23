# Ergin Project Channel | Scalable Backend & Cloud Engineering

A production-minded reference platform for concurrent Go APIs, asynchronous job processing, data consistency, observability and cloud deployment.

> Engineering demonstration, not a production capacity claim. Throughput, availability and recovery characteristics must be measured in a defined environment.

## Architecture

Clients -> TLS ALB / Kubernetes Service -> Go API -> PostgreSQL transactional outbox
PostgreSQL outbox -> confirmed RabbitMQ quorum queue -> worker -> jobs + partitioned job_events
Go API -> Redis cache-aside; HTTP and worker spans -> OTLP Collector -> Tempo
Prometheus -> Grafana dashboards; ECS tasks run in existing private subnets.

## Engineering capabilities

- **Concurrency:** bounded in-flight admission, per-process token bucket, HTTP timeouts and graceful shutdown.
- **Transactional outbox:** API request and outbox row commit atomically; a dispatcher publishes persistent events with RabbitMQ publisher confirms and exponential retry scheduling.
- **Idempotency:** required `Idempotency-Key` (8-128 chars), request fingerprint conflict detection, unique database key and duplicate-safe worker writes.
- **Queue resilience:** quorum queue, delayed retry queue, five attempts, dead-letter queue and manual acknowledgements.
- **Data scale:** PostgreSQL JSONB, optional `READ_DATABASE_URL` for aggregate read routing, range-partitioned `job_events` and BRIN/time indexes.
- **Cache:** Redis cache-aside for statistics, 15-second TTL, invalidation, DB fallback and open/half-open circuit breaker.
- **Tracing:** OpenTelemetry HTTP spans, W3C trace context propagated through outbox/RabbitMQ worker, OTLP HTTP export and Tempo storage.
- **Metrics:** Prometheus request counters, latency histograms and in-flight gauge, with Grafana dashboards.
- **Cloud:** Terraform TLS ALB, HTTP-to-HTTPS redirect, private ECS Fargate tasks, restricted task ingress, Secrets Manager and CPU autoscaling.
- **Kubernetes:** non-root container, probes, resource bounds and HPA.

## Local run

Requirements: Docker Compose, Go 1.23+ for local Go commands, and optionally k6.

    cp .env.example .env
    # Replace API_TOKEN and GRAFANA_ADMIN_PASSWORD with random local values.
    set -a; . ./.env; set +a
    docker compose up --build
    # Existing named Postgres volume only: apply migrations 002 and 003 once.
    make migrate

Health endpoints: `http://localhost:8080/healthz` and `/readyz`.

- Prometheus: `http://localhost:9090`
- Grafana: `http://localhost:3000`
- Tempo: `http://localhost:3200`

Submit a job (shell must have API_TOKEN loaded from .env):

    curl -i http://localhost:8080/v1/jobs \
      -H 'Content-Type: application/json' \
      -H "Authorization: Bearer $API_TOKEN" \
      -H 'Idempotency-Key: thumbnail-demo-0001' \
      -d '{"type":"thumbnail","payload":{"asset_id":"demo-001"}}'

The API returns HTTP 202 after the PostgreSQL request/outbox transaction commits. Publishing then happens asynchronously with broker confirms. Reusing the same key and same payload is safe; reusing it with a different request returns HTTP 409.

## Tests and load profile

    go mod tidy
    go test -race ./...
    go vet ./...
    k6 run load/k6.js

The k6 profile ramps to 500 virtual users. This is a test profile, not achieved throughput. GitHub Actions also supports a manually triggered run against an explicitly supplied `base_url`; the summary is uploaded as an artifact. Use a staging environment and a valid `API_TOKEN` secret. Do not load-test systems without permission.

## Database operations

Apply migrations in order: `001_init.sql`, `002_outbox_idempotency.sql`, `003_partitioned_job_events.sql`. Fresh Compose databases apply them automatically. Existing volumes require `make migrate`. Production deployments should use a dedicated migration job before rolling out the new API.

Set `READ_DATABASE_URL` to a separately provisioned PostgreSQL read replica to route aggregate statistics reads. Replication lag is expected; use primary reads for read-after-write requirements. The partitioned `job_events` table includes a default partition. Create future monthly partitions ahead of time and move/retire old partitions according to a retention policy; the repository does not schedule partition maintenance automatically.

## Kubernetes

Create the `ergin-api-secrets` Secret out-of-band with `DATABASE_URL`, `REDIS_URL`, `AMQP_URL` and `API_TOKEN` (at least 32 random characters). Optionally include `READ_DATABASE_URL`. Configure an OTLP collector at the address in `infra/k8s/configmap.yaml`, then update the image to an immutable digest.

    kubectl apply -f infra/k8s/tracing.yaml
    kubectl apply -f infra/k8s/configmap.yaml
    kubectl apply -f infra/k8s/deployment.yaml
    kubectl apply -f infra/k8s/service.yaml
    kubectl apply -f infra/k8s/hpa.yaml

## AWS / Terraform

See [infra/terraform/README.md](infra/terraform/README.md). Terraform creates a TLS ALB and routes traffic to ECS tasks in existing private subnets. It expects an existing VPC, public/private subnets, task security group, ACM certificate and Secrets Manager entries for database, Redis, broker and API token. Optional read-replica and OTLP endpoint inputs are supported.

It does not create the VPC, NAT/VPC endpoints, managed data services, DNS or secret values. CI validates Terraform but never applies infrastructure. Use remote encrypted state and review the plan before applying.

## Security and operational boundaries

- Production mode refuses to start without an API token of at least 32 characters. Business API routes require `Authorization: Bearer ...`; health probes remain public. The Terraform ALB blocks external access to `/metrics`.
- This is a single-tenant API-key example, not a complete user identity system. Add per-user authentication, authorization, tenant isolation, key rotation and audit logging before multi-tenant use.
- Rotate demo credentials, use TLS in transit and encryption at rest, and keep database/broker/cache endpoints private.
- Configure backups, restore tests, SLO alerts, queue-depth/outbox-lag alerts, dependency/container/IaC scans and trace retention before production.
- Monthly partition creation and retention are operational tasks; monitor the default partition so it does not grow without bounds.
- Choose and add an explicit project license before accepting external contributions or redistributing the project.
