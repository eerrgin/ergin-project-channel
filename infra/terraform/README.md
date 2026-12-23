# AWS ECS Fargate infrastructure baseline

This configuration creates an ECS cluster, CloudWatch log group, task execution role, task definition, Fargate service and CPU target-tracking autoscaling. It expects network and secret resources to exist already.

## Required inputs

- `container_image`: immutable GHCR image reference (prefer a SHA digest).
- `private_subnet_ids`: at least two private subnets in different Availability Zones.
- `security_group_ids`: security groups allowing only the intended load-balancer or internal service traffic.
- `database_url_secret_arn`, `redis_url_secret_arn`, `amqp_url_secret_arn`: Secrets Manager ARNs containing the exact connection-string values.

The task execution role receives read access only to the three declared secret ARNs. If a customer-managed KMS key encrypts a secret, add the narrowly scoped `kms:Decrypt` permission and key policy. Do not place secret values in tfvars, state outputs, command history or source control.

## Network and runtime prerequisites

Create a VPC, private subnets across at least two Availability Zones, route/NAT or the required VPC endpoints for ECR, CloudWatch Logs and Secrets Manager, and restrictive security groups. This baseline does not create an ALB, TLS certificate, public ingress, VPC, database, Redis, RabbitMQ, secret values or DNS. The service therefore remains private and is not directly internet reachable.

Provision managed PostgreSQL, Redis and RabbitMQ-compatible broker endpoints separately. Ensure security group rules allow ECS tasks to reach those endpoints. Configure backups, encryption, retention, maintenance windows and recovery objectives on managed data services.

## Safe workflow

Use a remote encrypted Terraform backend with state locking before team or production use. Pin provider versions and commit the generated `.terraform.lock.hcl`.

    terraform init
    terraform fmt -check -recursive
    terraform validate
    terraform plan

Review the plan and IAM/network changes before applying in an authenticated AWS environment. Repository CI validates syntax and does not provision cloud resources.

## Scaling and operations

The ECS service starts with `desired_count` tasks and Application Auto Scaling tracks average CPU at 65%, between `min_count` and `max_count`. The service uses deployment circuit-breaker rollback and CloudWatch log retention. Add memory/ALB request-count scaling, CloudWatch alarms, SLOs, queue-depth scaling and deployment smoke tests before production.
