# A private network for the app and database servers. Servers in it reach each other on vpc_ip.
resource "cloudxino_vpc" "backend" {
  name        = "backend"
  region      = "dhaka-1"
  ip_range    = "10.20.0.0/20" # left out: a free /20
  description = "app and database"
}

resource "cloudxino_server" "db" {
  name   = "db-1"
  image  = "debian-13"
  size   = "s-2vcpu-2gb"
  region = cloudxino_vpc.backend.region
  vpc_id = cloudxino_vpc.backend.id # changing it moves the server in place (with a reboot)
}

output "db_private_address" {
  value = cloudxino_server.db.vpc_ip
}
