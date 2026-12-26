resource "cozystack_clickhouse" "analytics" {
  name      = "analytics"
  namespace = "tenant-root"

  replicas = 2
  shards   = 2
  size     = "50Gi"
  version  = "v25.8"

  clickhouse_keeper = { replicas = 3, size = "2Gi" }

  backup = { enabled = true, use_system_bucket = true }

  users = {
    reader = { password = "change-me", readonly = true }
  }
}

# Backups run from a plan on the platform BackupClass.
resource "cozystack_backup_plan" "analytics_nightly" {
  name              = "analytics-nightly"
  namespace         = "tenant-root"
  backup_class_name = "cozy-default"

  application_ref = {
    api_group = "apps.cozystack.io"
    kind      = "ClickHouse"
    name      = cozystack_clickhouse.analytics.name
  }

  schedule = {
    cron = "0 3 * * *"
    type = "Cron"
  }
}
