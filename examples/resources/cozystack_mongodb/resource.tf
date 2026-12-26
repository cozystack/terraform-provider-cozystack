resource "cozystack_mongodb" "app" {
  name      = "app"
  namespace = "tenant-root"

  replicas = 3
  version  = "v8"

  users     = { app = { password = "change-me" } }
  databases = { appdb = { roles = { admin = ["app"] } } }
}

# A sharded cluster that a cozystack_backup_plan can back up to the
# platform-managed bucket.
resource "cozystack_mongodb" "sharded" {
  name      = "sharded"
  namespace = "tenant-root"
  sharding  = true

  sharding_config = {
    mongos = 2
    shards = [
      { name = "rs0", replicas = 3, size = "20Gi" },
      { name = "rs1", replicas = 3, size = "20Gi" },
    ]
  }

  backup = { enabled = true, use_system_bucket = true }
}
