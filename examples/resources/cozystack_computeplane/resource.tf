resource "cozystack_tenant" "team_a" {
  name      = "teama"
  namespace = "tenant-root"

  computeplane = true

  # The tenant chart also grants the rights in the new namespace.
  wait_for_ready = true
}

# The tenant chart creates the compute plane; this resource changes its settings.
resource "cozystack_computeplane" "team_a" {
  namespace = cozystack_tenant.team_a.status_namespace

  node_groups = {
    general = {
      min_replicas  = 1
      max_replicas  = 5
      instance_type = "u1.large"
      roles         = ["ingress-nginx"]
    }
  }
}
