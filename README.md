# Ergin Project Channel | Scalable Backend & Cloud Engineering

A production-minded reference platform demonstrating concurrent Go services, asynchronous job processing, PostgreSQL persistence, Redis integration, container security, Kubernetes autoscaling, Terraform-based AWS provisioning, metrics and load testing.

> This is an engineering demonstration, not a claim of production capacity. Real throughput and availability require measured benchmarks on a defined deployment.

## Architecture

    Clients -> Kubernetes Service / Ingress -> Go HTTP API
                                         |-> Prometheus metrics
                                         |-> RabbitMQ durable queue -> worker -> PostgreSQL
                                         |-> Redis dependency / readiness check

Docker Compose provides local development with PostgreSQL, Redis, RabbitMQ, Prometheus and Grafana. Kubernetes manifests demonstrate deployment, probes and horizontal scaling. Terraform provides an AWS ECS Fargate service and CPU target-tracking autoscaling baseline. GitHub Actions runs Go tests, race detection, static analysis, Compose validation, Terraform validation and container builds. A gated workflow publishes images to GHCR only after a successful push to main or a version tag. k6 exercises concurrent traffic.

## Engineering capabilities

- Concurrency: bounded in-flight request admission, explicit HTTP timeouts and graceful shutdown.
- Async processing: durable RabbitMQ queue, persistent messages, publisher confirms, manual acknowledgements and retry on database failure.
- Data: PostgreSQL JSONB persistence and indexes for time/type access patterns.
- Cache and resilience: Redis cache-aside for job-count statistics with a 15-second TTL, worker-driven invalidation, database fallback and a bounded open/half-open circuit breaker.
- Observability: Prometheus request counters, latency histograms, in-flight gauge, health/readiness endpoints, and a provisioned Grafana operations dashboard.
- Orchestration: non-root container, Kubernetes resource requests/limits, startup/readiness/liveness probes and HPA.
- IaC: Terraform AWS ECS cluster/task definition and CloudWatch log group baseline.
- Delivery: GitHub Actions CI and k6 load-test scenario.

## Run locally

Requirements: Docker Compose, Go 1.23+ for local Go commands, and optionally k6. Copy the example environment file and replace the local Grafana password before starting:

    cp .env.example .env
    docker compose up --build

Check health and metrics:

    curl -i http://localhost:8080/healthz
    curl -i http://localhost:8080/readyz
    curl -s http://localhost:8080/metrics
    # Prometheus: http://localhost:9090
    # Grafana:    http://localhost:3000

Submit a background job:

    curl -i http://localhost:8080/v1/jobs -H 'Content-Type: application/json' -d '{"type":"thumbnail","payload":{"asset_id":"demo-001"}}'

The API returns HTTP 202 after the broker confirms publication. The worker stores the job in PostgreSQL. Aggregate count is available at GET /v1/stats.

## Tests and load profile

    go test ./...
    go vet ./...
    k6 run load/k6.js

The architecture and failure behavior are documented in [docs/architecture.md](docs/architecture.md). The included k6 profile ramps to 500 virtual users. Thresholds are initial service objectives, not measured results. Record hardware, region, image digest, dataset size, p50/p95/p99, error rate, queue depth and database saturation when benchmarking.

## Kubernetes

Review and adapt infra/k8s. Create the ergin-api-secrets Secret out-of-band with DATABASE_URL, REDIS_URL and AMQP_URL. Update the container image to an immutable digest, configure ingress/TLS and use managed or separately operated database, Redis and RabbitMQ services. HPA requires metrics-server and resource requests.

    kubectl apply -f infra/k8s/configmap.yaml
    kubectl apply -f infra/k8s/deployment.yaml
    kubectl apply -f infra/k8s/service.yaml
    kubectl apply -f infra/k8s/hpa.yaml

## AWS / Terraform

See infra/terraform/README.md. Terraform is an infrastructure baseline, not a complete internet-facing production network. The included service expects pre-existing private subnets, security groups and Secrets Manager entries for its database, Redis and broker URLs. Add VPC/subnets, load balancer/TLS, ECS service autoscaling, least-privilege IAM, Secrets Manager, managed PostgreSQL/Redis/broker, backups, alarms and remote state before production use. No cloud resource is created by repository CI.

## Security and operational boundaries

- Never commit credentials, Terraform state, environment files or production data. The repository `.gitignore` excludes common local secret/state artifacts.
- The API currently has no authentication or authorization. Keep it on trusted networks until identity, access control and tenant isolation are implemented.
- Rotate demo credentials before any shared deployment.
- Use TLS in transit and encryption at rest.
- Add authentication/authorization, tenant isolation, idempotency keys, dead-letter handling, schema migration automation and audit logging before public exposure.
- Add OpenTelemetry distributed tracing, SLO alerting, dependency/container/IaC security scans before production release.
- Choose and add an explicit project license before accepting external contributions or redistributing the project.

## Next engineering increments

1. Implement idempotency keys and transactional outbox/inbox semantics.
2. Add Redis cache-aside with explicit TTL and invalidation tests.
3. Add read replicas and time-based partitioning when measured data volume justifies them.
4. Add OpenTelemetry traces, dashboards, alert rules and broker/DB saturation metrics.
5. Complete private networking, ALB, ECS service autoscaling and managed data services in Terraform.
