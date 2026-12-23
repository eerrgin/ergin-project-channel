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
   Resource = concat([var.database_url_secret_arn, var.redis_url_secret_arn, var.amqp_url_secret_arn, var.api_token_secret_arn], var.read_database_url_secret_arn == "" ? [] : [var.read_database_url_secret_arn])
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
  secrets = concat([
   { name = "DATABASE_URL", valueFrom = var.database_url_secret_arn },
   { name = "REDIS_URL", valueFrom = var.redis_url_secret_arn },
   { name = "AMQP_URL", valueFrom = var.amqp_url_secret_arn },
   { name = "API_TOKEN", valueFrom = var.api_token_secret_arn }
  ], var.read_database_url_secret_arn == "" ? [] : [{ name = "READ_DATABASE_URL", valueFrom = var.read_database_url_secret_arn }])
  environment = concat([{ name = "HTTP_ADDR", value = ":8080" }, { name = "APP_ENV", value = "production" }], var.otel_exporter_otlp_endpoint == "" ? [] : [{ name = "OTEL_EXPORTER_OTLP_ENDPOINT", value = var.otel_exporter_otlp_endpoint }])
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

resource "aws_security_group" "alb" {
 name        = "${var.name}-alb"
 description = "Public HTTPS ingress for the ECS service"
 vpc_id      = var.vpc_id

 ingress {
  description = "HTTP redirect"
  from_port = 80
  to_port = 80
  protocol = "tcp"
  cidr_blocks = ["0.0.0.0/0"]
 }
 ingress {
  description = "HTTPS"
  from_port = 443
  to_port = 443
  protocol = "tcp"
  cidr_blocks = ["0.0.0.0/0"]
 }
 egress {
  from_port = 0
  to_port = 0
  protocol = "-1"
  cidr_blocks = ["0.0.0.0/0"]
 }
}

resource "aws_vpc_security_group_ingress_rule" "app_from_alb" {
 security_group_id            = var.security_group_ids[0]
 referenced_security_group_id = aws_security_group.alb.id
 ip_protocol                  = "tcp"
 from_port                    = 8080
 to_port                      = 8080
 description                  = "Allow API traffic only from the ALB"
}

resource "aws_lb" "app" {
 name               = "${var.name}-alb"
 internal           = false
 load_balancer_type = "application"
 security_groups    = [aws_security_group.alb.id]
 subnets            = var.public_subnet_ids
}
resource "aws_lb_target_group" "app" {
 name        = "${var.name}-tg"
 port        = 8080
 protocol    = "HTTP"
 target_type = "ip"
 vpc_id      = var.vpc_id
 health_check {
  enabled             = true
  path                = "/readyz"
  matcher             = "200"
  interval            = 30
  healthy_threshold   = 2
  unhealthy_threshold = 3
 }
}
resource "aws_lb_listener" "https" {
 load_balancer_arn = aws_lb.app.arn
 port              = 443
 protocol          = "HTTPS"
 certificate_arn   = var.acm_certificate_arn
 ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
 default_action {
  type             = "forward"
  target_group_arn = aws_lb_target_group.app.arn
 }
}
resource "aws_lb_listener" "http_redirect" {
 load_balancer_arn = aws_lb.app.arn
 port              = 80
 protocol          = "HTTP"
 default_action {
  type = "redirect"
  redirect {
   port        = "443"
   protocol    = "HTTPS"
   status_code = "HTTP_301"
  }
 }
}
output "load_balancer_dns_name" { value = aws_lb.app.dns_name }

resource "aws_lb_listener_rule" "block_metrics" {
 listener_arn = aws_lb_listener.https.arn
 priority     = 1
 action {
  type = "fixed-response"
  fixed_response {
   content_type = "text/plain"
   message_body = "Not Found"
   status_code  = "404"
  }
 }
 condition {
  path_pattern {
   values = ["/metrics"]
  }
 }
}



resource "aws_ecs_service" "app" {
 name            = var.name
 cluster         = aws_ecs_cluster.app.id
 task_definition  = aws_ecs_task_definition.app.arn
 desired_count   = var.desired_count
 launch_type     = "FARGATE"
 platform_version = "LATEST"

 load_balancer {
  target_group_arn = aws_lb_target_group.app.arn
  container_name   = "api"
  container_port   = 8080
 }
 depends_on = [aws_lb_listener.https]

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
