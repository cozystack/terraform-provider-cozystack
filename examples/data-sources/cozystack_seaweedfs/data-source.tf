data "cozystack_seaweedfs" "example" {
  name      = "seaweedfs"
  namespace = "tenant-root"
}

output "seaweedfs_topology" {
  value = data.cozystack_seaweedfs.example.topology
}
