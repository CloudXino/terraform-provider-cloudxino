# A read-only key for a monitoring job. The secret is kept in state (sensitive).
# Rotate it with: terraform apply -replace=cloudxino_api_key.monitoring
resource "cloudxino_api_key" "monitoring" {
  name            = "monitoring"
  role            = "viewer"
  expires_in_days = 90
}

output "monitoring_key" {
  value     = cloudxino_api_key.monitoring.key
  sensitive = true
}
