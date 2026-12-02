# A private registry, and a container host that may pull from it.
resource "cloudxino_container_registry" "hub" {
  name = "acme"
}

resource "cloudxino_container_host" "apps" {
  name         = "apps"
  plan         = "s-2vcpu-4gb"
  registry_ids = [cloudxino_container_registry.hub.id]
}

output "image_prefix" {
  value = cloudxino_container_registry.hub.endpoint # docker push <endpoint>/app:1.0
}
