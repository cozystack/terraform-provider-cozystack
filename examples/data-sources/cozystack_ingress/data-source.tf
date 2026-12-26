data "cozystack_ingress" "example" {
  name      = "ingress"
  namespace = "tenant-root"
}

output "ingress_whitelist" {
  value = data.cozystack_ingress.example.whitelist
}
