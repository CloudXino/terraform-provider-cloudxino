# A VPC made in the console, with its servers' private addresses.
data "cloudxino_vpc" "backend" {
  name = "backend"
}

output "backend_members" {
  value = { for m in data.cloudxino_vpc.backend.members : m.name => m.private_ip }
}
