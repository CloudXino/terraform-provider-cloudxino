# A PostgreSQL database that only the app server may reach.
# Changing size, plan, read_nodes, tags or trusted_sources is done in place.
resource "cloudxino_database" "shop" {
  name    = "shop"
  engine  = "postgresql"
  version = "17"
  size    = "db-s-1vcpu-2gb"
  vpc_id  = cloudxino_vpc.app.id

  trusted_sources = [
    { type = "vps", id = cloudxino_server.web.id },
  ]
}

output "database_uri" {
  value     = cloudxino_database.shop.uri
  sensitive = true
}
