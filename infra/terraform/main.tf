terraform {
 required_version = ">= 1.6.0"
 required_providers {
  aws = { source = "hashicorp/aws", version = "~> 5.0" }
 }
}
provider "aws" { region = var.aws_region }
resource "aws_ecs_cluster" "app" {
 name = "${var.name}-cluster"
 setting {
  name  = "containerInsights"
  value = "enabled"
 }
}
resource "aws_cloudwatch_log_group" "app" {
 name = "/ecs/${var.name}"
 retention_in_days = 30
}
resource "aws_iam_role" "execution" {
 name = "${var.name}-execution-role"
 assume_role_policy = jsonencode({
  Version = "2012-10-17"
  Statement = [{ Effect = "Allow", Principal = { Service = "ecs-tasks.amazonaws.com" }, Action = "sts:AssumeRole" }]
 })
}
resource "aws_iam_role_policy_attachment" "execution" {
 role = aws_iam_role.execution.name
 policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}
resource "aws_iam_role_policy" "read_runtime_secrets" {
 name = "${var.name}-read-runtime-secrets"
 role = aws_iam_role.execution.id
 policy = jsonencode({
  Version = "2012-10-17"
  Statement = [{
   Effect = "Allow"
   Action = ["secretsmanager:GetSecretValue"]
   Resource = [var.database_url_secret_arn, var.redis_url_secret_arn, var.amqp_url_secret_arn]
  }]
 })
}
resource "aws_ecs_task_definition" "app" {
 family = var.name
 requires_compatibilities = ["FARGATE"]
 network_mode = "awsvpc"
 cpu = tostring(var.task_cpu)
 memory = tostring(var.task_memory)
 execution_role_arn = aws_iam_role.execution.arn
 container_definitions = jsonencode([{
  name = "api"
  image = var.container_image
  essential = true
  environment = [{ name = "HTTP_ADDR", value = ":8080" }]
  secrets = [
   { name = "DATABASE_URL", valueFrom = var.database_url_secret_arn },
   { name = "REDIS_URL", valueFrom = var.redis_url_secret_arn },
   { name = "AMQP_URL", valueFrom = var.amqp_url_secret_arn }
  ]
  portMappings = [{ containerPort = 8080, protocol = "tcp" }]
  logConfiguration = {
   logDriver = "awslogs"
   options = {
    awslogs-group = aws_cloudwatch_log_group.app.name
    awslogs-region = var.aws_region
    awslogs-stream-prefix = "api"
   }
  }
 }])
}
output "ecs_cluster_name" { value = aws_ecs_cluster.app.name }

resource "aws_ecs_service" "app" {
 name            = var.name
 cluster         = aws_ecs_cluster.app.id
 task_definition  = aws_ecs_task_definition.app.arn
 desired_count   = var.desired_count
 launch_type     = "FARGATE"
 platform_version = "LATEST"

 network_configuration {
  subnets          = var.private_subnet_ids
  security_groups  = var.security_group_ids
  assign_public_ip = false
 }

 deployment_circuit_breaker {
  enable   = true
  rollback = true
 }

 lifecycle {
  ignore_changes = [desired_count]
 }
}

resource "aws_appautoscaling_target" "ecs" {
 max_capacity       = var.max_count
 min_capacity       = var.min_count
 resource_id        = "service/${aws_ecs_cluster.app.name}/${aws_ecs_service.app.name}"
 scalable_dimension = "ecs:service:DesiredCount"
 service_namespace  = "ecs"
}

resource "aws_appautoscaling_policy" "cpu" {
 name               = "${var.name}-cpu-target"
 policy_type        = "TargetTrackingScaling"
 resource_id        = aws_appautoscaling_target.ecs.resource_id
 scalable_dimension = aws_appautoscaling_target.ecs.scalable_dimension
 service_namespace  = aws_appautoscaling_target.ecs.service_namespace

 target_tracking_scaling_policy_configuration {
  target_value       = 65
  scale_in_cooldown  = 180
  scale_out_cooldown = 60
  predefined_metric_specification {
   predefined_metric_type = "ECSServiceAverageCPUUtilization"
  }
 }
}
