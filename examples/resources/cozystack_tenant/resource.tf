resource "cozystack_tenant" "team_a" {
  name      = "team-a"
  namespace = "tenant-root"

  monitoring = true
  ingress    = true

  resource_quotas = {
    cpu    = "8"
    memory = "16Gi"
  }
}

# Optionally block until the tenant is reconciled and Ready.
resource "cozystack_tenant" "team_b" {
  name      = "team-b"
  namespace = "tenant-root"

  wait_for_ready = true
  wait_timeout   = "15m"
}

# Leave gateway out and the tenant publishes through the nearest ancestor that
# owns a Gateway. Set it to true to give this tenant its own — which a tenant
# with a custom apex has to do, because the ancestor's certificate does not
# cover that apex.
resource "cozystack_tenant" "team_c" {
  name      = "team-c"
  namespace = "tenant-root"

  host    = "team-c.example.com"
  gateway = true
}

# Keep the tenant's traces in the shared store in tenant-root rather than in a
# store of its own. It needs the tenant's own monitoring, and tenant-root must
# host the store.
resource "cozystack_tenant" "team_d" {
  name      = "team-d"
  namespace = "tenant-root"

  monitoring      = true
  tracing_central = true
}

# SchedulingClasses this tenant's applications may select through their own
# scheduling_class.
resource "cozystack_tenant" "team_e" {
  name      = "team-e"
  namespace = "tenant-root"

  allowed_scheduling_classes = ["fast-nodes"]
}

# Listener TLS options for the tenant's own Gateway. The keys belong to the
# GatewayClass implementation; see its documentation for what it accepts. They
# replace the platform-wide gateway.tlsOptions for this tenant.
resource "cozystack_tenant" "team_f" {
  name      = "team-f"
  namespace = "tenant-root"

  host    = "team-f.example.com"
  gateway = true

  tls_options = {
    "example.com/tls-groups" = "group-a,group-b"
  }
}
