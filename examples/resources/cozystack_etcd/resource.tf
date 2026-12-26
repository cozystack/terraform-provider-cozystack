resource "cozystack_tenant" "team_a" {
  name      = "teama"
  namespace = "tenant-root"

  etcd = true

  # The tenant chart also grants the rights in the new namespace.
  wait_for_ready = true
}

# The tenant chart creates the cluster; this resource changes its settings.
resource "cozystack_etcd" "team_a" {
  namespace = cozystack_tenant.team_a.status_namespace

  resources = {
    cpu    = "2"
    memory = "2Gi"
  }
}
