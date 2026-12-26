resource "cozystack_tenant" "team_a" {
  name      = "teama"
  namespace = "tenant-root"

  seaweedfs = true

  # The tenant chart also grants the rights in the new namespace.
  wait_for_ready = true
}

# The tenant chart creates the storage; this resource changes its settings.
resource "cozystack_seaweedfs" "team_a" {
  namespace = cozystack_tenant.team_a.status_namespace

  volume = {
    replicas = 3
    size     = "50Gi"
  }

  filer = {
    grpc_host = "filer.example.com"
    whitelist = ["192.0.2.0/24"]
  }
}
