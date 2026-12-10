resource "cozystack_rabbitmq" "broker" {
  name      = "broker"
  namespace = "tenant-root"

  replicas = 3
  version  = "v4.2"

  # AMQPS and management HTTPS next to the plaintext listeners.
  tls = { enabled = true }

  users = {
    app = { password = "change-me" }
  }
  vhosts = {
    "/" = { roles = { admin = ["app"] } }
  }
}
