resource "cozystack_opensearch" "search" {
  name      = "search"
  namespace = "tenant-root"

  replicas = 3
  version  = "v2"
  size     = "50Gi"

  # A CA of the release's own for the HTTP certificate, whatever `external` is.
  tls = { issuer = "cert-manager" }

  # Dashboards runs next to the instance and serves TLS from the same CA.
  dashboards = { enabled = true, replicas = 1 }

  users = {
    app = { password = "change-me", roles = ["admin"] }
  }
}
