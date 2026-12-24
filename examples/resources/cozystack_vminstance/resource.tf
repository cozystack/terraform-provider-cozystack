resource "cozystack_vmdisk" "os" {
  name      = "vm-os"
  namespace = "tenant-root"
  storage   = "20Gi"
  source    = { image = { name = "ubuntu" } }
}

resource "cozystack_vminstance" "vm" {
  name      = "vm"
  namespace = "tenant-root"

  instance_type    = "u1.medium"
  instance_profile = "ubuntu"
  run_strategy     = "Always"

  disks = [
    { name = cozystack_vmdisk.os.name },
  ]

  firmware = {
    bootloader  = "uefi"
    secure_boot = true
  }

  external       = true
  external_ports = [22]
  ssh_keys       = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA user@example.com"]

  cloud_init = <<-EOT
    #cloud-config
    packages:
      - qemu-guest-agent
  EOT

  # Addresses appear only once the guest is up, so without waiting they are only
  # readable from the apply after the one that created the VM. A guest that exits
  # before its address is read keeps the apply waiting until wait_timeout.
  wait_for_ready = true
}

resource "cozystack_vmdisk" "vpc_os" {
  name      = "vpc-vm-os"
  namespace = "tenant-root"
  storage   = "20Gi"
  source    = { image = { name = "ubuntu" } }
}

# A VM in a cozyplane VPC with a named RouteTable. Needs the cozyplane
# networking variant.
resource "cozystack_vminstance" "in_vpc" {
  name      = "in-vpc"
  namespace = "tenant-root"

  instance_type    = "u1.medium"
  instance_profile = "ubuntu"

  disks = [
    { name = cozystack_vmdisk.vpc_os.name },
  ]

  networks    = [{ name = "tenant-vpc" }]
  route_table = "workers"
}
