data "cozystack_bootbox" "example" {
  name      = "bootbox"
  namespace = "tenant-root"
}

output "bootbox_machines" {
  value = data.cozystack_bootbox.example.machines
}
