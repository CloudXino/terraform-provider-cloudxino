# A private bucket for backups, and a public one for static files.
resource "cloudxino_bucket" "backups" {
  name = "acme-backups"
}

resource "cloudxino_bucket" "assets" {
  name          = "acme-assets"
  public_access = true # changed in place
}

output "assets_url" {
  value = cloudxino_bucket.assets.endpoint
}
