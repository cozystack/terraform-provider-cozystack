resource "cozystack_redis" "cache" {
  name      = "cache"
  namespace = "tenant-root"

  replicas     = 2
  size         = "2Gi"
  version      = "v8"
  auth_enabled = true
}

# An LRU cache that may lose its data: evict keys instead of refusing writes,
# and write no scheduled snapshots.
resource "cozystack_redis" "lru" {
  name      = "lru-cache"
  namespace = "tenant-root"

  resources = {
    memory = "512Mi"
  }

  maxmemory        = "400Mi"
  maxmemory_policy = "allkeys-lru"
  snapshots        = false
}

# Refuse writes while no replica is connected, keep the Redis pods on separate
# nodes and give the Sentinel pods a size of their own.
resource "cozystack_redis" "durable" {
  name      = "durable"
  namespace = "tenant-root"

  replicas              = 3
  min_replicas_to_write = 1
  min_replicas_max_lag  = 10

  resources = {
    cpu    = "1"
    memory = "1Gi"
  }

  affinity = {
    redis = jsonencode({
      podAntiAffinity = {
        requiredDuringSchedulingIgnoredDuringExecution = [{
          topologyKey = "kubernetes.io/hostname"
          labelSelector = {
            matchLabels = {
              "app.kubernetes.io/component" = "redis"
              "app.kubernetes.io/name"      = "redis-durable"
            }
          }
        }]
      }
    })
  }

  sentinel = {
    resources_preset = "t1.nano"
  }
}

# Size with an explicit request instead of a preset.
resource "cozystack_redis" "sized" {
  name      = "sized-cache"
  namespace = "tenant-root"

  resources = {
    cpu    = "500m"
    memory = "512Mi"
  }
}

# Cozystack refuses to create an external instance without TLS.
resource "cozystack_redis" "public" {
  name      = "public-cache"
  namespace = "tenant-root"

  external = true
  tls      = { enabled = true }
}
