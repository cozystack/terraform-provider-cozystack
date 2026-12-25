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

# Workers on an external Proxmox VE cluster. The parent cluster needs the same
# substrate.
resource "cozystack_kubernetes_nodes" "proxmox" {
  name      = "edge-md0"
  namespace = "tenant-root"
  cluster   = "edge"
  substrate = "proxmox"

  max_replicas = 3

  resources = {
    cpu    = "4"
    memory = "8Gi"
  }

  proxmox = {
    template_tags = ["talos-worker"]
    dns_servers   = ["192.0.2.53"]

    network = {
      bridge = "vmbr0"
      vlan   = 42
    }
  }
}
