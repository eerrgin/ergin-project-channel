# AWS ECS Fargate + TLS ALB

Terraform creates an ECS cluster, CloudWatch log group, task execution role, Fargate task/service, CPU target-tracking autoscaling, public Application Load Balancer, HTTPS listener, HTTP-to-HTTPS redirect, ALB security group and a narrow ALB-to-task ingress rule.

## Required inputs

- `container_image`: immutable GHCR image reference; prefer a SHA digest.
- `vpc_id`: existing VPC containing both public and private subnets.
- `public_subnet_ids`: at least two public subnets in different Availability Zones for the ALB.
- `private_subnet_ids`: private subnets in at least two Availability Zones for ECS tasks.
- `security_group_ids`: ECS task security groups; the first receives the ALB-only TCP/8080 ingress rule.
- `acm_certificate_arn`: ACM certificate in the same region as the ALB.
- `database_url_secret_arn`, `redis_url_secret_arn`, `amqp_url_secret_arn`, `api_token_secret_arn`: Secrets Manager ARNs containing runtime values.

Optional inputs:

- `read_database_url_secret_arn`: optional PostgreSQL read replica connection string.
- `otel_exporter_otlp_endpoint`: optional OTLP HTTP collector endpoint. If empty, app tracing is disabled.

The task execution role receives `secretsmanager:GetSecretValue` only for the declared secret ARNs. If customer-managed KMS keys are used, add narrowly scoped `kms:Decrypt` permission and key policy. Never put secret values in tfvars, state outputs, shell history or source control.

## Network prerequisites

Create the VPC and route tables. ALB subnets must be public; ECS subnets must be private and span multiple Availability Zones. Provide NAT or VPC endpoints for ECR image pulls, CloudWatch Logs and Secrets Manager. Ensure task egress can reach the database, Redis, RabbitMQ and OTLP collector endpoints. The module creates the ALB security group; the supplied first task security group receives ingress only from that ALB security group on port 8080.

The ALB accepts public HTTP/HTTPS. HTTP redirects to HTTPS. A listener rule returns 404 for `/metrics` so Prometheus metrics are not exposed through the public ALB. The app requires an API token in production; the health/readiness paths remain available for target health checks.

Terraform does not create the VPC, subnets, NAT/VPC endpoints, database, read replica, Redis, RabbitMQ, OTLP collector, DNS records, ACM certificate or secret values. Provision managed data services separately with encryption, backups, retention, maintenance windows and recovery objectives.

## Safe workflow

Use a remote encrypted Terraform backend with state locking before team or production use. Commit `.terraform.lock.hcl`, run a plan, and review IAM/network changes before applying.

    terraform init
    terraform fmt -check -recursive
    terraform validate
    terraform plan

Repository CI validates Terraform syntax and does not apply infrastructure or create paid resources.

## Scaling and operations

The ECS service starts with `desired_count` tasks. Application Auto Scaling tracks average CPU at 65% between `min_count` and `max_count`. ECS deployment circuit-breaker rollback is enabled. Add memory/ALB request-count or queue-depth scaling, CloudWatch alarms, SLOs and deployment smoke tests before production.

Run the API in at least two private subnets, monitor ALB target health, task restarts, database pool saturation, RabbitMQ queue depth, outbox lag and DLQ growth. Ensure the security group and network ACLs allow only required paths.
