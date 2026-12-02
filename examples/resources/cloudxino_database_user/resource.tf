# A read-only user for reporting. The password is generated and kept in state.
resource "cloudxino_database_user" "report" {
  database_id = cloudxino_database.shop.id
  username    = "report"
  access      = "readonly"
}

output "report_password" {
  value     = cloudxino_database_user.report.password
  sensitive = true
}
