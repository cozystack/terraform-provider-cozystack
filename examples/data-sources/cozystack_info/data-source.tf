data "cozystack_info" "example" {
  name      = "info"
  namespace = "tenant-root"
}

output "info_ready" {
  value = data.cozystack_info.example.ready
}
