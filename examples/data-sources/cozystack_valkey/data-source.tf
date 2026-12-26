data "cozystack_valkey" "cache" {
  name      = "cache"
  namespace = "tenant-root"
}

output "cache_ready" {
  value = data.cozystack_valkey.cache.ready
}
