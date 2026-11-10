data "cozystack_kubernetes_nodes" "gpu" {
  name      = "demo-gpu"
  namespace = "tenant-root"
}

output "gpu_pool_node_startup_timeout" {
  value = data.cozystack_kubernetes_nodes.gpu.node_startup_timeout
}

output "kubernetes_nodes_gpus" {
  value = data.cozystack_kubernetes_nodes.gpu.gpus
}
