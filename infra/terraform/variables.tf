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
