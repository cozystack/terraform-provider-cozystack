resource "cozystack_rabbitmq" "broker" {
  name      = "broker"
  namespace = "tenant-root"

  replicas = 3
  version  = "v4.2"

  # Serves TLS and leaves every plaintext listener open.
  tls = { enabled = true }

  # Schedules the brokers only onto nodes labelled for messaging.
  affinity = jsonencode({
    nodeAffinity = {
      requiredDuringSchedulingIgnoredDuringExecution = {
        nodeSelectorTerms = [{
          matchExpressions = [{ key = "example.com/role", operator = "In", values = ["messaging"] }]
        }]
      }
    }
  })

  users = {
    app = { password = "change-me" }
  }
  vhosts = {
    main = { roles = { admin = ["app"] } }
  }
}
