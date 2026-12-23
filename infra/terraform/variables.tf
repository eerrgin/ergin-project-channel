variable "aws_region" {
 description = "AWS deployment region"
 type = string
 default = "eu-central-1"
}
variable "name" {
 description = "Resource name prefix"
 type = string
 default = "ergin-platform"
}
variable "container_image" {
 description = "Immutable container image URI"
 type = string
}
variable "task_cpu" {
 type = number
 default = 512
}
variable "task_memory" {
 type = number
 default = 1024
}

variable "private_subnet_ids" {
 description = "Existing private subnet IDs for the ECS service"
 type        = list(string)
}
variable "security_group_ids" {
 description = "Existing security groups allowing the required service traffic"
 type        = list(string)
}
variable "desired_count" {
 type    = number
 default = 3
}
variable "min_count" {
 type    = number
 default = 3
}
variable "max_count" {
 type    = number
 default = 20
}

variable "database_url_secret_arn" {
 description = "Secrets Manager ARN containing the DATABASE_URL value"
 type        = string
 sensitive   = true
}
variable "redis_url_secret_arn" {
 description = "Secrets Manager ARN containing the REDIS_URL value"
 type        = string
 sensitive   = true
}
variable "amqp_url_secret_arn" {
 description = "Secrets Manager ARN containing the AMQP_URL value"
 type        = string
 sensitive   = true
}
