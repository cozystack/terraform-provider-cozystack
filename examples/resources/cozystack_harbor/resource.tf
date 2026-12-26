resource "cozystack_harbor" "registry" {
  name      = "registry"
  namespace = "tenant-root"

  host                 = "registry.example.com"
  management_whitelist = ["192.0.2.0/24"]

  core     = { replicas = 2 }
  registry = { replicas = 2, resources_preset = "t1.medium" }
  database = { size = "10Gi" }
  trivy    = { enabled = false }
}
