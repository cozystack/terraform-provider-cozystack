data "cozystack_tenant" "root" {
  name      = "root"
  namespace = "tenant-root"
}

output "root_tenant_namespace" {
  value = data.cozystack_tenant.root.status_namespace
}

# False unless the tenant owns a Gateway of its own.
output "root_tenant_gateway" {
  value = data.cozystack_tenant.root.gateway
}

output "tenant_gpu" {
  value = data.cozystack_tenant.root.gpu
}
