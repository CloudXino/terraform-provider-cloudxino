# A project for staging resources. Give its id to other resources' project_id.
resource "cloudxino_project" "staging" {
  name        = "Staging"
  description = "Test servers and databases"
}

resource "cloudxino_server" "test" {
  name       = "test-1"
  image      = "debian-13"
  size       = "s-1vcpu-1gb"
  project_id = cloudxino_project.staging.id
}
