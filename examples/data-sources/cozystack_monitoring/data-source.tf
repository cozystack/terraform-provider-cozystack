data "cozystack_monitoring" "example" {
  name      = "monitoring"
  namespace = "tenant-root"
}

output "metrics_storages" {
  value = data.cozystack_monitoring.example.metrics_storages
}
