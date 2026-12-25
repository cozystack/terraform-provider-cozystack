data "cozystack_computeplane" "example" {
  name      = "computeplane"
  namespace = "tenant-root"
}

output "computeplane_node_groups" {
  value = data.cozystack_computeplane.example.node_groups
}
