resource "cozystack_rabbitmq" "broker" {
  name      = "broker"
  namespace = "tenant-root"

  replicas = 3
  version  = "v4.2"

  # AMQPS and management HTTPS next to the plaintext listeners.
  tls = { enabled = true }

  # Keeps the brokers on nodes labelled for messaging.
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
    "/" = { roles = { admin = ["app"] } }
  }
}
