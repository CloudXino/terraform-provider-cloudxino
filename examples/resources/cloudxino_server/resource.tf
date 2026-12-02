resource "cloudxino_server" "web" {
  name        = "web-01"
  image       = "debian-13"
  size        = "s-1vcpu-1gb"
  ssh_key_ids = [cloudxino_ssh_key.laptop.id]
  tags        = ["web"]

  daily_backups    = true # left out: not managed by Terraform
  backup_keep_days = 14

  timeouts = {
    create = "20m"
  }
}
