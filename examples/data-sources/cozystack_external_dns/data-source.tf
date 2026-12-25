data "cozystack_external_dns" "example" {
  name      = "example-com"
  namespace = "tenant-root"
}

output "external_dns_domains" {
  value = data.cozystack_external_dns.example.domain_filters
}
