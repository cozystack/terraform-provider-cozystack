resource "cozystack_opensearch" "search" {
  name      = "search"
  namespace = "tenant-root"

  replicas = 3
  version  = "v2"
  size     = "50Gi"

  # A CA of the release's own for the HTTP certificate, whatever `external` is.
  tls = { issuer = "cert-manager" }

  users = {
    app = { password = "change-me", roles = ["admin"] }
  }
}
