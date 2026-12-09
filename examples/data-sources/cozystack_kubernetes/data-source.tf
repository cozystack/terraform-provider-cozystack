data "cozystack_kubernetes" "cluster" {
  name      = "cluster"
  namespace = "tenant-root"
}

# The platform materialises its own defaults on read, so the effective OIDC
# mode is reported even for a cluster that never set one.
output "cluster_oidc_mode" {
  value = data.cozystack_kubernetes.cluster.oidc.mode
}
