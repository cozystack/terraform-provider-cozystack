resource "cozystack_tenant" "team_a" {
  name      = "teama"
  namespace = "tenant-root"

  monitoring = true

  # The tenant chart also grants the rights in the new namespace.
  wait_for_ready = true
}

# The tenant chart creates the stack; this resource changes its settings.
resource "cozystack_monitoring" "team_a" {
  namespace = cozystack_tenant.team_a.status_namespace

  metrics_storages = [
    { name = "shortterm", retention_period = "7d", deduplication_interval = "15s", storage = "20Gi" },
    { name = "longterm", retention_period = "30d", deduplication_interval = "5m", storage = "50Gi" },
  ]

  oidc = {
    mode  = "System"
    users = [{ email = "admin@example.com", role = "Admin" }]
  }
}
