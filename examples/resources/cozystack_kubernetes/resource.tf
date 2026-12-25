# storage_class is deliberately absent: the platform supplies its own, and a
# configured value makes any later change a cluster replacement.
resource "cozystack_kubernetes" "cluster" {
  name      = "cluster"
  namespace = "tenant-root"

  version = "v1.35"

  # The admin kubeconfig is published asynchronously, so without waiting it is
  # only readable from the apply after the one that created the cluster.
  wait_for_ready = true
}

# Worker nodes are a separate resource: see cozystack_kubernetes_nodes.

# A cluster inside a cozyplane VPC. Set network when the cluster is created:
# changing it later replaces the cluster.
resource "cozystack_kubernetes" "in_vpc" {
  name      = "in-vpc"
  namespace = "tenant-root"

  network = {
    name = "tenant-vpc"
  }
}

# Every block below is optional.
resource "cozystack_kubernetes" "tuned" {
  name      = "tuned"
  namespace = "tenant-root"

  version = "v1.35"

  # Platform identity, plus the bindings created inside the tenant cluster.
  oidc = {
    mode = "System"

    users = [
      { email = "alice@example.test", role = "admin" },
      { email = "bob@example.test", role = "view" },
    ]
  }

  # A single etcd member, with no failover.
  etcd = {
    replicas = 1
  }

  control_plane = {
    replicas = 3

    api_server = {
      resources = {
        cpu    = "2"
        memory = "4Gi"
      }
    }

    scheduler = {
      resources_preset = "t1.small"
    }
  }

  # ingress-nginx runs on the nodes of a pool with the ingress-nginx role.
  addons = {
    cert_manager = {
      enabled = true
    }

    ingress_nginx = {
      enabled = true
      hosts   = ["app.example.com"]

      values_override = jsonencode({
        ingress-nginx = { controller = { config = { proxy-body-size = "64m" } } }
      })
    }
  }
}

# Workers on an external Proxmox VE cluster. Every pool of the cluster sets the
# same substrate.
resource "cozystack_kubernetes" "on_proxmox" {
  name      = "on-proxmox"
  namespace = "tenant-root"

  substrate = "proxmox"

  proxmox = {
    dns_servers = ["192.0.2.53"]

    ipv4_config = {
      addresses = ["192.0.2.120-192.0.2.170"]
      gateway   = "192.0.2.1"
      prefix    = 24
    }

    ccm = {
      credentials_secret_name = "proxmox-ccm"
    }

    csi = {
      credentials_secret_name = "proxmox-csi"

      storage_classes = [
        { name = "fast", storage = "local-zfs", ssd = true },
      ]
    }
  }
}

# A tenant-supplied issuer, and the escape hatch onto the kube-apiserver. Do not
# add --oidc-* flags there while oidc.mode is not None: the chart injects
# --authentication-config and the apiserver refuses to start with both.
resource "cozystack_kubernetes" "byo_identity" {
  name      = "byo-identity"
  namespace = "tenant-root"

  oidc = {
    mode = "CustomConfig"

    custom_config = {
      secret_ref = {
        name = "tenant-authentication-config"
      }
    }
  }

  control_plane = {
    api_server = {
      extra_args = ["--requestheader-uid-headers=X-Remote-Uid"]

      extra_volumes = [
        jsonencode({
          name      = "audit-policy"
          configMap = { name = "audit-policy" }
        }),
      ]

      extra_volume_mounts = [
        jsonencode({
          name      = "audit-policy"
          mountPath = "/etc/kubernetes/audit"
          readOnly  = true
        }),
      ]
    }
  }
}
