data "cozystack_etcd" "example" {
  name      = "etcd"
  namespace = "tenant-root"
}

output "etcd_version" {
  value = data.cozystack_etcd.example.version
}
