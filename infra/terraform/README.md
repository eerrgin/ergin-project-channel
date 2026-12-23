# AWS infrastructure baseline

This directory is an infrastructure-as-code starting point for AWS ECS Fargate. It does not create resources until reviewed and applied in an AWS account.

Before production use, configure encrypted remote Terraform state with locking, pin provider versions, use Secrets Manager, and add VPC/private subnets, load balancing/TLS, managed database/cache/broker, backups, alarms and least-privilege IAM.

Run terraform init, terraform fmt -check, terraform validate and terraform plan in an authenticated AWS environment. Repository CI does not provision cloud resources.
