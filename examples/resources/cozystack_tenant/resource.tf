resource "cozystack_tenant" "team_a" {
  name      = "teama"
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
  name      = "teamb"
  namespace = "tenant-root"

  wait_for_ready = true
  wait_timeout   = "15m"
}

# Without a Gateway of its own, a tenant publishes through the nearest ancestor
# that owns one. A tenant with a host outside the ancestor's domain needs its
# own, because the ancestor's certificate does not cover that host. The platform
# lists the classes a tenant may name in gateway.tenantSelectableClasses.
resource "cozystack_tenant" "team_c" {
  name      = "teamc"
  namespace = "tenant-root"

  host    = "teamc.example.com"
  gateway = true

  gateway_class = "internal"
}

# Keep the tenant's traces in the shared store in tenant-root rather than in a
# store of its own. It needs the tenant's own monitoring, and tenant-root must
# host the store.
resource "cozystack_tenant" "team_d" {
  name      = "teamd"
  namespace = "tenant-root"

  monitoring      = true
  tracing_central = true
}

# SchedulingClasses this tenant's applications may select through their own
# scheduling_class.
resource "cozystack_tenant" "team_e" {
  name      = "teame"
  namespace = "tenant-root"

  allowed_scheduling_classes = ["fast-nodes"]
}

# A ComputePlane for applications that run untrusted code. The platform must have
# the cozystack.computeplane-application package installed.
resource "cozystack_tenant" "team_f" {
  name      = "teamf"
  namespace = "tenant-root"

  computeplane = true
}
