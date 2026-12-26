resource "cozystack_bootbox" "root" {
  namespace = "tenant-root"

  whitelist = ["192.0.2.0/24"]

  machines = [{
    hostname   = "node1"
    arch       = "amd64"
    uefi       = true
    lease_time = 3600
    mac        = ["00:00:5E:00:53:01"]

    ip = {
      address = "192.0.2.10"
      gateway = "192.0.2.1"
      netmask = "255.255.255.0"
    }
  }]
}
