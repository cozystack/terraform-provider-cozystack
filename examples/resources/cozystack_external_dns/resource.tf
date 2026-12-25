variable "cloudflare_api_token" {
  type      = string
  sensitive = true
}

resource "cozystack_external_dns" "example" {
  name      = "example-com"
  namespace = "tenant-root"

  dns_provider   = "cloudflare"
  domain_filters = ["example.com"]
  policy         = "upsert-only"

  cloudflare = {
    api_token = var.cloudflare_api_token
  }
}
