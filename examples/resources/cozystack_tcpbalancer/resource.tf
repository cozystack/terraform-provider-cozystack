resource "cozystack_tcpbalancer" "lb" {
  name      = "lb"
  namespace = "tenant-root"

  replicas       = 2
  whitelist_http = true
  whitelist      = ["192.0.2.0/24", "198.51.100.0/24"]

  http_and_https = {
    mode      = "tcp-with-proxy"
    endpoints = ["192.0.2.10", "192.0.2.11"]
    target_ports = {
      http  = 80
      https = 443
    }
  }
}
