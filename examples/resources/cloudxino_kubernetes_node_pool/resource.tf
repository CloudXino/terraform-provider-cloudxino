# A second pool of bigger nodes for batch jobs, autoscaled between 1 and 5 nodes.
# Only pods that tolerate the taint run there.
resource "cloudxino_kubernetes_node_pool" "batch" {
  cluster_id    = cloudxino_kubernetes_cluster.prod.id
  name          = "batch"
  node_size     = "k8s-4vcpu-8gb"
  node_count    = 1
  autoscale_min = 1
  autoscale_max = 5

  labels = { workload = "batch" }
  taints = [{ key = "dedicated", value = "batch", effect = "NoSchedule" }]
}
