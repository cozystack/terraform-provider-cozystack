resource "cozystack_postgres" "app" {
  name      = "app"
  namespace = "tenant-root"

  replicas = 2
  version  = "v18"
  size     = "20Gi"
  tls      = { enabled = true }

  # The PostGIS image adds the postgis extension used below; the flavor is
  # fixed at creation.
  flavor = "postgis"

  backup = { use_system_bucket = true }

  audit = { enabled = true, log = "ddl, role" }

  # A commit waits for one replica while a replica is ready.
  quorum     = { min_sync_replicas = 1, max_sync_replicas = 1 }
  postgresql = { parameters = { max_connections = "200" } }

  # Passwords are issued through the Cozystack credentials API, not set here.
  users = {
    app      = {}
    migrator = { bypass_rls = true }
  }
  databases = {
    appdb = {
      extensions = ["postgis"]
      roles      = { admin = ["app"] }
    }
  }

  # The connection endpoints are published asynchronously, so without waiting
  # they are only readable from the apply after the one that created the cluster.
  wait_for_ready = true
}

# Asks for a SchedulingClass of its own in place of the tenant's; see
# allowed_scheduling_classes on cozystack_tenant.
resource "cozystack_postgres" "placed" {
  name      = "placed"
  namespace = "tenant-team-e"

  scheduling_class = "fast-nodes"
}

# Backups run from a plan on the platform BackupClass.
resource "cozystack_backup_plan" "app_nightly" {
  name              = "app-nightly"
  namespace         = "tenant-root"
  backup_class_name = "cozy-default"

  application_ref = {
    api_group = "apps.cozystack.io"
    kind      = "Postgres"
    name      = cozystack_postgres.app.name
  }

  schedule = {
    cron = "0 3 * * *"
    type = "Cron"
  }
}
