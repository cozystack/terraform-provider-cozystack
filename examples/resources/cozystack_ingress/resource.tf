resource "cozystack_tenant" "team_a" {
  name      = "teama"
  namespace = "tenant-root"

  ingress = true

  # The tenant chart also grants the rights in the new namespace.
  wait_for_ready = true
}

# The tenant chart creates the controller; this resource changes its settings.
resource "cozystack_ingress" "team_a" {
  namespace = cozystack_tenant.team_a.status_namespace

  replicas  = 3
  whitelist = ["192.0.2.0/24"]
}
