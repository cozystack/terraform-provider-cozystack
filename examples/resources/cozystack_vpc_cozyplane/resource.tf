resource "cozystack_vpc_cozyplane" "net" {
  name      = "net"
  namespace = "tenant-root"

  cidrs   = ["10.10.0.0/24"]
  gateway = { enabled = true }

  peers = [
    { tenant_namespace = "tenant-other", vpc_name = "net" },
  ]
}
