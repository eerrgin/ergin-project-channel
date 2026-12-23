# Ergin Project Channel | Scalable Backend & Cloud Engineering

A production-minded reference platform demonstrating concurrent Go services, asynchronous job processing, PostgreSQL persistence, Redis integration, container security, Kubernetes autoscaling, Terraform-based AWS provisioning, metrics and load testing.

> This is an engineering demonstration, not a claim of production capacity. Real throughput and availability require measured benchmarks on a defined deployment.

## Architecture

    Clients -> Kubernetes Service / Ingress -> Go HTTP API
                                         |-> Prometheus metrics
                                         |-> RabbitMQ durable queue -> worker -> PostgreSQL
                                         |-> Redis dependency / readiness check

Docker Compose provides local development. Kubernetes manifests demonstrate deployment, probes and horizontal scaling. Terraform provides an AWS ECS Fargate baseline. GitHub Actions runs static checks and a container build. k6 exercises concurrent traffic.

## Engineering capabilities

- Concurrency: bounded in-flight request admission, explicit HTTP timeouts and graceful shutdown.
- Async processing: durable RabbitMQ queue, persistent messages, publisher confirms, manual acknowledgements and retry on database failure.
- Data: PostgreSQL JSONB persistence and indexes for time/type access patterns.
- Cache infrastructure: Redis service and readiness integration. Cache policy is intentionally not fabricated where no endpoint currently needs cached data.
- Observability: Prometheus request counters, latency histograms, in-flight request statistics, health and readiness endpoints.
- Orchestration: non-root container, Kubernetes resource requests/limits, startup/readiness/liveness probes and HPA.
- IaC: Terraform AWS ECS cluster/task definition and CloudWatch log group baseline.
- Delivery: GitHub Actions CI and k6 load-test scenario.

## Run locally

Requirements: Docker Compose, Go 1.23+ for local Go commands, and optionally k6.

    docker compose up --build

Check health and metrics:

    curl -i http://localhost:8080/healthz
    curl -i http://localhost:8080/readyz
    curl -s http://localhost:8080/metrics

Submit a background job:

    curl -i http://localhost:8080/v1/jobs -H 'Content-Type: application/json' -d '{"type":"thumbnail","payload":{"asset_id":"demo-001"}}'

The API returns HTTP 202 after the broker confirms publication. The worker stores the job in PostgreSQL. Aggregate count is available at GET /v1/stats.

## Tests and load profile

    go test ./...
    go vet ./...
    k6 run load/k6.js

The included k6 profile ramps to 500 virtual users. Thresholds are initial service objectives, not measured results. Record hardware, region, image digest, dataset size, p50/p95/p99, error rate, queue depth and database saturation when benchmarking.

## Kubernetes

Review and adapt infra/k8s. Create the ergin-api-secrets Secret out-of-band with DATABASE_URL, REDIS_URL and AMQP_URL. Update the container image to an immutable digest, configure ingress/TLS and use managed or separately operated database, Redis and RabbitMQ services. HPA requires metrics-server and resource requests.

    kubectl apply -f infra/k8s/configmap.yaml
    kubectl apply -f infra/k8s/deployment.yaml
    kubectl apply -f infra/k8s/service.yaml
    kubectl apply -f infra/k8s/hpa.yaml

## AWS / Terraform

See infra/terraform/README.md. Terraform is an infrastructure baseline, not a complete internet-facing production network. Add VPC/subnets, load balancer/TLS, ECS service autoscaling, least-privilege IAM, Secrets Manager, managed PostgreSQL/Redis/broker, backups, alarms and remote state before production use. No cloud resource is created by repository CI.

## Security and operational boundaries

- Never commit credentials, Terraform state, environment files or production data.
- Rotate demo credentials before any shared deployment.
- Use TLS in transit and encryption at rest.
- Add authentication/authorization, tenant isolation, idempotency keys, dead-letter handling, schema migration automation and audit logging before public exposure.
- Add distributed tracing, SLO alerting, dependency/container/IaC security scans before production release.
- Choose and add an explicit project license before accepting external contributions or redistributing the project.

## Next engineering increments

1. Implement idempotency keys and transactional outbox/inbox semantics.
2. Add Redis cache-aside with explicit TTL and invalidation tests.
3. Add read replicas and time-based partitioning when measured data volume justifies them.
4. Add OpenTelemetry traces, dashboards, alert rules and broker/DB saturation metrics.
5. Complete private networking, ALB, ECS service autoscaling and managed data services in Terraform.
