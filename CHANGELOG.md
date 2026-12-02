## 0.1.8 (Unreleased)

Features:

- New resource `cloudxino_vpc` and data source `cloudxino_vpc`: free private networks for CC2
  servers in one region (`name`, `description`, `region`, `ip_range`, `project_id`,
  `firewall_allow`). The data source lists member servers and their private addresses.
- New resource `cloudxino_volume` and data source `cloudxino_volume`: block storage volumes.
  `server_id` attaches one; changing it moves the volume, removing it detaches it (data kept).
- New resource `cloudxino_database`: managed databases (MySQL, PostgreSQL, Valkey). `size`,
  `plan`, `read_nodes`, `tags` and `trusted_sources` change in place; `host`, `port`, `username`,
  `password` and `uri` are exported (the last two sensitive).
- New resource `cloudxino_database_user`: a `readwrite` or `readonly` user with a generated password.
- New resource `cloudxino_bucket`: object storage (CS3) buckets; `public_access` changes in place.
- New resource `cloudxino_container_registry`: Container Hub registries, for a container host's
  `registry_ids`.
- New resource `cloudxino_project`: projects, with `is_default` to make one the team's default.
- New resource `cloudxino_api_key`: API keys with a `role` and optional expiry; the secret is
  exported as the sensitive `key`. Any change replaces the key.
- New resource `cloudxino_kubernetes_node_pool`: extra node pools for a cluster, with
  `node_count`, autoscaling (`autoscale_min`, `autoscale_max`), `labels` and `taints` changed in place.
- `cloudxino_server`: `daily_backups` and `backup_keep_days`, managed only when set.
- `cloudxino_server`: changing or removing `vpc_id` now moves the server in place (with a reboot)
  instead of replacing it. New computed `vpc_ip`, the server's address in its VPC.

Uses cloudxino-go with the `VPCs` and `Volumes` services, `Servers.SetVPC` / `WaitVPC` and
`Servers.SetBackupPolicy`, and the `Databases`, `Buckets` and `Registries` services, `APIKeys` and `Projects.SetDefault`.

## 0.1.7 (November 26, 2026)

Features:

- `cloudxino_container_host`: optional `ip_type`, `public` (default) or `nat`. A NAT host has no
  public IP (a lower price); its domains reach it on ports 80 and 443 through the shared NAT web
  proxy, and the console registers each of them (and Portainer's hostname) there. Changing it
  replaces the host. New computed `ingress_ip`: the IP to point domains' A records at (the
  server's own IP, or the NAT web proxy's). For a NAT host `ip_address` is the server's private
  172.16.x address.
- `cloudxino_container_host` data source: `ip_type` and `ingress_ip`.
- `cloudxino_container_host_plans` data source: `nat_per_month` on each plan.

Uses cloudxino-go v0.1.7 (`CreateContainerHostRequest.IpType`, `ContainerHost.IngressIp`).

## 0.1.6 (Unreleased)

Features:

- `cloudxino_container_host`: optional `registry_ids`, the Container Hub registries the host logs in
  to before every `docker compose pull`, so `compose` can use private images. Saved before the
  deployment; a change deploys again; `[]` removes the logins. At most one registry per registry
  server (Docker keeps one login per server). Managed only when set.
- `cloudxino_container_registry` data source: a Container Hub registry by `name` or `id`, with its
  `endpoint` (the image prefix), `region`, `status` and `project_id`.

Uses cloudxino-go v0.1.6 (`ContainerHosts.SetRegistries` and the `Registries` service).

## 0.1.5 (November 20, 2026)

Features:

- `cloudxino_container_host` resource: a Managed Container Service host (a CC2 server with Docker,
  Compose, Traefik with Let's Encrypt, and Portainer) with `name`, `plan`, `region`, `project_id`
  and optional `compose`, `env` (sensitive) and `domains`. Create waits until the host is ready,
  then deploys `compose` with `env` and `domains` in one deployment and waits for it. A `plan`
  change resizes the server in place. A `compose`, `env` or `domains` change deploys again and
  waits; a failed deployment fails the apply with the end of the compose output. `name`,
  `region` and `project_id` replace the host. `compose`, `env` and `domains` are managed only when
  set, so a host can also take its deployments from CI (`cxctl containers deploy`). Computed:
  `ip_address`, `portainer_url`, `status` and `last_deployment`. Import by ID. Example:
  `examples/containers`.
- `cloudxino_container_host` data source (by `name` or `id`) and `cloudxino_container_host_plans`
  data source (the plans with their monthly prices).

Uses cloudxino-go v0.1.5 (the `ContainerHosts` service).

## 0.1.4 (November 16, 2026)

Features:

- `cloudxino_kubernetes_cluster` resource and data source: a CKS (managed Kubernetes) cluster with
  its default node pool (`node_size`, `node_count`), `region`, `version`, `ingress`, `vpc_id` and
  `project_id`; computed `status`, `endpoint`, `node_pool_id` and a sensitive `kubeconfig` (read
  while the cluster is active, kept in state). `name`, `project_id` and `node_count` change in place
  (the pool is resized and the cluster waited for); other changes replace the cluster. Import by ID;
  the data source finds one by `name` or `id`. Example: `examples/kubernetes`.

Uses cloudxino-go v0.1.4 (the `Clusters` service).

## 0.1.3 (November 15, 2026)

Features:

- `cloudxino_reserved_ip_assignment`: `load_balancer_id` points a reserved IP at a CC2 load balancer
  (exactly one of `server_id`, `load_balancer_id`; `server_id` is now optional). Moving between a
  server and a load balancer is an in-place update. A CKS LoadBalancer Service asks for a reserved
  IP with its own annotation `cloudxino.com/reserved-ip`.

Uses cloudxino-go v0.1.3 (`ReservedIPs.AssignLoadBalancer`).

## 0.1.2 (November 16, 2026)

Features:

- `cloudxino_reserved_ip` resource and data source: a public IPv4 the team keeps, pointed at a CC2
  server with `server_id` (changing it moves the address, removing it unassigns it). Import by ID;
  the data source finds one by `ip_address`.
- `cloudxino_reserved_ip_assignment` resource: points a reserved IP at a server on its own, so the
  address outlives a `cloudxino_server` that is replaced.

Needs reserved IPs switched on for the API (503 `unavailable` until then). Uses cloudxino-go v0.1.2
(the `ReservedIPs` service).

## 0.1.1 (November 15, 2026)

Fixes:

- The default API address is now `https://cloudxino.com/api` (cloudxino-go v0.1.1). 0.1.0 pointed at
  `console.cloudxino.com`, which does not resolve, so it only worked with `api_url` or `CLOUDXINO_API_URL` set.
- `cloudxino_load_balancer`: a load balancer without a `health_check` block no longer plans a replacement
  right after it is created, and changes such as `algorithm` are made in place instead of recreating it.
  `health_check.port` is now computed when left out, and `project_id` is no longer computed.

Tested against the real API with the new `acceptance` workflow.

## 0.1.0 (November 15, 2026)

First release.

Resources: `cloudxino_server`, `cloudxino_firewall`, `cloudxino_load_balancer`, `cloudxino_dns_zone`,
`cloudxino_dns_record`, `cloudxino_ssh_key`.

Data sources: `cloudxino_account`, `cloudxino_project`, `cloudxino_server`, `cloudxino_dns_zone`,
`cloudxino_ssh_key`.
