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
