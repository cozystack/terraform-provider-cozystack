resource "cozystack_foundationdb" "fdb" {
  name      = "fdb"
  namespace = "tenant-root"

  resources_preset = "c1.medium"
  storage          = { size = "32Gi" }
  image_type       = "unified"
  version          = "v7.4"

  cluster = {
    redundancy_mode = "triple"
    process_counts  = { storage = 5 }
  }
}
