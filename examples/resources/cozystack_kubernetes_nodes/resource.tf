resource "cozystack_kubernetes" "cluster" {
  name      = "demo"
  namespace = "tenant-root"

  version = "v1.35"
}

# A pool is named "<cluster>-<pool>".
resource "cozystack_kubernetes_nodes" "gpu" {
  name      = "${cozystack_kubernetes.cluster.name}-gpu"
  namespace = cozystack_kubernetes.cluster.namespace
  cluster   = cozystack_kubernetes.cluster.name

  version       = cozystack_kubernetes.cluster.version
  instance_type = "u1.xlarge"
  disk_size     = "100Gi"
  min_replicas  = 0
  max_replicas  = 4
  roles         = ["gpu"]

  gpus = [
    { name = "nvidia.com/AD102GL_L40S" },
  ]

  kubelet = {
    kube_reserved_memory = "1Gi"
  }

  # More time for a new worker to register before the cluster-autoscaler
  # stops counting it toward the pool's capacity.
  max_node_provision_time = "45m"

  # Worker OS images pulled from a self-hosted image factory served under an
  # internal CA. The Talos release and schematic stay unset, so they keep
  # following the platform.
  talos = {
    image_factory_url    = "https://factory.example.test"
    image_factory_ca     = file("${path.module}/factory-ca.pem")
    installer_repository = "registry.example.test/installer"
  }
}
