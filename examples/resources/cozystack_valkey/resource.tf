resource "cozystack_valkey" "cache" {
  name      = "cache"
  namespace = "tenant-root"

  version  = "v8"
  replicas = 3
  size     = "5Gi"

  resources = {
    cpu    = "500m"
    memory = "1Gi"
  }
}
