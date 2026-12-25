resource "cozystack_kafka" "events" {
  name      = "events"
  namespace = "tenant-root"

  version  = "v4.3"
  external = true
  tls      = { enabled = true }

  # Each user's password lands in the kafka-events.<user> Secret.
  users = { app = {}, analytics = {} }

  kafka = { replicas = 3, size = "10Gi" }

  topics = [
    {
      name       = "orders"
      partitions = 6
      replicas   = 3
      config     = jsonencode({ "cleanup.policy" = "compact" })
    },
    { name = "payments", partitions = 3, replicas = 3 },
  ]
}
