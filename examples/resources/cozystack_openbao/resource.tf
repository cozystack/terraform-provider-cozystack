resource "cozystack_openbao" "vault" {
  name      = "vault"
  namespace = "tenant-root"

  size = "10Gi"
  ui   = true

  # vault-seal-key must already exist in the tenant namespace, with the key
  # under its `key` entry.
  seal = {
    type        = "static"
    secret_name = "vault-seal-key"
    key_id      = "key-1"
  }
}
